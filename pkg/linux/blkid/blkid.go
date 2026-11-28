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

// Package blkid fetch device attributes.
package blkid

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

var ErrUnknownFilesystem = errors.New("unknown filesystem type")

// DetectFileSystem detects the file system type of a given device.
//
// Currently, the next filesystems are supported:
//   - APFS
//   - Bcache
//   - BcacheFS
//   - BEFS
//   - BFS
//   - Btrfs
//   - CRAMFS
//   - EROFS
//   - ExFAT
//   - EXFS
//   - ext2/ext3/ext4
//   - F2FS
//   - FAT32
//   - GFS
//   - HFS
//   - HFS +Journal
//   - HPFS
//   - ISO9660
//   - JFFS2
//   - JFS
//   - Minix
//   - NILFS
//   - NTFS
//   - OCFS
//   - QNX6
//   - Reiser4
//   - ReiserFS
//   - ROMFS
//   - SquashFS
//   - SquashFS3
//   - SWAP
//   - UBIFS
//   - UDF
//   - UFS
//   - UFS2
//   - XFS
//   - XIAFS
//   - ZFS
func DetectFileSystem(device string) (string, error) {
	file, err := os.Open(device)
	if err != nil {
		return "", fmt.Errorf("cannot open device %s: %w", device, err)
	}
	defer file.Close()

	for _, detect := range []func(*os.File) string{
		detectAPFS,
		detectBcache,
		detectBcacheFS,
		detectBEFS,
		detectBFS,
		detectBtrfs,
		detectCramFS,
		detectEROFS,
		detectExFAT,
		detectEXFS,
		detectExt,
		detectF2FS,
		detectFAT,
		detectGFS,
		detectHFSPlus, // Must be before HFS.
		detectHFS,
		detectHPFS,
		detectUDF, // Must be before ISO9660.
		detectISO9660,
		detectJFFS2,
		detectJFS,
		detectMinix,
		detectNILFS,
		detectNTFS,
		detectOCFS,
		detectQNX6,
		detectReiser,
		detectReiser4,
		detectROMFS,
		detectSquashFS,
		detectSquashFS3,
		detectSwap,
		detectUBIFS,
		detectUFS,
		detectUFS2,
		detectXFS,
		detectXIAFS,
		detectZFS,
	} {
		if fsType := detect(file); fsType != "" {
			return fsType, nil
		}
	}

	return "", ErrUnknownFilesystem
}

// readAt returns n bytes read at offset, or nil when the read fails (short
// image, I/O error). Probes share it so a truncated device is never seen as
// a partially filled buffer.
func readAt(file *os.File, offset int64, n int) []byte {
	buf := make([]byte, n)
	if _, err := file.ReadAt(buf, offset); err != nil {
		return nil
	}
	return buf
}

// detectExt detects ext2/ext3/ext4.
func detectExt(file *os.File) string {
	buf := make([]byte, 4096)

	// Read superblock ext at offset 1024.
	file.Seek(1024, 0)
	file.Read(buf)

	// ext magic number is 0xEF53 at offset 56.
	if len(buf) > 57 && binary.LittleEndian.Uint16(buf[56:58]) == 0xEF53 {
		// Read feature flags for versions.
		if len(buf) > 96 {
			features := binary.LittleEndian.Uint32(buf[92:96])
			// If journal (0x0004), must be ext3 o greater.
			if features&0x0004 != 0 {
				// Check for ext4 features.
				if len(buf) > 100 {
					incompat := binary.LittleEndian.Uint32(buf[96:100])
					if incompat&0x0040 != 0 || incompat&0x0080 != 0 {
						return "ext4"
					}
				}
				return "ext3"
			}
		}
		return "ext2"
	}
	return ""
}

// detectXFS detects XFS.
func detectXFS(file *os.File) string {
	buf := make([]byte, 4096)
	file.Seek(0, 0)
	file.Read(buf)

	// XFS magic number is "XFSB" at offset 0.
	if len(buf) > 4 && string(buf[0:4]) == "XFSB" {
		return "xfs"
	}
	return ""
}

