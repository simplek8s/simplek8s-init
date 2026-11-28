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

package blkid

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// image builds a sparse image with `data` written at `offset`. Each fixture
// places a signature where the on-disk format puts it, so a detector that
// reads the wrong offset fails here instead of silently never matching.
func image(t *testing.T, size, offset int64, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "image")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if _, err := f.WriteAt(data, offset); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func le16(v uint16) []byte { b := make([]byte, 2); binary.LittleEndian.PutUint16(b, v); return b }
func le32(v uint32) []byte { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }
func be32(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }

// fat16BootSector lays out a 512-byte FAT16 boot sector: the label string at
// 0x36 and the 0x55AA signature at 510, which is what detectFAT checks.
func fat16BootSector() []byte {
	b := make([]byte, 512)
	b[0], b[1], b[2] = 0xEB, 0x3C, 0x90
	copy(b[0x36:], "FAT16   ")
	b[510], b[511] = 0x55, 0xAA
	return b
}

// hfsWrapper is an HFS MDB with the embedded HFS+ signature at 0x7C, the
// layout used to hide an HFS+ volume from Mac OS 9.
func hfsWrapper() []byte {
	b := make([]byte, 0x80)
	copy(b[0:], "BD")
	copy(b[0x7c:], "H+")
	return b
}

// volumeDescriptor is the 7-byte header a detector reads from a volume
// descriptor: the type byte, the "CD001" magic and the version.
func volumeDescriptor(kind byte) []byte {
	return []byte{kind, 'C', 'D', '0', '0', '1', 1}
}

// descriptorSequence lays volume descriptors out on consecutive 2048-byte
// sectors, the way an ISO9660 image stores them.
func descriptorSequence(kinds ...byte) []byte {
	b := make([]byte, 2048*len(kinds))
	for i, kind := range kinds {
		copy(b[i*2048:], volumeDescriptor(kind))
	}
	return b
}

func udfVolumeRecognitionSequence(identifiers ...string) []byte {
	b := make([]byte, 2048*len(identifiers))
	for i, identifier := range identifiers {
		copy(b[i*2048+1:], identifier)
	}
	return b
}

// zfsVdevLabel is a vdev label nvlist header: XDR encoded, big endian, with a
// non-zero nvpair size.
var zfsVdevLabel = []byte{0x1, 0x1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}

// fakeFileInfo stands in for the stat of a device node, which cannot be created
// without privileges: a block device reports a zero size in stat.
type fakeFileInfo struct {
	size int64
	mode os.FileMode
}

func (f fakeFileInfo) Name() string       { return "fake" }
func (f fakeFileInfo) Size() int64        { return f.size }
func (f fakeFileInfo) Mode() os.FileMode  { return f.mode }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return false }
func (f fakeFileInfo) Sys() any           { return nil }

