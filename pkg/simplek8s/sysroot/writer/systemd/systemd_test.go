// Copyright 2025 José Luis Salvador Rufo <salvador.joseluis@gmail.com>
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package systemd

import (
	"bytes"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/simplek8s/simplek8s-init/pkg/linux/mount"
	"github.com/simplek8s/simplek8s-init/pkg/linux/passwd"
	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/sysroot"
	log "github.com/sirupsen/logrus"
)

func TestEnsureWriteFile(t *testing.T) {
	tmpDir := t.TempDir()

	filename := filepath.Join(tmpDir, "subdir", "testfile.txt")
	content := []byte("hello world")
	mode := os.FileMode(0644)

	// Skip testing chown by setting it as current user.
	var uid, gid int
	if current, err := user.Current(); err != nil {
		t.Error(err)
	} else {
		var err error
		if uid, err = strconv.Atoi(current.Uid); err != nil {
			t.Error(err)
		}
		if gid, err = strconv.Atoi(current.Gid); err != nil {
			t.Error(err)
		}
	}

	err := ensureWriteFile(filename, content, mode, uid, gid)
	if err != nil {
		t.Fatalf("EnsureWriteFile returned error: %v", err)
	}

	// Verify file was created.
	info, err := os.Stat(filename)
	if err != nil {
		t.Fatalf("file was not created: %v", err)
	}

	// Verify permissions.
	if info.Mode().Perm() != mode {
		t.Errorf("expected mode %v, got %v", mode, info.Mode().Perm())
	}

	// Verify content.
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatalf("could not read file: %v", err)
	}
	if string(data) != string(content) {
		t.Errorf("expected content %q, got %q", content, data)
	}

	// Verify MkdirAll fails with a invalid name.
	invalidDir := string([]byte{0}) // nombre de directorio inválido
	invalidFilename := filepath.Join(invalidDir, "file.txt")
	if err := ensureWriteFile(invalidFilename, content, mode, 0, 0); err == nil {
		t.Error("expected error from MkdirAll, got nil")
	}

	// Verify WriteFile fails with RO directory.
	readOnlyDir := filepath.Join(tmpDir, "readonly")
	if err := os.MkdirAll(readOnlyDir, 0444); err != nil {
		t.Fatalf("failed to create readonly dir: %v", err)
	}
	readOnlyfilename := filepath.Join(readOnlyDir, "file.txt")
	if err := ensureWriteFile(readOnlyfilename, content, mode, 0, 0); err == nil {
		t.Error("expected error from WriteFile due to readonly dir, got nil")
	}
}

func TestWriteUsersSkipsRootHomeTmpfiles(t *testing.T) {
	oldChown := osChown
	osChown = func(string, int, int) error { return nil }
	t.Cleanup(func() { osChown = oldChown })

	where := t.TempDir()
	users := []passwd.User{
		{Name: "svc", UID: 999, GID: 999, Gecos: "", Home: "/", Shell: "/usr/sbin/nologin"},
		{Name: "alice", UID: 1000, GID: 1000, Gecos: "", Home: "/home/alice", Shell: "/usr/bin/sh"},
	}
	if err := writeUsers(users, where); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(where, "/run/tmpfiles.d/home-svc.conf")); !os.IsNotExist(err) {
		t.Fatalf("system user must not get a tmpfiles home entry, stat err: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(where, "/run/tmpfiles.d/home-alice.conf"))
	if err != nil {
		t.Fatalf("normal user home tmpfiles entry missing: %v", err)
	}
	if string(got) != "d /home/alice 0750 1000 1000 -\n" {
		t.Fatalf("tmpfiles entry = %q, want a d line for the home directory", got)
	}
}

func TestWriteUsersQuotesGecos(t *testing.T) {
	oldChown := osChown
	osChown = func(string, int, int) error { return nil }
	t.Cleanup(func() { osChown = oldChown })

	where := t.TempDir()
	err := writeUsers([]passwd.User{{
		Name: "alice", UID: 1000, GID: 1000,
		Gecos: "Alice \"the admin\"\nroot\tu root 0:0",
		Home:  "/home/alice", Shell: "/usr/bin/sh",
	}}, where)
	if err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(where, "/run/sysusers.d/user-alice.conf"))
	if err != nil {
		t.Fatal(err)
	}
	want := "u alice 1000:1000 \"Alice \\\"the admin\\\" root u root 0 0\" /home/alice /usr/bin/sh\n"
	if string(got) != want {
		t.Fatalf("sysusers entry = %q, want %q", got, want)
	}
}

