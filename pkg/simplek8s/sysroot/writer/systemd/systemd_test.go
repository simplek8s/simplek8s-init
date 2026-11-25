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
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/simplek8s/simplek8s-init/pkg/linux/passwd"
	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/sysroot"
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
	if _, err := os.Stat(filepath.Join(where, "/run/tmpfiles.d/home-alice.conf")); err != nil {
		t.Fatalf("normal user home tmpfiles entry missing: %v", err)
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

	err := writeDirectories([]sysroot.Directory{{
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
	where := t.TempDir()
	dst := filepath.Join(where, "srv", "data")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "old.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := writeDirectories([]sysroot.Directory{{
		Overwrite: true, Path: "/srv/data", Mode: 0o755, UID: os.Getuid(), GID: os.Getgid(),
	}}, where)
	if err != nil {
		t.Fatal(err)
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

	err := writeDirectories([]sysroot.Directory{{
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
