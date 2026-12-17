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

package bootstrap_test

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/simplek8s/simplek8s-init/pkg/linux/mount"
	"github.com/simplek8s/simplek8s-init/pkg/linux/passwd"
	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/bootstrap"
	sr "github.com/simplek8s/simplek8s-init/pkg/simplek8s/sysroot"
	log "github.com/sirupsen/logrus"
)

func TestFeedSysrootByBootstrapConfig(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Groups: []bootstrap.Group{
			{
				GID:    new(985),
				Name:   "users",
				System: new(true),
			},
			{
				Name:   "video",
				System: new(true),
			},
			{
				Name:   "dev_user",
				System: new(false),
			},
		},
		Users: []bootstrap.User{
			{
				UID:          new(0),
				GID:          new(0),
				Name:         "root",
				PasswordHash: new("$6$vV10BRFDn5d3U4.w$9lEgwXZSjXvfqTa161UucWRbTlj53LlokWQ0GYpac3Ralola5UFHsKQ7Xbl7SuWuCuSv19usBGLOXxTkLLgv91"),
				SSHAuthorizedKeys: []string{
					"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICOJHHXFdcBLMAviMAHgQvCuzpnLmzXxatIL6IUe7b6W salvador.joseluis@gmail.com",
					"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAACAQC/F0iA8E/95yYMLAyRTGgW9VFQgljQPcX3rL+nE/mjw9jLh/1OtHM/Glu+kkXwYsOv06tCJOIGsUX0itjaAiGU1BaZa2NyUlHBgHzh7MmF1cNKdRK8+NTO7evLzQOMYPOP8rVuoyYhaBjXc5amP5gMndQnZkabP6wbjvbi+rldFE0hmXLaj0rI8eJI/hjk/ra+cH+kaqx93eZqTL4WRdHw821DESSbiU9m8hUJif4AyhKw41iKosvUTVDmoJ9O5Ed6Rid+hN1DUei1QF8sXjrPxBChKQSMEvnU5XBmFUpxi9VL85kVZVGKKdm7D9VHsI2fIMexMV7BbdP62636T3wKgl9fgn1QGYsVZ3eEbDVIK0WY+wJB9b7o3MS+Os9tT4mXO27BN4cCEuV6Mgbt0Qt1YFG/jVaVSTuecOoHkcCrue8tseqEKE4qwJvL73NJ8pxjBml2L1m/unQaBlbCJpkpgLFv1GS4C8NEnZwJfC9BoXvo/TfDMbTr1zdxT+hQqubpizqq0KeWFOPojGMRhdri0fXUuPkpaqQr95KAJ5q6Awp7AOC/v4tPCePPW6clzHspITVmEGpGUTErD2ASrChGNkr/7s+nICqpK5qQRdvZHRUvfa/WUPsrpFiR6cnRPM/dpe771chVSf6e4U5KyOHduGBhuXPFaL17O22cjsG7aQ== salvador.joseluis@gmail.com",
				},
				Groups: []string{
					"users",
				},
				System: new(false),
				Gecos:  new("Super User"),
			},
			{
				Name: "rpi",
				SSHAuthorizedKeys: []string{
					"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDnSPJEpeYRLtS0ebiKuFFu2owz4Jwz7vQZ0FcAUARbb opencode@opencode-test",
				},
				Groups: []string{
					"users",
					"dev_user",
				},
			},
		},
		Storage: &bootstrap.Storage{
			Mounts: []bootstrap.Mount{
				{
					What:    "/dev/disk/by-label/var",
					Where:   "/var",
					Type:    new("ext4"),
					Options: new("rw,relatime,discard"),
					After:   nil,
				},
				{
					What:    "/dev/disk/by-label/etc",
					Where:   "/etc",
					Type:    nil,
					Options: nil,
					After:   nil,
				},
			},
		},
	}

	want := &sr.Sysroot{
		Shadows: []passwd.Shadow{
			passwd.NewShadow(passwd.Shadow{
				Name:     "root",
				Password: "$6$vV10BRFDn5d3U4.w$9lEgwXZSjXvfqTa161UucWRbTlj53LlokWQ0GYpac3Ralola5UFHsKQ7Xbl7SuWuCuSv19usBGLOXxTkLLgv91",
			}),
			// Keys without password hash must unlock the account
			// ("*") instead of leaving it "!unprovisioned", or
			// sshd would refuse even public key authentication.
			passwd.NewShadow(passwd.Shadow{
				Name:     "rpi",
				Password: "*",
			}),
		},
		Groups: []passwd.Group{
			{
				Name:     "root",
				Password: "",
				GID:      0,
				UserList: []string{
					"root",
				},
			},
			{
				Name:     "users",
				Password: "",
				GID:      985,
				UserList: []string{
					"root",
					"rpi",
				},
			},
			{
				Name:     "video",
				Password: "",
				GID:      999,
				UserList: []string{},
			},
			{
				Name:     "rpi",
				Password: "",
				GID:      1000,
				UserList: []string{
					"rpi",
				},
			},
			{
				Name:     "dev_user",
				Password: "",
				GID:      1001,
				UserList: []string{
					"rpi",
				},
			},
		},
		Users: []passwd.User{
			{
				Name:     "root",
				Password: "x",
				UID:      0,
				GID:      0,
				Gecos:    "Super User",
				Home:     "/root",
				Shell:    "/usr/bin/sh",
			},
			{
				Name:     "rpi",
				Password: "x",
				UID:      1000,
				GID:      1000,
				Gecos:    "",
				Home:     "/home/rpi",
				Shell:    "/usr/bin/sh",
			},
		},
		Mounts: []mount.MountPoint{
			{
				Target: "/var",
				Chmod:  0o755,
				Source: "/dev/disk/by-label/var",
				Fstype: "ext4",
				Flags:  mount.MountFlagReadWrite | mount.MountFlagRelATime,
				Data:   "discard",
			},
			{
				Target: "/etc",
				Chmod:  0o755,
				Source: "/dev/disk/by-label/etc",
				Fstype: "",
				Flags:  0,
				Data:   "",
			},
		},
		Links: nil,
		Directories: []sr.Directory{
			{
				Overwrite: false,
				Path:      "/root",
				Mode:      0o750,
				UID:       0,
				GID:       0,
			},
			{
				Overwrite: false,
				Path:      "/root/.ssh",
				Mode:      0o700,
				UID:       0,
				GID:       0,
			},
			{
				Overwrite: false,
				Path:      "/home/rpi",
				Mode:      0o750,
				UID:       1000,
				GID:       1000,
			},
			{
				Overwrite: false,
				Path:      "/home/rpi/.ssh",
				Mode:      0o700,
				UID:       1000,
				GID:       1000,
			},
		},
		Files: []sr.File{
			{
				Overwrite: false,
				Filename:  "/root/.ssh/authorized_keys",
				Content:   []byte(strings.Join(config.Users[0].SSHAuthorizedKeys, "\n") + "\n"),
				Mode:      0o600,
				UID:       0,
				GID:       0,
			},
			{
				Overwrite: false,
				Filename:  "/home/rpi/.ssh/authorized_keys",
				Content:   []byte(strings.Join(config.Users[1].SSHAuthorizedKeys, "\n") + "\n"),
				Mode:      0o600,
				UID:       1000,
				GID:       1000,
			},
			{
				Overwrite: true,
				Filename:  "/run/simplek8s/simplek8s.yaml",
				Content:   []byte(config.String()),
				Mode:      0o400,
				UID:       0,
				GID:       0,
			},
		},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	} else if !reflect.DeepEqual(sysroot, want) {
		t.Fatalf("got: %v, want: %v", sysroot, want)
	}
}

