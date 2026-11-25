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
	"reflect"
	"strings"
	"testing"

	"github.com/simplek8s/simplek8s-init/pkg/linux/mount"
	"github.com/simplek8s/simplek8s-init/pkg/linux/passwd"
	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/bootstrap"
	sr "github.com/simplek8s/simplek8s-init/pkg/simplek8s/sysroot"

	"go.openly.dev/pointy"
)

func TestFeedSysrootByBootstrapConfig(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Groups: []bootstrap.Group{
			{
				GID:    pointy.Int(985),
				Name:   "users",
				System: pointy.Bool(true),
			},
			{
				Name:   "video",
				System: pointy.Bool(true),
			},
			{
				Name:   "dev_user",
				System: pointy.Bool(false),
			},
		},
		Users: []bootstrap.User{
			{
				UID:          pointy.Int(0),
				GID:          pointy.Int(0),
				Name:         "root",
				PasswordHash: pointy.String("$6$vV10BRFDn5d3U4.w$9lEgwXZSjXvfqTa161UucWRbTlj53LlokWQ0GYpac3Ralola5UFHsKQ7Xbl7SuWuCuSv19usBGLOXxTkLLgv91"),
				SSHAuthorizedKeys: []string{
					"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAICOJHHXFdcBLMAviMAHgQvCuzpnLmzXxatIL6IUe7b6W salvador.joseluis@gmail.com",
					"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAACAQC/F0iA8E/95yYMLAyRTGgW9VFQgljQPcX3rL+nE/mjw9jLh/1OtHM/Glu+kkXwYsOv06tCJOIGsUX0itjaAiGU1BaZa2NyUlHBgHzh7MmF1cNKdRK8+NTO7evLzQOMYPOP8rVuoyYhaBjXc5amP5gMndQnZkabP6wbjvbi+rldFE0hmXLaj0rI8eJI/hjk/ra+cH+kaqx93eZqTL4WRdHw821DESSbiU9m8hUJif4AyhKw41iKosvUTVDmoJ9O5Ed6Rid+hN1DUei1QF8sXjrPxBChKQSMEvnU5XBmFUpxi9VL85kVZVGKKdm7D9VHsI2fIMexMV7BbdP62636T3wKgl9fgn1QGYsVZ3eEbDVIK0WY+wJB9b7o3MS+Os9tT4mXO27BN4cCEuV6Mgbt0Qt1YFG/jVaVSTuecOoHkcCrue8tseqEKE4qwJvL73NJ8pxjBml2L1m/unQaBlbCJpkpgLFv1GS4C8NEnZwJfC9BoXvo/TfDMbTr1zdxT+hQqubpizqq0KeWFOPojGMRhdri0fXUuPkpaqQr95KAJ5q6Awp7AOC/v4tPCePPW6clzHspITVmEGpGUTErD2ASrChGNkr/7s+nICqpK5qQRdvZHRUvfa/WUPsrpFiR6cnRPM/dpe771chVSf6e4U5KyOHduGBhuXPFaL17O22cjsG7aQ== salvador.joseluis@gmail.com",
				},
				Groups: []string{
					"users",
				},
				System: pointy.Bool(false),
				Gecos:  pointy.String("Super User"),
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
					Type:    pointy.String("ext4"),
					Options: pointy.String("rw,relatime,discard"),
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
					Type:    pointy.String("ext4"),
					Options: pointy.String("defaults"),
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

func TestFeedSysrootSystemUserDoesNotOwnRoot(t *testing.T) {
	config := bootstrap.Config{
		Version: bootstrap.ConfigVersion1,
		Users: []bootstrap.User{{
			Name:              "svc",
			System:            pointy.Bool(true),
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
			{Name: "../evil", GID: pointy.Int(1500)},
			{Name: "good-group", GID: pointy.Int(1501)},
		},
		Users: []bootstrap.User{
			{Name: "bad name", UID: pointy.Int(1500), GID: pointy.Int(1500)},
			{Name: "../evil", UID: pointy.Int(1501), GID: pointy.Int(1501)},
			{Name: "good.user", UID: pointy.Int(1502), GID: pointy.Int(1501)},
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
				{Path: "/../../etc/passwd", Content: pointy.String("x")},
				{Path: "/", Content: pointy.String("x")},
				{Path: "/etc/../shadow", Content: pointy.String("x")},
				{Path: "/etc/okfile", Content: pointy.String("x")},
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
