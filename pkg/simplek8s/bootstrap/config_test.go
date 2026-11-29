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

package bootstrap

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/disk"
	"github.com/diskfs/go-diskfs/filesystem"
	"github.com/diskfs/go-diskfs/partition/gpt"
	"github.com/goccy/go-yaml"

	"github.com/simplek8s/simplek8s-init/pkg/linux/mount"
)

func Test_simple_marshal(t *testing.T) {
	want := []byte(`version: "1"
users:
- name: user1
  password_hash: password1
  ssh_authorized_keys:
  - something
`)
	c := Config{
		Version: "1",
		Users: []User{
			{
				Name:         "user1",
				PasswordHash: new("password1"),
				SSHAuthorizedKeys: []string{
					"something",
				},
			},
		},
	}
	got, err := yaml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got: %s, want: %s", got, want)
	}
}

func Test_simple_unmarshal(t *testing.T) {
	want := &Config{
		Version: "1",
		Users: []User{
			{
				Name:         "user1",
				PasswordHash: new("password1"),
				SSHAuthorizedKeys: []string{
					"something",
				},
			},
			{
				Name:         "user2",
				PasswordHash: new("password2"),
				SSHAuthorizedKeys: []string{
					"something_more",
				},
			},
		},
	}
	yml := `version: "1"
users:
- name: user1
  password_hash: password1
  ssh_authorized_keys:
  - something
- name: user2
  passwordHash: password2
  sshAuthorizedKeys:
  - something_more
`
	got, err := unmarshal([]byte(yml))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got: %v, want: %v", got, want)
	}
}

func Test_unmarshal(t *testing.T) {
	type args struct {
		yamlContent []byte
	}
	tests := []struct {
		name    string
		args    args
		want    *Config
		wantErr bool
	}{
		{
			name: "static ip network",
			args: args{
				yamlContent: []byte(`
storage:
  files:
    - path: /etc/systemd/network/50-en-static.network
      content: |
        [Match]
        Name=en*

        [Network]
        Address=192.168.1.50/24
        Gateway=192.168.1.1
        DNS=8.8.8.8
`),
			},
			want: &Config{
				Version: ConfigVersion1,
				Storage: &Storage{
					Files: []File{
						{
							Path: "/etc/systemd/network/50-en-static.network",
							Content: new(`[Match]
Name=en*

[Network]
Address=192.168.1.50/24
Gateway=192.168.1.1
DNS=8.8.8.8
`),
						},
					},
				},
			},
			wantErr: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := unmarshal(tt.args.yamlContent)
			if (err != nil) != tt.wantErr {
				t.Errorf("error: %v, wantErr: %v", err, tt.wantErr)
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got: %v, want: %v", got, tt.want)
			}
		})
	}
}

func Test_resolveFlags(t *testing.T) {
	tests := []struct {
		name      string
		opts      []string
		wantFlags mount.MountFlag
		wantData  string
	}{
		{
			name:      "defaults is a no-op like mount(8)",
			opts:      []string{"defaults"},
			wantFlags: 0,
			wantData:  "",
		},
		{
			name:      "known flags go to Flags, fs data goes to Data",
			opts:      []string{"rw", "relatime", "discard"},
			wantFlags: mount.MountFlagRelATime,
			wantData:  "discard",
		},
		{
			name:      "whitespace around options is ignored",
			opts:      []string{"rw", " relatime ", " discard"},
			wantFlags: mount.MountFlagRelATime,
			wantData:  "discard",
		},
		{
			name:      "empty entries are skipped",
			opts:      []string{"ro", "", "nosuid"},
			wantFlags: mount.MountFlagReadOnly | mount.MountFlagNoSUID,
			wantData:  "",
		},
		{
			name:      "unknown key=value passes through as fs data",
			opts:      []string{"uid=1000"},
			wantFlags: 0,
			wantData:  "uid=1000",
		},
		{
			name:      "unknown bare word passes through as fs data",
			opts:      []string{"noexec", "foo"},
			wantFlags: mount.MountFlagNoExec,
			wantData:  "foo",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotFlags, gotData := resolveFlags(tt.opts)
			if gotFlags != tt.wantFlags {
				t.Errorf("resolveFlags() flags = %v, want %v", gotFlags, tt.wantFlags)
			}
			if gotData != tt.wantData {
				t.Errorf("resolveFlags() data = %q, want %q", gotData, tt.wantData)
			}
		})
	}
}

