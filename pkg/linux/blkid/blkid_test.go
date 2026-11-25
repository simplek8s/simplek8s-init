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

package blkid_test

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/simplek8s/simplek8s-init/pkg/linux/blkid"
)

func image(t *testing.T, size int64, offset int64, data []byte) string {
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

func TestDetectFileSystem(t *testing.T) {
	const size = 128 * 1024

	le16 := func(v uint16) []byte {
		b := make([]byte, 2)
		binary.LittleEndian.PutUint16(b, v)
		return b
	}
	le32 := func(v uint32) []byte {
		b := make([]byte, 4)
		binary.LittleEndian.PutUint32(b, v)
		return b
	}

	tests := []struct {
		name string
		path string
		want string
	}{
		{
			name: "exfat",
			path: image(t, size, 3, []byte("EXFAT   ")),
			want: "exfat",
		},
		{
			name: "iso9660",
			path: image(t, size, 0x8000, []byte("\x01CD001")),
			want: "iso9660",
		},
		{
			name: "udf",
			path: image(t, size, 0x8000, []byte("\x00BEA01")),
			want: "udf",
		},
		{
			name: "hfsplus",
			path: image(t, size, 1024, []byte("H+")),
			want: "hfsplus",
		},
		{
			name: "hfs",
			path: image(t, size, 1024, []byte("BD")),
			want: "hfs",
		},
		{
			name: "nilfs2",
			path: image(t, size, 0x400+6, le16(0x3434)),
			want: "nilfs2",
		},
		{
			name: "ubifs",
			path: image(t, size, 0, le32(0x06101831)),
			want: "ubifs",
		},
		{
			name: "jffs2",
			path: image(t, size, 0, []byte{0x19, 0x85}),
			want: "jffs2",
		},
		{
			name: "zfs",
			path: image(t, 64<<20, 16*1024, []byte{0x1, 0x1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}),
			want: "zfs",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := blkid.DetectFileSystem(tt.path)
			if err != nil {
				t.Fatalf("DetectFileSystem() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("DetectFileSystem() = %q, want %q", got, tt.want)
			}
		})
	}
}