func TestFeedSysrootByBootstrapConfigMountDefaults(t *testing.T) {
	// Regression test: `options: defaults` must not reach the mount syscall
	// as filesystem data (ext4 rejects it with "Unknown parameter
	// 'defaults'"). Like mount(8), it is a no-op.
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Storage: &bootstrap.Storage{
			Mounts: []bootstrap.Mount{
				{
					What:    "/dev/disk/by-label/var",
					Where:   "/var",
					Type:    new("ext4"),
					Options: new("defaults"),
				},
			},
		},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	}
	if len(sysroot.Mounts) != 1 {
		t.Fatalf("got %d mounts, want 1", len(sysroot.Mounts))
	}
	got := sysroot.Mounts[0]
	if got.Data != "" {
		t.Errorf("got data %q, want empty (defaults must be a no-op)", got.Data)
	}
	if got.Source != "/dev/disk/by-label/var" || got.Target != "/var" || got.Fstype != "ext4" {
		t.Errorf("unexpected mountpoint: %+v", got)
	}
}

func TestFeedSysrootRejectsInvalidIDs(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Groups: []bootstrap.Group{
			{Name: "bad-small", GID: new(-1)},
			{Name: "bad-large", GID: new(1 << 32)},
			{Name: "ok-group", GID: new(1500)},
		},
		Users: []bootstrap.User{
			{Name: "bad-small", UID: new(-1), GID: new(1500)},
			{Name: "bad-large", UID: new(1 << 32), GID: new(1500)},
			{Name: "ok-user", UID: new(1501), GID: new(1500)},
		},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	}

	for _, g := range sysroot.Groups {
		if g.Name == "bad-small" || g.Name == "bad-large" {
			t.Fatalf("group with invalid gid was kept: %+v", g)
		}
	}
	for _, u := range sysroot.Users {
		if u.Name == "bad-small" || u.Name == "bad-large" {
			t.Fatalf("user with invalid uid/gid was kept: %+v", u)
		}
	}
	if len(sysroot.Users) != 1 || sysroot.Users[0].Name != "ok-user" {
		t.Fatalf("users = %+v, want only ok-user", sysroot.Users)
	}
}