// detectBtrfs detects Btrfs.
func detectBtrfs(file *os.File) string {
	buf := make([]byte, 4096)

	// Btrfs superblock at offset 65536 (64KB).
	file.Seek(65536, 0)
	file.Read(buf)

	// Btrfs magic number is "_BHRfS_M" at offset 64.
	if len(buf) > 72 && string(buf[64:72]) == "_BHRfS_M" {
		return "btrfs"
	}
	return ""
}

// detectNTFS detects NTFS.
func detectNTFS(file *os.File) string {
	buf := make([]byte, 4096)
	file.Seek(0, 0)
	file.Read(buf)

	// NTFS magic number is "NTFS    " at offset 3.
	if len(buf) > 11 && string(buf[3:11]) == "NTFS    " {
		return "ntfs"
	}
	return ""
}

// detectFAT detects FAT12/FAT16/FAT32.
func detectFAT(file *os.File) string {
	buf := make([]byte, 4096)
	file.Seek(0, 0)
	file.Read(buf)

	// Verify boot signature 0x55AA at offset 510-511.
	if len(buf) > 511 && buf[510] == 0x55 && buf[511] == 0xAA {
		// FAT32 magic number is "FAT32   " at offset 82.
		if len(buf) > 90 && string(buf[82:90]) == "FAT32   " {
			return "vfat"
		}
		// FAT16/FAT12 magic number is "FAT" at offset 54, or "FAT16" at offset 54.
		if len(buf) > 62 {
			sig := string(buf[54:59])
			if sig[:3] == "FAT" {
				return "vfat"
			}
		}
	}
	return ""
}

// detectSwap detects swap.
func detectSwap(file *os.File) string {
	// The signature sits one marker before the end of the first page, so it
	// moves with the page size the image was formatted with.
	for _, offset := range []int64{0xff6, 0x1ff6, 0x3ff6, 0x7ff6, 0xfff6} {
		b := readAt(file, offset, 10)
		if b == nil {
			continue
		}
		if sig := string(b); sig == "SWAPSPACE2" || sig == "SWAP-SPACE" {
			return "swap"
		}
	}
	return ""
}

// detectJFS detects JFS.
func detectJFS(file *os.File) string {
	// JFS superblock at 32 KiB; "JFS1" is its first field.
	if b := readAt(file, 32*1024, 4); b != nil && string(b) == "JFS1" {
		return "jfs"
	}
	return ""
}

// detectReiser detects ReiserFS.
func detectReiser(file *os.File) string {
	// The superblock lives at 8 KiB (old layout) or 64 KiB (3.6+), and the
	// label string starts at 0x34 inside it.
	for _, base := range []int64{8 * 1024, 64 * 1024} {
		b := readAt(file, base+0x34, 8)
		if b == nil {
			continue
		}
		switch string(b) {
		case "ReIsErFs", "ReIsEr2F", "ReIsEr3F":
			return "reiserfs"
		}
	}
	return ""
}

// detectReiser4 detects Reiser4.
func detectReiser4(file *os.File) string {
	// Reiser4 superblock at 64 KiB; "ReIsEr4" is its magic.
	if b := readAt(file, 64*1024, 7); b != nil && string(b) == "ReIsEr4" {
		return "reiser4"
	}
	return ""
}

// detectF2FS detects F2FS.
func detectF2FS(file *os.File) string {
	// F2FS superblock #1 at 1024; its magic is the first field.
	b := readAt(file, 1024, 4)
	if b == nil {
		return ""
	}
	if binary.LittleEndian.Uint32(b) == 0xF2F52010 {
		return "f2fs"
	}
	return ""
}

// detectNILFS detects NILFS2.
func detectNILFS(file *os.File) string {
	buf := make([]byte, 2)

	// Superblock at 0x400; s_magic follows s_rev_level and
	// s_minor_rev_level (4+2 bytes).
	if _, err := file.ReadAt(buf, 0x400+6); err != nil {
		return ""
	}
	if binary.LittleEndian.Uint16(buf) == 0x3434 {
		return "nilfs2"
	}
	return ""
}

