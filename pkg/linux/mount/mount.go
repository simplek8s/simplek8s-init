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

// Package mount provides functions to mount and unmount filesystems.
package mount

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/simplek8s/simplek8s-init/pkg/linux/blkid"

	"golang.org/x/sys/unix"
)

// Wrappers that can be mocked in tests.
var (
	sysMount              = unix.Mount
	sysUnmount            = unix.Unmount
	blkidDetectFileSystem = blkid.DetectFileSystem
)

// Can be concat by using |.
//
//	flags := MountFlagReadOnly | MountFlagNoSUID
type MountFlag uintptr

const (
	MountFlagReadOnly    = unix.MS_RDONLY                   // Cannot write anything on that filesystem.
	MountFlagReadWrite   = 0                                // Read-write (default, no flag).
	MountFlagSUID        = 0                                // SUID enabled (default, no flag).
	MountFlagNoSUID      = unix.MS_NOSUID                   // Disables execution with the same permissions as the owner.
	MountFlagDev         = 0                                // Interpret device files (default, not flag).
	MountFlagNoDev       = unix.MS_NODEV                    // Device nodes on that filesystem won't work.
	MountFlagExec        = 0                                // Allow execution of binaries (default, no flag).
	MountFlagNoExec      = unix.MS_NOEXEC                   // Disallow execution.
	MountFlagSync        = unix.MS_SYNCHRONOUS              // Synchronous writes.
	MountFlagAsync       = 0                                // Asynchronous directory updates (default, no flag).
	MountFlagDirSync     = unix.MS_DIRSYNC                  // Synchronous directory updates.
	MountFlagRemount     = unix.MS_REMOUNT                  // Reconfigure flags for an already mounted mountpoint.
	MountFlagMandLock    = unix.MS_MANDLOCK                 // Allow mandatory locking.
	MountFlagNoMandLock  = 0                                // Disallow mandatory locking (default, no flag).
	MountFlagATime       = 0                                // Always updates access time (default, no flag).
	MountFlagNoATime     = unix.MS_NOATIME                  // Do not update access time.
	MountFlagRelATime    = unix.MS_RELATIME                 // Sometimes updates access time.
	MountFlagStrictATime = unix.MS_STRICTATIME              // Always updates access time.
	MountFlagDirATime    = 0                                // Update directory access time (default, no flag).
	MountFlagNoDirATime  = unix.MS_NODIRATIME               // Do not update directory access time.
	MountFlagBind        = unix.MS_BIND                     // Mount a folder somewhere else.
	MountFlagRBind       = unix.MS_BIND | unix.MS_REC       // Recursive mount a folder somewhere else.
	MountFlagRec         = unix.MS_REC                      // Recursive mount (used with bind).
	MountFlagPrivate     = unix.MS_PRIVATE                  // Mount propagation private.
	MountFlagRPrivate    = unix.MS_PRIVATE | unix.MS_REC    // Recursive mount propagation private.
	MountFlagShared      = unix.MS_SHARED                   // Mount propagation shared.
	MountFlagRShared     = unix.MS_SHARED | unix.MS_REC     // Recursive mount propagation shared.
	MountFlagSlave       = unix.MS_SLAVE                    // Mount propagation slave.
	MountFlagRSlave      = unix.MS_SLAVE | unix.MS_REC      // Recursive mount propagation slave.
	MountFlagUnbindable  = unix.MS_UNBINDABLE               // Mount propagation unbindable.
	MountFlagRUnbindable = unix.MS_UNBINDABLE | unix.MS_REC // Recursive mount propagation unbindable.
	MountFlagLazyTime    = unix.MS_LAZYTIME                 // Defer updates to atime, mtime, ctime.
	MountFlagNoLazyTime  = 0                                // Do not defer updates to atime, mtime, ctime (default, no flag).
	MountFlagMove        = unix.MS_MOVE                     // Move a subtree to some other place.
	MountFlagSubmount    = unix.MS_SUBMOUNT                 // Allow a mount to be moved.
	MountFlagPosixAcl    = unix.MS_POSIXACL                 // Enable POSIX Access Control Lists.
	MountFlagNoAcl       = 0                                // Disable POSIX Access Control Lists (default, no flag).
)