// A user named like a group declared in `groups:` must reuse that group
// instead of creating a second group with the same name and another GID.
func TestFeedSysrootDoesNotDuplicateGroupNames(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Groups: []bootstrap.Group{
			{Name: "ops", GID: new(1500)},
			{Name: "devs"},
		},
		Users: []bootstrap.User{
			{Name: "ops", UID: new(1500)},
			{Name: "devs", UID: new(1501)},
		},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	}

	seen := map[string]int{}
	for _, g := range sysroot.Groups {
		seen[g.Name]++
	}
	if seen["ops"] != 1 || seen["devs"] != 1 {
		t.Fatalf("group names repeated: %v (groups: %+v)", seen, sysroot.Groups)
	}
	for _, u := range sysroot.Users {
		groupGID := -1
		for _, g := range sysroot.Groups {
			if g.Name == u.Name {
				groupGID = g.GID
			}
		}
		if u.GID != groupGID {
			t.Fatalf("user %q gid = %d, want the matching group's gid %d", u.Name, u.GID, groupGID)
		}
	}
}

func TestFeedSysrootSystemUserDoesNotOwnRoot(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Users: []bootstrap.User{{
			Name:              "svc",
			System:            new(true),
			SSHAuthorizedKeys: []string{"ssh-ed25519 AAAATEST"},
		}},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	}

	for _, d := range sysroot.Directories {
		if d.Path == "/" || strings.Contains(d.Path, ".ssh") {
			t.Fatalf("system user must not get root or ssh directory: %+v", d)
		}
	}
	for _, f := range sysroot.Files {
		if strings.Contains(f.Filename, ".ssh") {
			t.Fatalf("system user must not get ssh files: %+v", f)
		}
	}
	if len(sysroot.Users) != 1 {
		t.Fatalf("got %d users, want 1", len(sysroot.Users))
	}
	if sysroot.Users[0].Home != "/" {
		t.Fatalf("system user home = %q, want /", sysroot.Users[0].Home)
	}
}