// detectHFSPlus detects HFS+ (journaled or not). The volume
// header starts at offset 1024 and the signature is its first field.
func detectHFSPlus(file *os.File) string {
	buf := make([]byte, 2)
	if _, err := file.ReadAt(buf, 1024); err != nil {
		return ""
	}
	if sig := string(buf); sig == "H+" || sig == "HX" {
		return "hfsplus"
	}
	return ""
}

// detectHFS detects the old HFS filesystem.
func detectHFS(file *os.File) string {
	// "BD" is the MDB signature. An HFS+ volume can be wrapped in an HFS
	// MDB for Mac OS 9 compatibility: the wrapper repeats the embedded
	// volume's signature at 0x7C. Only the hfsplus driver knows how to
	// skip the wrapper, so report the volume that is really there.
	b := readAt(file, 1024, 2)
	if b == nil || string(b) != "BD" {
		return ""
	}
	if e := readAt(file, 1024+0x7c, 2); e != nil {
		if sig := string(e); sig == "H+" || sig == "HX" {
			return "hfsplus"
		}
	}
	return "hfs"
}

// detectExFAT detects exFAT.
func detectExFAT(file *os.File) string {
	buf := make([]byte, 512)
	if _, err := file.ReadAt(buf, 0); err != nil {
		return ""
	}
	// exFAT signature at offset 3.
	if string(buf[3:11]) == "EXFAT   " {
		return "exfat"
	}
	return ""
}

// blockDeviceSize returns the size in bytes of an open block device. stat
// leaves st_size at zero for block devices, so the kernel is asked with the
// BLKGETSIZE64 ioctl instead.
func blockDeviceSize(file *os.File) (int64, error) {
	var size uint64
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, file.Fd(), unix.BLKGETSIZE64, uintptr(unsafe.Pointer(&size))); errno != 0 {
		return 0, errno
	}
	return int64(size), nil
}

// deviceSize returns the size in bytes of an open disk image or device.
// Regular files carry their length in stat, but a block device always reports
// st_size == 0 there: only blockSize knows how large it really is.
func deviceSize(st os.FileInfo, blockSize func() (int64, error)) int64 {
	if st.Mode()&os.ModeDevice != 0 && st.Mode()&os.ModeCharDevice == 0 {
		if size, err := blockSize(); err == nil && size > 0 {
			return size
		}
	}
	return st.Size()
}

// detectZFS detects ZFS member devices by inspecting the nvlist headers
// of the four vdev labels.
func detectZFS(file *os.File) string {
	st, err := file.Stat()
	if err != nil {
		return ""
	}
	return detectZFSLabels(file, deviceSize(st, func() (int64, error) { return blockDeviceSize(file) }))
}

// detectZFSLabels scans the four vdev labels of a device of the given size.
func detectZFSLabels(file *os.File, size int64) string {
	const (
		vdevLabelSize   = 256 * 1024
		vdevLabels      = 4
		vdevLabelNvpair = 16 * 1024
		zfsMinDevSize   = 64 << 20
	)
	if size < zfsMinDevSize {
		return ""
	}
	blkAlign := size % vdevLabelSize

	for l := 0; l < vdevLabels; l++ {
		offset := int64(l) * vdevLabelSize
		if l >= vdevLabels/2 {
			offset += size - vdevLabels*vdevLabelSize - blkAlign
		}
		offset += vdevLabelNvpair

		buf := make([]byte, 16)
		if _, err := file.ReadAt(buf, offset); err != nil {
			continue
		}
		// XDR encoding, valid endianness, non-zero first nvpair size.
		if buf[0] != 0x1 || buf[1] > 0x1 || binary.BigEndian.Uint32(buf[12:16]) == 0 {
			continue
		}
		return "zfs"
	}
	return ""
}

// isoVolumeDescriptorsMax bounds the volume descriptor scan: ECMA-119 ends the
// sequence with a terminator (type 255), but a truncated or malformed image may
// never provide one.
const isoVolumeDescriptorsMax = 32