func Test_getYamlContent(t *testing.T) {
	// Disk
	tmpdir := t.TempDir()
	diskFilename := filepath.Join(tmpdir, "disk.img")
	diskSize := int64(1024 * 1024 * 100)
	diskImage, err := diskfs.Create(diskFilename, diskSize, diskfs.SectorSizeDefault)
	if err != nil {
		t.Fatal(err)
	}

	// Partition
	pTable := &gpt.Table{
		ProtectiveMBR: true,
		Partitions: []*gpt.Partition{
			{
				Type: gpt.EFISystemPartition,
				Size: uint64(1024 * 1024 * 90),
				Name: "EFI",
			},
		},
	}
	if err := diskImage.Partition(pTable); err != nil {
		t.Fatal(err)
	}

	// Filesystem
	filesystem, err := diskImage.CreateFilesystem(disk.FilesystemSpec{
		Partition:   1,
		FSType:      filesystem.TypeFat32,
		VolumeLabel: "EFI System",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Directory
	if err := filesystem.Mkdir("/EFI/simplek8s"); err != nil {
		t.Fatal(err)
	}

	// File
	if file, err := filesystem.OpenFile("/EFI/simplek8s/simplek8s.yaml", os.O_SYNC|os.O_CREATE|os.O_RDWR); err != nil {
		t.Fatal(err)
	} else {
		defer file.Close()
		if _, err := file.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
	}

	// Test yaml content
	if where, yaml, err := getYamlContent([]string{diskFilename}); err != nil {
		t.Error(err)
	} else if yaml != nil {
		t.Log(where, yaml)
	} else {
		t.Fatal("yaml content is empty")
	}

	//TODO: Add test cases.
	//
	// type args struct {
	// 	directories  []string
	// 	blockDevices []string
	// }
	// tests := []struct {
	// 	name    string
	// 	args    args
	// 	want    []byte
	// 	wantErr bool
	// }{
	// 	{
	// 		name:    "disk with partitions, root path",
	// 		wantErr: false,
	// 	},
	// 	{
	// 		name:    "disk without partitions, root path",
	// 		wantErr: false,
	// 	},
	// 	{
	// 		name:    "disk efi partition, root path",
	// 		wantErr: false,
	// 	},
	// 	{
	// 		name:    "disk efi partition, simplek8s path",
	// 		wantErr: false,
	// 	},
	// 	{
	// 		name:    "disk efi partition, efi path",
	// 		wantErr: false,
	// 	},
	// 	{
	// 		name:    "disk efi partition, efi/simplek8s path",
	// 		wantErr: false,
	// 	},
	// 	{
	// 		name:    "disk efi partition, boot path",
	// 		wantErr: false,
	// 	},
	// 	{
	// 		name:    "disk efi partition, boot/simplek8s path",
	// 		wantErr: false,
	// 	},
	// }
	// for _, tt := range tests {
	// 	t.Run(tt.name, func(t *testing.T) {
	// 		got, err := getYamlContent(tt.args.directories, tt.args.blockDevices)
	// 		if (err != nil) != tt.wantErr {
	// 			t.Errorf("getYamlContent() error = %v, wantErr %v", err, tt.wantErr)
	// 			return
	// 		}
	// 		if !reflect.DeepEqual(got, tt.want) {
	// 			t.Errorf("getYamlContent() = %v, want %v", got, tt.want)
	// 		}
	// 	})
	// }
}

func TestUnmarshalRejectsUnknownFields(t *testing.T) {
	_, err := unmarshal([]byte("version: \"1\"\nuserss:\n  - name: admin\n"))
	if err == nil {
		t.Fatal("expected an error for an unknown field")
	}
}

func TestUnmarshalRejectsUnsupportedVersion(t *testing.T) {
	_, err := unmarshal([]byte("version: \"2\"\n"))
	if err == nil {
		t.Fatal("expected an error for an unsupported version")
	}
}

func TestParseFileModeSpecialBits(t *testing.T) {
	tests := []struct {
		in      string
		want    fs.FileMode
		wantErr bool
	}{
		{in: "0755", want: 0o755},
		{in: "755", want: 0o755},
		{in: "4755", want: 0o755 | fs.ModeSetuid},
		{in: "2755", want: 0o755 | fs.ModeSetgid},
		{in: "1777", want: 0o777 | fs.ModeSticky},
		{in: "999", wantErr: true},
		{in: "17777", wantErr: true},
	}
	for _, tt := range tests {
		got, err := parseFileMode(tt.in, 0o644)
		if (err != nil) != tt.wantErr {
			t.Fatalf("parseFileMode(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
		}
		if err == nil && got != tt.want {
			t.Fatalf("parseFileMode(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

// The image generator in simplek8s-buildroot writes simplek8s.yaml without a
// version key, and nodes in the field run such a file, so an absent version
// must mean "1". The deprecated key names are covered too: they are what those
// deployed files use.
func TestUnmarshalVersionIsOptional(t *testing.T) {
	doc := `users:
  - name: "root"
    passwordHash: "$6$hash"
    sshAuthorizedKeys:
      - "ssh-ed25519 AAAATEST"
storage:
  mounts:
    - what: /dev/disk/by-label/var
      where: /var
`
	cfg, err := unmarshal([]byte(doc))
	if err != nil {
		t.Fatalf("unmarshal() error = %v", err)
	}
	if cfg.Version != ConfigVersion1 {
		t.Fatalf("Version = %q, want %q", cfg.Version, ConfigVersion1)
	}
	if len(cfg.Users) != 1 {
		t.Fatalf("Users = %d, want 1", len(cfg.Users))
	}
	if cfg.Users[0].PasswordHash == nil {
		t.Fatal("passwordHash was not carried over to password_hash")
	}
	if len(cfg.Users[0].SSHAuthorizedKeys) != 1 {
		t.Fatalf("sshAuthorizedKeys = %d, want 1", len(cfg.Users[0].SSHAuthorizedKeys))
	}
	if cfg.Storage == nil || len(cfg.Storage.Mounts) != 1 {
		t.Fatal("storage.mounts was not decoded")
	}
}