func TestDetectFileSystem(t *testing.T) {
	const size = 1 << 20 // 1 MiB

	bcacheMagic := []byte("\xc6\x85\x73\xf6\x4e\x1a\x45\xca\x82\x65\xf5\x7f\x48\xba\x6d\x81")
	bcachefsMagic := []byte("\xc6\x85\x73\xf6\x66\xce\x90\xa9\xd9\x6a\x60\xcf\x80\x3d\xf7\xef")

	tests := []struct {
		name string
		path string
		want string
	}{
		// Simple signature at the start of the device.
		{"apfs", image(t, size, 32, []byte("NXSB")), "apfs"},
		{"bcache", image(t, size, 0x1000+24, bcacheMagic), "bcache"},
		{"bcachefs", image(t, size, 0x1000+24, bcachefsMagic), "bcachefs"},
		{"befs", image(t, size, 0x20, []byte("BFS1")), "befs"},
		{"befs backup copy", image(t, size, 0x200+0x20, []byte("1SFB")), "befs"},
		{"bfs", image(t, size, 0, le32(0x1BADFACE)), "bfs"},
		{"btrfs", image(t, size, 64*1024+0x40, []byte("_BHRfS_M")), "btrfs"},
		{"cramfs", image(t, size, 0, le32(0x28cd3d45)), "cramfs"},
		{"erofs", image(t, size, 1024, le32(0xE0F5E1E2)), "erofs"},
		{"exfat", image(t, size, 3, []byte("EXFAT   ")), "exfat"},
		{"ext2", image(t, size, 1024+0x38, le16(0xEF53)), "ext2"},
		{"exfs", image(t, size, 0, []byte("EXFS")), "exfs"},
		{"f2fs", image(t, size, 1024, le32(0xF2F52010)), "f2fs"},
		{"gfs", image(t, size, 64*1024, be32(0x01161970)), "gfs"},
		{"hpfs", image(t, size, 0x2000, []byte("\x49\xe8\x95\xf9")), "hpfs"},
		{"iso9660", image(t, size, 0x8000, []byte("\x01CD001")), "iso9660"},
		{"iso9660 after boot record", image(t, size, 0x8000, descriptorSequence(0, 1)), "iso9660"},
		{"jffs2 big-endian", image(t, size, 0, []byte{0x19, 0x85}), "jffs2"},
		{"jffs2 little-endian", image(t, size, 0, []byte{0x85, 0x19}), "jffs2"},
		{"jfs", image(t, size, 32*1024, []byte("JFS1")), "jfs"},
		{"minix v1 little-endian", image(t, size, 1024+0x10, le16(0x137F)), "minix"},
		{"minix v1 big-endian", image(t, size, 1024+0x10, le16(0x7F13)), "minix"},
		{"minix v2", image(t, size, 1024+0x10, le16(0x2468)), "minix"},
		{"minix v3", image(t, size, 1024+0x18, le16(0x4D5A)), "minix"},
		{"nilfs2", image(t, size, 0x400+6, le16(0x3434)), "nilfs2"},
		{"ntfs", image(t, size, 3, []byte("NTFS    ")), "ntfs"},
		{"ocfs", image(t, size, 8*1024, []byte("OracleCFS")), "ocfs"},
		{"ocfs2", image(t, size, 1024, []byte("OCFSV2")), "ocfs2"},
		{"qnx6 big-endian after boot block", image(t, size, 0x2000, be32(0x68191122)), "qnx6"},
		{"qnx6 little-endian after boot block", image(t, size, 0x2000, le32(0x68191122)), "qnx6"},
		{"qnx6 fallback at zero", image(t, size, 0, be32(0x68191122)), "qnx6"},
		{"reiserfs 3.5", image(t, size, 8*1024+0x34, []byte("ReIsErFs")), "reiserfs"},
		{"reiserfs 3.6", image(t, size, 64*1024+0x34, []byte("ReIsEr2Fs")), "reiserfs"},
		{"reiser4", image(t, size, 64*1024, []byte("ReIsEr4")), "reiser4"},
		{"romfs", image(t, size, 0, []byte("-rom1fs-")), "romfs"},
		{"squashfs", image(t, size, 0, []byte("hsqs")), "squashfs"},
		{"squashfs3", image(t, size, 0, []byte("sqsh")), "squashfs3"},
		{"swap 4K pages", image(t, size, 0xff6, []byte("SWAPSPACE2")), "swap"},
		{"swap 8K pages", image(t, size, 0x1ff6, []byte("SWAPSPACE2")), "swap"},
		{"swap 64K pages", image(t, size, 0xfff6, []byte("SWAPSPACE2")), "swap"},
		{"ubifs", image(t, size, 0, le32(0x06101831)), "ubifs"},
		{"udf", image(t, size, 0x8000, udfVolumeRecognitionSequence("BEA01", "NSR02", "TEA01")), "udf"},
		{"ufs", image(t, size, 8*1024+0x55c, be32(0x00011954)), "ufs"},
		{"ufs at 64 KiB", image(t, size, 64*1024+0x55c, be32(0x00095014)), "ufs"},
		{"ufs2", image(t, size, 0x55c, be32(0x19540119)), "ufs2"},
		{"ufs2 at 256 KiB", image(t, 1<<20, 256*1024+0x55c, be32(0x19540119)), "ufs2"},
		{"vfat", image(t, size, 0, fat16BootSector()), "vfat"},
		{"xfs", image(t, size, 0, []byte("XFSB")), "xfs"},
		{"xiafs", image(t, size, 0x23c, le32(0x012FD16D)), "xiafs"},
		{"hfs", image(t, size, 1024, []byte("BD")), "hfs"},
		{"hfsplus wrapped in hfs", image(t, size, 1024, hfsWrapper()), "hfsplus"},
		{"hfsplus", image(t, size, 1024, []byte("H+")), "hfsplus"},
		{"hfsx", image(t, size, 1024, []byte("HX")), "hfsplus"},
		{
			"zfs",
			image(t, 64<<20, 16*1024, zfsVdevLabel),
			"zfs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DetectFileSystem(tt.path)
			if err != nil {
				t.Fatalf("DetectFileSystem() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("DetectFileSystem() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDetectFileSystemUnknown(t *testing.T) {
	path := image(t, 1<<20, 0, nil)

	got, err := DetectFileSystem(path)
	if !errors.Is(err, ErrUnknownFilesystem) {
		t.Fatalf("DetectFileSystem() error = %v, want ErrUnknownFilesystem", err)
	}
	if got != "" {
		t.Fatalf("DetectFileSystem() = %q, want empty", got)
	}
}

func TestDetectUDFRequiresNSRDescriptor(t *testing.T) {
	tests := []struct {
		name        string
		identifiers []string
	}{
		{name: "begin marker only", identifiers: []string{"BEA01"}},
		{name: "no NSR descriptor", identifiers: []string{"BEA01", "TEA01"}},
		{name: "boot marker only", identifiers: []string{"BOOT2"}},
		{name: "NSR without begin marker", identifiers: []string{"NSR02"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := image(t, 1<<20, 0x8000, udfVolumeRecognitionSequence(tt.identifiers...))
			_, err := DetectFileSystem(path)
			if !errors.Is(err, ErrUnknownFilesystem) {
				t.Fatalf("DetectFileSystem() error = %v, want ErrUnknownFilesystem", err)
			}
		})
	}
}

func TestDeviceSize(t *testing.T) {
	const devSize = 64 << 20

	noIoctl := func() (int64, error) { return 0, errors.New("no BLKGETSIZE64 answer") }

	tests := []struct {
		name      string
		info      os.FileInfo
		blockSize func() (int64, error)
		want      int64
	}{
		{
			name:      "regular file reports its length",
			info:      fakeFileInfo{size: devSize},
			blockSize: noIoctl,
			want:      devSize,
		},
		{
			name:      "block device reports the ioctl size",
			info:      fakeFileInfo{mode: os.ModeDevice},
			blockSize: func() (int64, error) { return devSize, nil },
			want:      devSize,
		},
		{
			name:      "block device without an ioctl answer",
			info:      fakeFileInfo{mode: os.ModeDevice},
			blockSize: noIoctl,
			want:      0,
		},
		{
			name:      "character device never asks the ioctl",
			info:      fakeFileInfo{mode: os.ModeDevice | os.ModeCharDevice},
			blockSize: func() (int64, error) { return devSize, nil },
			want:      0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := deviceSize(tt.info, tt.blockSize); got != tt.want {
				t.Fatalf("deviceSize() = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestDetectZFSBlockDeviceSize covers the size a block device reports: stat
// leaves it at zero, so a detector that trusted stat never found a ZFS label.
func TestDetectZFSBlockDeviceSize(t *testing.T) {
	const devSize = 64 << 20

	file, err := os.Open(image(t, devSize, 16*1024, zfsVdevLabel))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	if got := detectZFSLabels(file, 0); got != "" {
		t.Fatalf("detectZFSLabels() with the size stat reports = %q, want empty", got)
	}

	size := deviceSize(fakeFileInfo{mode: os.ModeDevice}, func() (int64, error) { return devSize, nil })
	if size != devSize {
		t.Fatalf("deviceSize() = %d, want %d", size, devSize)
	}
	if got := detectZFSLabels(file, size); got != "zfs" {
		t.Fatalf("detectZFSLabels() = %q, want zfs", got)
	}
}

// TestBlockDeviceSizeRejectsRegularFile checks the ioctl is not trusted blindly:
// on a regular file it must fail instead of returning a size.
func TestBlockDeviceSizeRejectsRegularFile(t *testing.T) {
	file, err := os.Open(image(t, 1<<20, 0, nil))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	if size, err := blockDeviceSize(file); err == nil {
		t.Fatalf("blockDeviceSize() on a regular file = %d, want an error", size)
	}
}

func TestDetectISO9660DescriptorSequence(t *testing.T) {
	tests := []struct {
		name  string
		kinds []byte
		want  string
	}{
		{"primary first", []byte{1}, "iso9660"},
		{"boot record before primary", []byte{0, 1}, "iso9660"},
		{"boot record, primary and terminator", []byte{0, 1, 255}, "iso9660"},
		{"supplementary before primary", []byte{0, 2, 1}, "iso9660"},
		{"terminator before primary", []byte{0, 255}, ""},
		{"primary behind the scan limit", append(bytes.Repeat([]byte{0}, isoVolumeDescriptorsMax), 1), ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seq := descriptorSequence(tt.kinds...)
			file, err := os.Open(image(t, 0x8000+int64(len(seq)), 0x8000, seq))
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()

			if got := detectISO9660(file); got != tt.want {
				t.Fatalf("detectISO9660() = %q, want %q", got, tt.want)
			}
		})
	}
}