var MountFlags = map[string]MountFlag{
	"ro":           MountFlagReadOnly,
	"rw":           MountFlagReadWrite,
	"suid":         MountFlagSUID,
	"nosuid":       MountFlagNoSUID,
	"dev":          MountFlagDev,
	"nodev":        MountFlagNoDev,
	"exec":         MountFlagExec,
	"noexec":       MountFlagNoExec,
	"sync":         MountFlagSync,
	"async":        MountFlagAsync,
	"dirsync":      MountFlagDirSync,
	"remount":      MountFlagRemount,
	"mand":         MountFlagMandLock,
	"nomand":       MountFlagNoMandLock,
	"atime":        MountFlagATime,
	"noatime":      MountFlagNoATime,
	"relatime":     MountFlagRelATime,
	"strictatime":  MountFlagStrictATime,
	"diratime":     MountFlagDirATime,
	"nodiratime":   MountFlagNoDirATime,
	"bind":         MountFlagBind,
	"rbind":        MountFlagRBind,
	"rec":          MountFlagRec,
	"private":      MountFlagPrivate,
	"shared":       MountFlagShared,
	"rshared":      MountFlagRShared,
	"slave":        MountFlagSlave,
	"rslave":       MountFlagRSlave,
	"unbindable":   MountFlagUnbindable,
	"runbindable":  MountFlagRUnbindable,
	"r-unbindable": MountFlagRUnbindable,
	"lazytime":     MountFlagLazyTime,
	"nolazytime":   MountFlagNoLazyTime,
	"move":         MountFlagMove,
	"submount":     MountFlagSubmount,
	"posixacl":     MountFlagPosixAcl,
	"noacl":        MountFlagNoAcl,
}

// Can be concat by using |.
//
//	flags := UnmountFlagDetach | UnmountFlagForce
type UnmountFlag int

const (
	UnmountFlagDetach = unix.MNT_DETACH // Async detach.
	UnmountFlagExpire = unix.MNT_EXPIRE // Async expire.
	UnmountFlagForce  = unix.MNT_FORCE  // Force unmount even with files in use.
)

type MountPoint struct {
	Target string      // Target directory where to mount.
	Chmod  os.FileMode // When target directory doesnot exists, create it with this permissions.
	Source string      // Linux source directory, device or pseudo filesystem.
	Fstype string      // Empty for auto.
	Flags  MountFlag   // Can be concat by |.
	Data   string      // Normally empty string.
	// CreateSource creates the bind source when it does not exist. Only the
	// built-in defaults whose backing directory lives inside the new root (ex:
	// /var/home) set it: a source named by the user (ex: simplek8s.yaml) must
	// never be invented, because a typo would silently mount an empty
	// directory over a populated target and hide its content.
	CreateSource bool
}

// Mountpoints defines common linux mountpoints.
var Mountpoints = struct {
	Sysroot MountPoint
	Dev     MountPoint
	Sys     MountPoint
	Proc    MountPoint
	Run     MountPoint
	Usr     MountPoint
}{
	Sysroot: MountPoint{Target: "/", Chmod: 0o755, Source: "tmpfs", Fstype: "tmpfs", Flags: MountFlagNoSUID | MountFlagNoDev},
	Dev:     MountPoint{Target: "/dev", Chmod: 0o755, Source: "devtmpfs", Fstype: "devtmpfs", Flags: MountFlagNoSUID | MountFlagStrictATime},
	Sys:     MountPoint{Target: "/sys", Chmod: 0o555, Source: "sysfs", Fstype: "sysfs"},
	Proc:    MountPoint{Target: "/proc", Chmod: 0o555, Source: "proc", Fstype: "proc"},
	Run:     MountPoint{Target: "/run", Chmod: 0o755, Source: "tmpfs", Fstype: "tmpfs", Flags: MountFlagNoSUID | MountFlagNoDev},
	Usr:     MountPoint{Target: "/usr", Chmod: 0o755, Source: "tmpfs", Fstype: "tmpfs", Flags: MountFlagNoSUID | MountFlagNoDev},
}

// Mount creates the destination target and mounts the mountpoint there.
func Mount(mount MountPoint) error {
	// Ensure that destination exists, with the kind the source requires.
	if err := prepareTarget(mount); err != nil {
		return err
	}

	// unix.Mount requires FSType, it can not be empty or auto.
	// Bind, move and remount operations do not refer to a filesystem on a
	// block device: trying to autodetect one (ex: a directory bind source)
	// fails before reaching mount(2).
	if mount.Flags&(MountFlagBind|MountFlagMove|MountFlagRemount) == 0 &&
		mount.Source != "" && mount.Source != "none" &&
		(mount.Fstype == "" || mount.Fstype == "auto") {
		fstype, err := blkidDetectFileSystem(mount.Source)
		if err != nil {
			return fmt.Errorf("cannot fetch filesystem type from %s: %w", mount.Source, err)
		}
		mount.Fstype = fstype
	}

	// Mount on destination.
	if err := sysMount(mount.Source, mount.Target, mount.Fstype, uintptr(mount.Flags), mount.Data); err != nil {
		return fmt.Errorf("mount %s at %s failed: %w", mount.Source, mount.Target, err)
	}

	return nil
}