// detectISO9660 detects ISO9660 (CD/DVD). The volume descriptor sequence
// starts at sector 16 and runs until a terminator (type 255) or the scan limit;
// an El Torito Boot Record (type 0) normally precedes the Primary Volume
// Descriptor.
func detectISO9660(file *os.File) string {
	const (
		volumeDescriptorSize = 2048
		volumeDescriptorBase = 16 * volumeDescriptorSize
	)

	for i := 0; i < isoVolumeDescriptorsMax; i++ {
		b := readAt(file, volumeDescriptorBase+int64(i)*volumeDescriptorSize, 7)
		if b == nil || string(b[1:6]) != "CD001" {
			return ""
		}
		switch b[0] {
		case 1: // Primary Volume Descriptor.
			return "iso9660"
		case 0, 2, 3: // Boot Record, Supplementary or Volume Partition Descriptor.
			continue
		default: // Terminator (255) or an unknown descriptor type.
			return ""
		}
	}
	return ""
}

// detectUDF detects UDF (Universal Disk Format, DVDs/optical media).
// detectUDF detects UDF by finding an NSR descriptor in a Volume Recognition
// Sequence that begins with BEA01. A lone recognition marker does not identify
// UDF: other ECMA-167 media may use the same sequence markers.
func detectUDF(file *os.File) string {
	const (
		volumeDescriptorSize = 2048
		volumeDescriptorBase = 16 * volumeDescriptorSize
		volumeDescriptorsMax = 32
	)

	seenBEA := false
	for i := 0; i < volumeDescriptorsMax; i++ {
		b := readAt(file, volumeDescriptorBase+int64(i)*volumeDescriptorSize, 6)
		if b == nil {
			return ""
		}

		switch string(b[1:6]) {
		case "BEA01":
			seenBEA = true
		case "NSR02", "NSR03":
			if seenBEA {
				return "udf"
			}
			return ""
		case "TEA01":
			return ""
		}
	}
	return ""
}

// detectSquashFS detects SquashFS (v4.x).
func detectSquashFS(file *os.File) string {
	buf := make([]byte, 4)
	file.Seek(0, 0)
	file.Read(buf)

	// SquashFS magic 0x73717368 ('sqsh') reversed.
	if len(buf) == 4 && string(buf[0:4]) == "hsqs" {
		return "squashfs"
	}
	return ""
}

// detectSquashFS3 detects SquashFS v3.x.
func detectSquashFS3(file *os.File) string {
	buf := make([]byte, 4)
	file.Seek(0, 0)
	file.Read(buf)

	// SquashFS v3 magic 0x73717368.
	if len(buf) == 4 && string(buf[0:4]) == "sqsh" {
		return "squashfs3"
	}
	return ""
}

// Superblock magics of bcache and bcachefs (bcache-tools / bcachefs
// on-disk format; libblkid publishes the same bytes in bcache.c).
const (
	bcacheMagic   = "\xc6\x85\x73\xf6\x4e\x1a\x45\xca\x82\x65\xf5\x7f\x48\xba\x6d\x81"
	bcachefsMagic = "\xc6\x85\x73\xf6\x66\xce\x90\xa9\xd9\x6a\x60\xcf\x80\x3d\xf7\xef"
)

// detectBcache detects bcache devices.
func detectBcache(file *os.File) string {
	// bcache superblock at 4 KiB; its 16-byte magic follows the checksum and
	// offset/version fields (24 bytes).
	if b := readAt(file, 0x1000+24, 16); b != nil && string(b) == bcacheMagic {
		return "bcache"
	}
	return ""
}

// detectBcacheFS detects bcachefs.
func detectBcacheFS(file *os.File) string {
	// Same layout as bcache: 4 KiB superblock, magic at offset 24.
	if b := readAt(file, 0x1000+24, 16); b != nil && string(b) == bcachefsMagic {
		return "bcachefs"
	}
	return ""
}

// detectAPFS detects Apple APFS.
func detectAPFS(file *os.File) string {
	// The container superblock starts with an object header (checksum, oid,
	// xid, type, subtype) of 32 bytes; "NXSB" follows it.
	if b := readAt(file, 32, 4); b != nil && string(b) == "NXSB" {
		return "apfs"
	}
	return ""
}