func TestFeedSysrootRejectsInvalidNames(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Groups: []bootstrap.Group{
			{Name: "../evil", GID: new(1500)},
			{Name: "good-group", GID: new(1501)},
		},
		Users: []bootstrap.User{
			{Name: "bad name", UID: new(1500), GID: new(1500)},
			{Name: "../evil", UID: new(1501), GID: new(1501)},
			{Name: "good.user", UID: new(1502), GID: new(1501)},
		},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	}

	for _, u := range sysroot.Users {
		if u.Name != "good.user" {
			t.Fatalf("unexpected user kept: %q", u.Name)
		}
	}
	for _, g := range sysroot.Groups {
		if g.Name == "../evil" || g.Name == "bad name" {
			t.Fatalf("unexpected group kept: %q", g.Name)
		}
	}
	foundGoodGroup := false
	for _, g := range sysroot.Groups {
		if g.Name == "good-group" {
			foundGoodGroup = true
		}
	}
	if !foundGoodGroup {
		t.Fatal("valid group was dropped")
	}
}

func TestFeedSysrootRejectsUnsafePaths(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Storage: &bootstrap.Storage{
			Mounts: []bootstrap.Mount{
				{What: "/dev/sda1", Where: "/"},
				{What: "/dev/sda1", Where: "/usr"},
				{What: "/dev/sda1", Where: "/../var"},
				{What: "/dev/sda1", Where: "/var/data"},
			},
			Links: []bootstrap.Link{
				{Path: "/../../etc/evil", Target: "/etc/passwd"},
				{Path: "/etc/oklink", Target: "/root/ok"},
			},
			Directories: []bootstrap.Directory{
				{Path: "/../etc/evildir"},
				{Path: "/etc/okdir"},
			},
			Files: []bootstrap.File{
				{Path: "/../../etc/passwd", Content: new("x")},
				{Path: "/", Content: new("x")},
				{Path: "/etc/../shadow", Content: new("x")},
				{Path: "/etc/okfile", Content: new("x")},
			},
		},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	}

	if len(sysroot.Mounts) != 1 || sysroot.Mounts[0].Target != "/var/data" {
		t.Fatalf("unexpected mounts: %+v", sysroot.Mounts)
	}
	if len(sysroot.Links) != 1 || sysroot.Links[0].Path != "/etc/oklink" {
		t.Fatalf("unexpected links: %+v", sysroot.Links)
	}
	if len(sysroot.Directories) != 1 || sysroot.Directories[0].Path != "/etc/okdir" {
		t.Fatalf("unexpected directories: %+v", sysroot.Directories)
	}
	for _, f := range sysroot.Files {
		if f.Filename == "/etc/okfile" {
			return
		}
	}
	t.Fatalf("valid file missing; files: %+v", sysroot.Files)
}

func TestFeedSysrootCollectsBootWarnings(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Groups:  []bootstrap.Group{{Name: "../evil", GID: new(1500)}},
	}
	sysroot := &sr.Sysroot{}

	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatalf("FeedSysrootByBootstrapConfig() error = %v", err)
	}

	if len(sysroot.Warnings) != 1 {
		t.Fatalf("warnings = %v, want the skipped group", sysroot.Warnings)
	}
	if !strings.Contains(sysroot.Warnings[0], "../evil") || !strings.Contains(sysroot.Warnings[0], "invalid name") {
		t.Fatalf("warning = %q, want the group name and the reason", sysroot.Warnings[0])
	}
	for _, f := range sysroot.Files {
		if strings.Contains(f.Filename, "issue.d") {
			t.Fatalf("the feeder must not write issue files, got %q", f.Filename)
		}
	}
}