// bindSourceKind classifies the source of a bind, move or remount operation.
// known is false for pseudo filesystems ("tmpfs", "proc", ...), for a source
// that does not exist yet (see MountPoint.CreateSource) and for a device that
// is not plugged in: the target is then created as a directory, as usual.
func bindSourceKind(mount MountPoint) (isFile bool, known bool) {
	if mount.Flags&(MountFlagBind|MountFlagMove|MountFlagRemount) == 0 ||
		mount.Source == "" || mount.Source == "none" {
		return false, false
	}

	info, err := os.Stat(mount.Source)
	if err != nil {
		return false, false
	}

	return !info.IsDir(), true
}

// mkdirAllWithMode creates missing ancestors and enforces the requested mode on
// each one. The temporary owner permissions allow creation under restrictive
// umasks; chmod runs from leaf to root after the full path exists.
func mkdirAllWithMode(path string, mode os.FileMode) error {
	path = filepath.Clean(path)
	var missing []string
	for current := path; ; current = filepath.Dir(current) {
		info, err := os.Stat(current)
		if err == nil {
			if !info.IsDir() {
				return fmt.Errorf("%s is not a directory", current)
			}
			break
		}
		if !os.IsNotExist(err) {
			return err
		}
		missing = append(missing, current)
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
	}

	created := make([]string, 0, len(missing))
	for i := len(missing) - 1; i >= 0; i-- {
		dir := missing[i]
		if err := os.Mkdir(dir, mode|0o700); err != nil {
			if !os.IsExist(err) {
				return err
			}
			info, statErr := os.Stat(dir)
			if statErr != nil {
				return statErr
			}
			if !info.IsDir() {
				return fmt.Errorf("%s is not a directory", dir)
			}
			continue
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return err
		}
		created = append(created, dir)
	}
	for i := len(created) - 1; i >= 0; i-- {
		dir := created[i]
		if err := os.Chmod(dir, mode); err != nil {
			return err
		}
	}
	return nil
}

// prepareTarget creates the mount target with the kind required by its source.
// A bind of a regular file (ex: /etc/resolv.conf) needs a file: creating a
// directory there makes mount(2) fail with ENOTDIR, which says nothing about
// the offending configuration. The reverse mismatch is reported as well.
func prepareTarget(mount MountPoint) error {
	isFile, known := bindSourceKind(mount)
	if known {
		if err := validateBindTarget(mount, isFile); err != nil {
			return err
		}
	}

	if !isFile {
		if err := mkdirAllWithMode(mount.Target, mount.Chmod); err != nil {
			return fmt.Errorf("mkdir %s failed: %w", mount.Target, err)
		}
		return nil
	}

	return prepareFileTarget(mount)
}

func validateBindTarget(mount MountPoint, isFile bool) error {
	info, err := os.Stat(mount.Target)
	switch {
	case err == nil && isFile && info.IsDir():
		return fmt.Errorf("cannot mount file %s at %s: the target is a directory", mount.Source, mount.Target)
	case err == nil && !isFile && !info.IsDir():
		return fmt.Errorf("cannot mount directory %s at %s: the target is a file", mount.Source, mount.Target)
	}
	return nil
}

func prepareFileTarget(mount MountPoint) error {
	// A file target: the parent must exist, the file itself may not.
	parent := filepath.Dir(mount.Target)
	if err := mkdirAllWithMode(parent, mount.Chmod); err != nil {
		return fmt.Errorf("mkdir %s failed: %w", parent, err)
	}
	// Lstat: a dangling symlink is already a valid file bind target.
	if _, err := os.Lstat(mount.Target); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("cannot stat %s: %w", mount.Target, err)
	}
	file, err := os.OpenFile(mount.Target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("cannot create file %s: %w", mount.Target, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("cannot close mount target %s: %w", mount.Target, err)
	}
	if err := os.Chmod(mount.Target, 0o644); err != nil {
		return fmt.Errorf("cannot chmod mount target %s: %w", mount.Target, err)
	}
	return nil
}

// Unmount unmounts target. The mountpoint directory is kept: removing it
// can break later steps (ex: /dev, /proc and /sys are moved into the new
// root) and the directory may be a well-known path owned by the initramfs.
func Unmount(target string, flags UnmountFlag) error {
	if err := sysUnmount(target, int(flags)); err != nil {
		return fmt.Errorf("cannot unmount %s: %w", target, err)
	}
	return nil
}