// detectEROFS detects EROFS.
func detectEROFS(file *os.File) string {
	// EROFS superblock at 1024, magic 0xE0F5E1E2 little-endian.
	b := readAt(file, 1024, 4)
	if b == nil {
		return ""
	}
	if binary.LittleEndian.Uint32(b) == 0xE0F5E1E2 {
		return "erofs"
	}
	return ""
}

// detectCramFS detects CramFS.
func detectCramFS(file *os.File) string {
	buf := make([]byte, 4)
	file.Seek(0, 0)
	file.Read(buf)

	// CramFS magic: 0x28cd3d45 (little-endian)
	if len(buf) == 4 && binary.LittleEndian.Uint32(buf) == 0x28cd3d45 {
		return "cramfs"
	}
	return ""
}

// detectBEFS detects BEFS (BeOS filesystem).
func detectBEFS(file *os.File) string {
	// The superblock starts with the OS name field; "BFS1" ("1SFB" when the
	// image was written on a big-endian machine) follows at offset 0x20. A
	// copy of the superblock lives at 0x200.
	for _, off := range []int64{0x20, 0x200 + 0x20} {
		b := readAt(file, off, 4)
		if b == nil {
			continue
		}
		if sig := string(b); sig == "BFS1" || sig == "1SFB" {
			return "befs"
		}
	}
	return ""
}

// detectBFS detects BFS (Boot File System, similar a BeFS).
func detectBFS(file *os.File) string {
	// SCO BFS magic 0x1BADFACE, little-endian. (BeOS BFS is "BFS1", see
	// detectBEFS.)
	b := readAt(file, 0, 4)
	if b == nil {
		return ""
	}
	if binary.LittleEndian.Uint32(b) == 0x1BADFACE {
		return "bfs"
	}
	return ""
}

// detectEXFS detects EXFS (experimental / minimal filesystem).
func detectEXFS(file *os.File) string {
	buf := make([]byte, 4)
	file.Seek(0, 0)
	file.Read(buf)

	// EXFS magic: "EXFS" at offset 0
	if len(buf) >= 4 && string(buf[0:4]) == "EXFS" {
		return "exfs"
	}
	return ""
}

// detectGFS detects GFS (Global File System).
func detectGFS(file *os.File) string {
	// GFS and GFS2 share the superblock at 64 KiB and its 32-bit magic.
	b := readAt(file, 64*1024, 4)
	if b == nil {
		return ""
	}
	if binary.BigEndian.Uint32(b) == 0x01161970 {
		return "gfs"
	}
	return ""
}

// detectHPFS detects HPFS (High Performance File System).
func detectHPFS(file *os.File) string {
	// HPFS superblock at 8 KiB; its magic is the first field.
	if b := readAt(file, 0x2000, 4); b != nil && string(b) == "\x49\xe8\x95\xf9" {
		return "hpfs"
	}
	return ""
}

// detectMinix detects Minix filesystem.
func detectMinix(file *os.File) string {
	// The superblock sits at 1024: v1 and v2 carry a 16-bit magic at 0x10,
	// v3 at 0x18. Both byte orders exist; the big-endian values are the
	// byte-swapped twins listed here.
	if b := readAt(file, 1024+0x10, 2); b != nil {
		switch binary.LittleEndian.Uint16(b) {
		case 0x137F, 0x138F, // v1, little-endian
			0x7F13, 0x8F13, // v1, big-endian
			0x2468, 0x2478, // v2, little-endian
			0x6824, 0x7824: // v2, big-endian
			return "minix"
		}
	}
	if b := readAt(file, 1024+0x18, 2); b != nil {
		if v := binary.LittleEndian.Uint16(b); v == 0x4D5A || v == 0x5A4D { // v3
			return "minix"
		}
	}
	return ""
}