// `owner: root:root` is common in configs that never declare the root user or
// group. Resolving it to 0:0 keeps those files, directories and links instead
// of silently skipping them, while unknown names are still rejected.
func TestFeedSysrootResolvesRootOwnerWithoutDeclaration(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Storage: &bootstrap.Storage{
			Links: []bootstrap.Link{
				{Path: "/etc/oklink", Target: "/root/ok", Owner: new("root:root")},
				{Path: "/etc/badowner", Target: "/root/ok", Owner: new("nosuch:nosuch")},
			},
			Directories: []bootstrap.Directory{
				{Path: "/root/owneddir", Owner: new("root:root")},
			},
			Files: []bootstrap.File{
				{Path: "/etc/ownedfile", Content: new("x"), Owner: new("root:root")},
			},
		},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	}

	assertRootOwnedLink(t, sysroot)
	assertRootOwnedDirectory(t, sysroot)
	assertRootOwnedFile(t, sysroot)
	assertUnknownOwnerWarning(t, sysroot)
}

func assertRootOwnedLink(t *testing.T, sysroot *sr.Sysroot) {
	t.Helper()
	if len(sysroot.Links) != 1 || sysroot.Links[0].Path != "/etc/oklink" {
		t.Fatalf("unexpected links: %+v", sysroot.Links)
	}
	if sysroot.Links[0].UID != 0 || sysroot.Links[0].GID != 0 {
		t.Fatalf("link owner = %d:%d, want 0:0", sysroot.Links[0].UID, sysroot.Links[0].GID)
	}
}

func assertRootOwnedDirectory(t *testing.T, sysroot *sr.Sysroot) {
	t.Helper()
	foundDir := false
	for _, d := range sysroot.Directories {
		if d.Path != "/root/owneddir" {
			continue
		}
		foundDir = true
		if d.UID != 0 || d.GID != 0 {
			t.Fatalf("directory owner = %d:%d, want 0:0", d.UID, d.GID)
		}
	}
	if !foundDir {
		t.Fatalf("directory with root owner was skipped: %+v", sysroot.Directories)
	}
}

func assertRootOwnedFile(t *testing.T, sysroot *sr.Sysroot) {
	t.Helper()
	foundFile := false
	for _, f := range sysroot.Files {
		if f.Filename != "/etc/ownedfile" {
			continue
		}
		foundFile = true
		if f.UID != 0 || f.GID != 0 {
			t.Fatalf("file owner = %d:%d, want 0:0", f.UID, f.GID)
		}
	}
	if !foundFile {
		t.Fatalf("file with root owner was skipped: %+v", sysroot.Files)
	}
}

func assertUnknownOwnerWarning(t *testing.T, sysroot *sr.Sysroot) {
	t.Helper()
	warned := false
	for _, w := range sysroot.Warnings {
		if strings.Contains(w, "nosuch") && strings.Contains(w, "invalid owner") {
			warned = true
		}
	}
	if !warned {
		t.Fatalf("unknown owner was not reported: %v", sysroot.Warnings)
	}
}

// A hard link target is a path inside the new root, so a relative or
// ".."-containing target must be skipped with a warning: the writer would
// otherwise abort on the first bad entry and drop every later one.
func TestFeedSysrootSkipsInvalidHardLinkTarget(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Storage: &bootstrap.Storage{
			Links: []bootstrap.Link{
				{Path: "/usr/local/bin/relative", Target: "usr/bin/tool", Hard: new(true)},
				{Path: "/usr/local/bin/parent", Target: "/usr/../etc/passwd", Hard: new(true)},
				{Path: "/usr/local/bin/ok", Target: "/usr/bin/tool", Hard: new(true)},
				// A relative symlink target is legitimate.
				{Path: "/etc/relative-symlink", Target: "../root/file"},
			},
		},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatalf("FeedSysrootByBootstrapConfig() error = %v", err)
	}

	var paths []string
	for _, l := range sysroot.Links {
		paths = append(paths, l.Path)
	}
	if len(paths) != 2 || paths[0] != "/usr/local/bin/ok" || paths[1] != "/etc/relative-symlink" {
		t.Fatalf("links = %v, want the valid hard link and the relative symlink", paths)
	}

	invalid := 0
	for _, w := range sysroot.Warnings {
		if strings.Contains(w, "invalid hard link target") {
			invalid++
		}
	}
	if invalid != 2 {
		t.Fatalf("warnings = %v, want one per invalid hard link target", sysroot.Warnings)
	}
}