func TestWriteDirectoriesEnforcesMode(t *testing.T) {
	where := t.TempDir()
	dst := filepath.Join(where, "etc", "app")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dst, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := writeDirectories([]sysroot.Directory{{
		Path: "/etc/app", Mode: 0o770, UID: os.Getuid(), GID: os.Getgid(),
	}}, where)
	if err != nil {
		t.Fatal(err)
	}

	st, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if got := st.Mode().Perm(); got != 0o770 {
		t.Fatalf("mode = %#o, want 0770", got)
	}
}

func TestWriteDirectoriesOverwriteEmpties(t *testing.T) {
	stubMountTargets(t)
	where := t.TempDir()
	dst := filepath.Join(where, "srv", "data")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	warnings, err := writeDirectories([]sysroot.Directory{{
		Overwrite: true, Path: "/srv/data", Mode: 0o755, UID: os.Getuid(), GID: os.Getgid(),
	}}, where)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}

	if _, err := os.Stat(filepath.Join(dst, "old.txt")); !os.IsNotExist(err) {
		t.Fatalf("old content was not removed, stat err: %v", err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("directory was not recreated: %v", err)
	}
}

func TestWriteDirectoriesKeepsContentsWithoutOverwrite(t *testing.T) {
	where := t.TempDir()
	dst := filepath.Join(where, "srv", "data")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dst, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := writeDirectories([]sysroot.Directory{{
		Path: "/srv/data", Mode: 0o755, UID: os.Getuid(), GID: os.Getgid(),
	}}, where)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("content must be kept without overwrite: %v", err)
	}
}

func TestSafeJoin(t *testing.T) {
	where := t.TempDir()

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{name: "absolute inside", path: "/etc/app", wantErr: false},
		{name: "dotdot escapes", path: "/../etc/passwd", wantErr: true},
		{name: "root", path: "/", wantErr: true},
		{name: "relative", path: "etc/app", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := safeJoin(where, tt.path)
			if (err != nil) != tt.wantErr {
				t.Fatalf("safeJoin() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && !strings.HasPrefix(got, where+string(os.PathSeparator)) {
				t.Fatalf("safeJoin() = %q outside %q", got, where)
			}
		})
	}
}

func TestSafeJoinRejectsSymlinkComponents(t *testing.T) {
	where := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(where, "escape")); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/escape", "/escape/file"} {
		if _, err := safeJoin(where, path); err == nil {
			t.Errorf("safeJoin(%q) accepted a symlink component", path)
		}
	}
}

func TestWriteGroupsRejectsSymlinkedOutputDirectory(t *testing.T) {
	where := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(where, "run"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(where, "run", "sysusers.d")); err != nil {
		t.Fatal(err)
	}

	err := writeGroups([]passwd.Group{{Name: "escaped", GID: os.Getgid()}}, where)
	if err == nil {
		t.Fatal("writeGroups accepted a symlinked output directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "group-escaped.conf")); !os.IsNotExist(err) {
		t.Fatalf("writeGroups created a file outside the new root, stat err: %v", err)
	}
}

func TestEnsureWriteFileKeepsSetuid(t *testing.T) {
	// chown(2) clears setuid even when the owner does not change, so the
	// final chmod must run after the chown.
	filename := filepath.Join(t.TempDir(), "suid")
	if err := ensureWriteFile(filename, []byte("x"), 0o755|os.ModeSetuid, os.Getuid(), os.Getgid()); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode()&os.ModeSetuid == 0 {
		t.Fatalf("setuid bit was cleared, mode = %v", st.Mode())
	}
}

func TestWriteLinksHardLinkUsesNewRoot(t *testing.T) {
	where := t.TempDir()
	src := filepath.Join(where, "usr", "bin", "tool")
	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}

	err := writeLinks([]sysroot.Link{{
		Overwrite: true,
		Path:      "/usr/local/bin/tool",
		Target:    "/usr/bin/tool",
		UID:       os.Getuid(),
		GID:       os.Getgid(),
		Hard:      true,
	}}, where)
	if err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(where, "usr", "local", "bin", "tool")
	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	dstInfo, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(srcInfo, dstInfo) {
		t.Fatal("hard link does not point to the target inside the new root")
	}
}

func TestWriteLinksHardLinkRejectsRelativeTarget(t *testing.T) {
	where := t.TempDir()
	err := writeLinks([]sysroot.Link{{
		Overwrite: true,
		Path:      "/usr/local/bin/tool",
		Target:    "usr/bin/tool",
		Hard:      true,
	}}, where)
	if err == nil {
		t.Fatal("expected an error for a relative hard link target")
	}
}