// detectOCFS detects OCFS (Oracle Clustered FS).
func detectOCFS(file *os.File) string {
	// ocfs2 writes "OCFSV2" at the start of any of the first four 1 KiB
	// blocks; ocfs (v1) writes "OracleCFS" at 8 KiB.
	for _, off := range []int64{1024, 2048, 4096, 8192} {
		if b := readAt(file, off, 6); b != nil && string(b) == "OCFSV2" {
			return "ocfs2"
		}
	}
	if b := readAt(file, 8*1024, 9); b != nil && string(b) == "OracleCFS" {
		return "ocfs"
	}
	return ""
}

// detectROMFS detects ROMFS (Read-Only Memory FS).
func detectROMFS(file *os.File) string {
	// ROMFS magic at offset 0. The previous probe read four bytes and then
	// compared seven, so it could never match.
	if b := readAt(file, 0, 8); b != nil && string(b) == "-rom1fs-" {
		return "romfs"
	}
	return ""
}

// detectUBIFS detects UBIFS (Unsorted Block Image FS) on flash devices.
func detectUBIFS(file *os.File) string {
	buf := make([]byte, 4)
	if _, err := file.ReadAt(buf, 0); err != nil {
		return ""
	}
	if binary.LittleEndian.Uint32(buf) == 0x06101831 {
		return "ubifs"
	}
	return ""
}

// detectJFFS2 detects JFFS2 (Journaling Flash FS).
func detectJFFS2(file *os.File) string {
	buf := make([]byte, 2)
	if _, err := file.ReadAt(buf, 0); err != nil {
		return ""
	}
	// JFFS2 stores 0x1985 big-endian; the swapped value means a
	// wrong-endian image but is still JFFS2.
	if binary.BigEndian.Uint16(buf) == 0x1985 || binary.LittleEndian.Uint16(buf) == 0x1985 {
		return "jffs2"
	}
	return ""
}

// A UFS superblock has been seen at 0, 8, 64 and 256 KiB depending on the
// platform, and fs_magic sits at 0x55C inside it.
var ufsSuperblockOffsets = []int64{0, 8 * 1024, 64 * 1024, 256 * 1024}

// ufs1Magics are the UFS1 superblock magic variants.
var ufs1Magics = []uint32{0x00011954, 0x00195612, 0x00095014, 0x00612195, 0x05231994}

// detectUFS detects UFS (Unix File System / FFS).
func detectUFS(file *os.File) string {
	for _, base := range ufsSuperblockOffsets {
		b := readAt(file, base+0x55c, 4)
		if b == nil {
			continue
		}
		le, be := binary.LittleEndian.Uint32(b), binary.BigEndian.Uint32(b)
		for _, magic := range ufs1Magics {
			if le == magic || be == magic {
				return "ufs"
			}
		}
	}
	return ""
}

// detectUFS2 detects UFS2 (modern version of UFS).
func detectUFS2(file *os.File) string {
	const ufs2Magic = 0x19540119

	for _, base := range ufsSuperblockOffsets {
		b := readAt(file, base+0x55c, 4)
		if b == nil {
			continue
		}
		if binary.LittleEndian.Uint32(b) == ufs2Magic || binary.BigEndian.Uint32(b) == ufs2Magic {
			return "ufs2"
		}
	}
	return ""
}

// detectXIAFS detects the old Linux XiaFS filesystem.
func detectXIAFS(file *os.File) string {
	// XiaFS reads its superblock from block 0, and s_magic comes after the
	// 512-byte boot segment plus fifteen 32-bit fields: offset 0x23C.
	b := readAt(file, 0x23c, 4)
	if b == nil {
		return ""
	}
	if binary.LittleEndian.Uint32(b) == 0x012FD16D {
		return "xiafs"
	}
	return ""
}

// detectQNX6 detects QNX6 filesystem.
func detectQNX6(file *os.File) string {
	// QNX6 images may have a boot block before the superblock; offset zero is
	// retained as a fallback for images without that boot block.
	const (
		magic            = 0x68191122
		superblockOffset = 0x2000
	)

	for _, offset := range []int64{superblockOffset, 0} {
		b := readAt(file, offset, 4)
		if b != nil && (binary.BigEndian.Uint32(b) == magic || binary.LittleEndian.Uint32(b) == magic) {
			return "qnx6"
		}
	}
	return ""
}