// Only the SSH keys are dropped for a user without a home; the user itself is
// still created, and the warning must not claim otherwise.
func TestFeedSysrootWarnsThatOnlySSHKeysAreSkipped(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Users: []bootstrap.User{{
			Name:              "svc",
			System:            new(true),
			SSHAuthorizedKeys: []string{"ssh-ed25519 AAAATEST"},
		}},
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, config); err != nil {
		t.Fatal(err)
	}

	if len(sysroot.Users) != 1 || sysroot.Users[0].Name != "svc" {
		t.Fatalf("users = %+v, want the user to be kept", sysroot.Users)
	}
	if len(sysroot.Warnings) != 1 {
		t.Fatalf("warnings = %v, want the ssh keys warning", sysroot.Warnings)
	}
	w := sysroot.Warnings[0]
	if strings.Contains(w, "skipped:") {
		t.Fatalf("warning claims the user was skipped: %q", w)
	}
	if !strings.Contains(w, "ssh keys") {
		t.Fatalf("warning = %q, want it to mention the ssh keys", w)
	}
}

func TestFeedSysrootTraceDoesNotLogSecrets(t *testing.T) {
	logger := log.StandardLogger()
	oldOut, oldLevel, oldFormatter := logger.Out, logger.Level, logger.Formatter
	var output bytes.Buffer
	logger.SetOutput(&output)
	logger.SetLevel(log.TraceLevel)
	logger.SetFormatter(&log.TextFormatter{DisableTimestamp: true, DisableColors: true})
	t.Cleanup(func() {
		logger.SetOutput(oldOut)
		logger.SetLevel(oldLevel)
		logger.SetFormatter(oldFormatter)
	})

	passwordHash := "$6$private-password-hash"
	sshKey := "ssh-ed25519 PRIVATE-KEY-MATERIAL"
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Users: []bootstrap.User{{
			Name:              "logtest",
			PasswordHash:      &passwordHash,
			SSHAuthorizedKeys: []string{sshKey},
		}},
	}
	if err := bootstrap.FeedSysrootByBootstrapConfig(&sr.Sysroot{}, config); err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{passwordHash, sshKey} {
		if strings.Contains(output.String(), secret) {
			t.Fatalf("trace log leaked sensitive value %q: %s", secret, output.String())
		}
	}
}

func TestSystemIDRangeExhaustionSkipsAccounts(t *testing.T) {
	const accountCount = 1000
	users := make([]bootstrap.User, accountCount)
	for i := range users {
		users[i] = bootstrap.User{
			Name:   fmt.Sprintf("svc%04d", i),
			System: new(true),
		}
	}

	sysroot := &sr.Sysroot{}
	if err := bootstrap.FeedSysrootByBootstrapConfig(sysroot, bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Users:   users,
	}); err != nil {
		t.Fatal(err)
	}

	if len(sysroot.Users) != 999 {
		t.Fatalf("users = %d, want 999; warnings: %v", len(sysroot.Users), sysroot.Warnings)
	}
	if len(sysroot.Groups) != 999 {
		t.Fatalf("groups = %d, want 999; warnings: %v", len(sysroot.Groups), sysroot.Warnings)
	}

	uids := make(map[int]bool, len(sysroot.Users))
	for _, user := range sysroot.Users {
		if user.UID < 1 || user.UID > 999 || uids[user.UID] {
			t.Fatalf("system UID %d is out of range or duplicated", user.UID)
		}
		uids[user.UID] = true
	}
	gids := make(map[int]bool, len(sysroot.Groups))
	for _, group := range sysroot.Groups {
		if group.GID < 1 || group.GID > 999 || gids[group.GID] {
			t.Fatalf("system GID %d is out of range or duplicated", group.GID)
		}
		gids[group.GID] = true
	}
	if len(sysroot.Warnings) == 0 {
		t.Fatal("expected an exhaustion warning for the skipped account")
	}
}