func TestEnsureBindSourceCreatesFileOrDirectory(t *testing.T) {
	where := t.TempDir()

	// Target is a regular file: the source must be a file too.
	fileTarget := filepath.Join(where, "etc", "resolv.conf")
	if err := os.MkdirAll(filepath.Dir(fileTarget), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileTarget, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileSource := filepath.Join(where, "var", "etc", "resolv.conf")
	if err := ensureBindSource(fileSource, fileTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(fileSource)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsDir() {
		t.Fatal("source for a file bind was created as a directory")
	}

	// Target is a directory: create a directory.
	dirTarget := filepath.Join(where, "home")
	if err := os.MkdirAll(dirTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	dirSource := filepath.Join(where, "var", "home")
	if err := ensureBindSource(dirSource, dirTarget, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err = os.Stat(dirSource)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatal("source for a directory bind was created as a file")
	}
}

func TestWriteWarningsIssue(t *testing.T) {
	t.Run("no warnings, no banner", func(t *testing.T) {
		sr := &sysroot.Sysroot{}
		writeWarnings(sr)
		if len(sr.Files) != 0 {
			t.Fatalf("files = %d, want none", len(sr.Files))
		}
	})

	t.Run("one bullet per warning", func(t *testing.T) {
		got := warningIssueForTest(t, []string{"file skipped: invalid owner", "mount /home skipped: no device"})
		want := "\n\\e{yellow}Warnings:\\e{reset}\n" +
			"- file skipped: invalid owner\n" +
			"- mount /home skipped: no device\n"
		if got != want {
			t.Fatalf("issue = %q, want %q", got, want)
		}
	})

	t.Run("caps the list", func(t *testing.T) {
		got := warningIssueForTest(t, []string{"1", "2", "3", "4", "5", "6", "7"})
		if !strings.Contains(got, "- and 2 more (see dmesg)\n") {
			t.Fatalf("issue = %q, want the overflow line", got)
		}
		if strings.Contains(got, "- 6\n") || strings.Contains(got, "- 7\n") {
			t.Fatalf("issue = %q, want at most five bullets", got)
		}
	})

	t.Run("wraps long warnings", func(t *testing.T) {
		got := warningIssueForTest(t, []string{strings.Repeat("word ", 40)})
		assertWarningIssueWrapped(t, got)
	})
}

func warningIssueForTest(t *testing.T, warnings []string) string {
	t.Helper()
	sr := &sysroot.Sysroot{Warnings: warnings}
	writeWarnings(sr)
	for _, f := range sr.Files {
		if f.Filename == "/run/issue.d/79-warnings.issue" {
			if f.Mode != 0o644 {
				t.Fatalf("mode = %v, want 0644", f.Mode)
			}
			return string(f.Content)
		}
	}
	return ""
}

func assertWarningIssueWrapped(t *testing.T, got string) {
	t.Helper()
	lines := 0
	for _, line := range strings.Split(got, "\n") {
		if line == "" || strings.HasPrefix(line, "\\e{") {
			continue
		}
		lines++
		if len(line) > warningsWidth {
			t.Fatalf("line %q is %d bytes, want <= %d", line, len(line), warningsWidth)
		}
		if strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "  ") {
			t.Fatalf("continuation line %q wants a two-space indent", line)
		}
	}
	if lines < 2 {
		t.Fatalf("long warning was not wrapped: %q", got)
	}
}

// stubMountTargets replaces the mount targets seen by the writer: checking for
// a mounted descendant must not need a privileged mount.
func stubMountTargets(t *testing.T, targets ...string) {
	t.Helper()
	orig := mountTargets
	mountTargets = func() ([]string, error) { return targets, nil }
	t.Cleanup(func() { mountTargets = orig })
}

// stubMounts replaces mount(2) and udev, so writeMounts can be exercised
// without privileges. It returns the mountpoints that reached mount(2).
func stubMounts(t *testing.T) *[]mount.MountPoint {
	t.Helper()
	origMount, origDev := sysMount, populateDev
	mounted := &[]mount.MountPoint{}
	sysMount = func(m mount.MountPoint) error {
		*mounted = append(*mounted, m)
		return nil
	}
	populateDev = func() error { return nil }
	t.Cleanup(func() { sysMount, populateDev = origMount, origDev })
	return mounted
}

func TestWriteDirectoriesSkipsEmptyingMountedDescendant(t *testing.T) {
	where := t.TempDir()
	dst := filepath.Join(where, "srv", "data")
	if err := os.MkdirAll(filepath.Join(dst, "mnt"), 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dst, "mnt", "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The destination is not a mountpoint, but it contains one: emptying it
	// would recursively delete the contents of the mounted child.
	stubMountTargets(t, filepath.Join(dst, "mnt"))

	warnings, err := writeDirectories([]sysroot.Directory{{
		Overwrite: true, Path: "/srv/data", Mode: 0o755, UID: os.Getuid(), GID: os.Getgid(),
	}}, where)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "not emptied") {
		t.Fatalf("warnings = %v, want the skipped emptying", warnings)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("content under a mounted descendant must be kept: %v", err)
	}
}

func TestWriteDirectoriesSkipsEmptyingWhenMountTableUnavailable(t *testing.T) {
	where := t.TempDir()
	dst := filepath.Join(where, "srv", "data")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(dst, "keep.txt")
	if err := os.WriteFile(keep, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	orig := mountTargets
	mountTargets = func() ([]string, error) { return nil, os.ErrPermission }
	t.Cleanup(func() { mountTargets = orig })

	warnings, err := writeDirectories([]sysroot.Directory{{
		Overwrite: true, Path: "/srv/data", Mode: 0o755, UID: os.Getuid(), GID: os.Getgid(),
	}}, where)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "cannot inspect mountpoints") {
		t.Fatalf("warnings = %v, want fail-closed warning", warnings)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("content must be preserved when mountpoints cannot be inspected: %v", err)
	}
}

func TestWriteMountsDoesNotCreateUserSource(t *testing.T) {
	mounted := stubMounts(t)
	where := t.TempDir()

	warnings, err := writeMounts([]mount.MountPoint{{
		Target: "/srv/data", Chmod: 0o755, Source: "/srv/backing", Fstype: "none", Flags: mount.MountFlagBind,
	}}, where)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v, want the skipped mount", warnings)
	}
	if _, err := os.Stat(filepath.Join(where, "srv", "backing")); !os.IsNotExist(err) {
		t.Fatalf("a user supplied bind source must not be created, stat err: %v", err)
	}
	if len(*mounted) != 0 {
		t.Fatalf("mountpoints = %v, want none", *mounted)
	}
}

func TestWriteMountsFailsOnCriticalMissingSource(t *testing.T) {
	stubMounts(t)
	where := t.TempDir()

	_, err := writeMounts([]mount.MountPoint{{
		Target: "/etc", Chmod: 0o755, Source: "/var/etc", Fstype: "none", Flags: mount.MountFlagRBind,
	}}, where)
	if err == nil {
		t.Fatal("expected a boot error for the critical /etc mount")
	}
	if _, serr := os.Stat(filepath.Join(where, "var", "etc")); !os.IsNotExist(serr) {
		t.Fatalf("the source of a user supplied mount must not be created, stat err: %v", serr)
	}
}

func TestWriteMountsCreatesBuiltInSource(t *testing.T) {
	mounted := stubMounts(t)
	where := t.TempDir()

	warnings, err := writeMounts([]mount.MountPoint{{
		Target: "/home", Chmod: 0o755, Source: "/var/home", Fstype: "none",
		Flags: mount.MountFlagRBind, CreateSource: true,
	}}, where)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}
	if _, err := os.Stat(filepath.Join(where, "var", "home")); err != nil {
		t.Fatalf("built-in backing directory was not created: %v", err)
	}
	if len(*mounted) != 1 {
		t.Fatalf("mountpoints = %v, want one", *mounted)
	}
	got := (*mounted)[0]
	if got.Source != filepath.Join(where, "var", "home") || got.Target != filepath.Join(where, "home") {
		t.Fatalf("mounted %s at %s, want the paths inside %s", got.Source, got.Target, where)
	}
}

func TestWriteMountsValidatesTargetBeforeSource(t *testing.T) {
	stubMounts(t)
	where := t.TempDir()

	warnings, err := writeMounts([]mount.MountPoint{{
		Target: "/../escape", Chmod: 0o755, Source: "/var/etc", Fstype: "none",
		Flags: mount.MountFlagRBind, CreateSource: true,
	}}, where)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "invalid target") {
		t.Fatalf("warnings = %v, want the invalid target", warnings)
	}
	if _, err := os.Stat(filepath.Join(where, "var", "etc")); !os.IsNotExist(err) {
		t.Fatalf("an invalid target must not create its source, stat err: %v", err)
	}
}

func TestWriteOrdersDirectoriesThenFilesThenLinks(t *testing.T) {
	oldChown := osChown
	osChown = func(string, int, int) error { return nil }
	t.Cleanup(func() { osChown = oldChown })
	stubMounts(t)

	where := t.TempDir()
	binDir := filepath.Join(where, "usr", "local", "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(binDir, "stale")
	if err := os.WriteFile(stale, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	sr := &sysroot.Sysroot{
		// The config file keeps the session persistent: a random root
		// password is not what this test is about.
		Files: []sysroot.File{
			{
				Overwrite: true, Filename: "/run/simplek8s/simplek8s.yaml", Content: []byte("x"),
				Mode: 0o400, UID: os.Getuid(), GID: os.Getgid(),
			}, {
				Overwrite: true, Filename: "/usr/bin/tool", Content: []byte("x"),
				Mode: 0o755, UID: os.Getuid(), GID: os.Getgid(),
			},
		},
		Directories: []sysroot.Directory{{
			Overwrite: true, Path: "/usr/local/bin", Mode: 0o755, UID: os.Getuid(), GID: os.Getgid(),
		}},
		// The hard link needs the file written above, and both links live
		// inside the directory emptied above.
		Links: []sysroot.Link{{
			Overwrite: true, Path: "/usr/local/bin/tool", Target: "/usr/bin/tool",
			UID: os.Getuid(), GID: os.Getgid(), Hard: true,
		}, {
			Overwrite: true, Path: "/usr/local/bin/tool-link", Target: "tool",
			UID: os.Getuid(), GID: os.Getgid(),
		}},
	}
	if err := Write(sr, where); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("overwrite directory was not emptied, stat err: %v", err)
	}
	wantInfo, err := os.Stat(filepath.Join(where, "usr", "bin", "tool"))
	if err != nil {
		t.Fatal(err)
	}
	gotInfo, err := os.Stat(filepath.Join(binDir, "tool"))
	if err != nil {
		t.Fatalf("hard link was not created: %v", err)
	}
	if !os.SameFile(wantInfo, gotInfo) {
		t.Fatal("hard link does not point to the file declared under files")
	}
	if _, err := os.Lstat(filepath.Join(binDir, "tool-link")); err != nil {
		t.Fatalf("link was erased by the overwrite directory: %v", err)
	}
}

func TestSensitiveValuesAreNotLogged(t *testing.T) {
	logger := log.StandardLogger()
	oldOut, oldLevel, oldFormatter, oldChown := logger.Out, logger.Level, logger.Formatter, osChown
	var output bytes.Buffer
	logger.SetOutput(&output)
	logger.SetLevel(log.TraceLevel)
	logger.SetFormatter(&log.TextFormatter{DisableTimestamp: true, DisableColors: true})
	osChown = func(string, int, int) error { return nil }
	t.Cleanup(func() {
		logger.SetOutput(oldOut)
		logger.SetLevel(oldLevel)
		logger.SetFormatter(oldFormatter)
		osChown = oldChown
	})

	where := t.TempDir()
	secrets := []string{"file-content-secret", "shadow-hash-secret", "group-password-secret", "user-password-secret"}
	if err := ensureWriteFile(filepath.Join(where, "plain-secret"), []byte(secrets[0]), 0o600, os.Getuid(), os.Getgid()); err != nil {
		t.Fatal(err)
	}
	if err := writeShadows([]passwd.Shadow{{Name: "alice", Password: secrets[1]}}, where); err != nil {
		t.Fatal(err)
	}
	if err := writeGroups([]passwd.Group{{Name: "staff", Password: secrets[2], GID: os.Getgid()}}, where); err != nil {
		t.Fatal(err)
	}
	if err := writeUsers([]passwd.User{{Name: "alice", Password: secrets[3], UID: os.Getuid(), GID: os.Getgid(), Home: "/", Shell: "/bin/false"}}, where); err != nil {
		t.Fatal(err)
	}
	if err := writeFiles([]sysroot.File{{Filename: "/etc/private", Content: []byte(secrets[0]), Mode: 0o600, UID: os.Getuid(), GID: os.Getgid()}}, where); err != nil {
		t.Fatal(err)
	}

	for _, secret := range secrets {
		if strings.Contains(output.String(), secret) {
			t.Fatalf("trace log leaked sensitive value %q: %s", secret, output.String())
		}
	}
}
