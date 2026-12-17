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

// Package systemd populates a new root that will boot systemd.
package systemd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/simplek8s/simplek8s-init/pkg/common"
	"github.com/simplek8s/simplek8s-init/pkg/linux/mount"
	"github.com/simplek8s/simplek8s-init/pkg/linux/passwd"
	"github.com/simplek8s/simplek8s-init/pkg/linux/procfs"
	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/generateshadow"
	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/sysroot"
	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/udev"

	log "github.com/sirupsen/logrus"
)

// Wrappers that can be mocked in tests: checking the mounts of a new root must
// not need a privileged mount(2).
var (
	osChown     = os.Chown
	sysMount    = mount.Mount
	populateDev = udev.PopulateDev
)

// Creates any necessary parent directories if they do not exist.
// Set the correct permission and ownership for the filename.
func ensureWriteFile(filename string, content []byte, mode fs.FileMode, uid int, gid int) error {
	log.WithFields(log.Fields{
		"filename":     filename,
		"contentBytes": len(content),
		"mode":         mode,
		"uid":          uid,
		"gid":          gid,
	}).Trace("start")
	defer log.Trace("end")

	path := filepath.Dir(filename)
	if err := os.MkdirAll(path, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filename, content, mode); err != nil {
		return err
	}
	// chown before chmod: changing owner clears setuid/setgid.
	if err := osChown(filename, uid, gid); err != nil {
		return err
	}
	// os.WriteFile applies umask, so enforce the exact mode.
	if err := os.Chmod(filename, mode); err != nil {
		return err
	}
	return nil
}

// safeJoin confines an absolute config path to the new root and rejects paths
// that traverse symlinks before the initramfs switches roots.
func safeJoin(where, cfgPath string) (string, error) {
	if !filepath.IsAbs(cfgPath) {
		return "", fmt.Errorf("path %q is not absolute", cfgPath)
	}
	root, err := filepath.Abs(where)
	if err != nil {
		return "", fmt.Errorf("cannot resolve new root %q: %w", where, err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("cannot resolve new root %q: %w", where, err)
	}
	dst := filepath.Join(root, cfgPath)
	rel, err := filepath.Rel(root, dst)
	if err != nil {
		return "", err
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path %q escapes the new root", cfgPath)
	}
	if err := rejectSymlinkComponents(root, rel); err != nil {
		return "", fmt.Errorf("unsafe path %q: %w", cfgPath, err)
	}
	return dst, nil
}

// rejectSymlinkComponents refuses paths that would traverse a symlink below
// the new root. Mounts are applied before configured files, so an absolute
// symlink from a mounted filesystem would otherwise resolve against the
// initramfs root before switchroot.
func rejectSymlinkComponents(root, rel string) error {
	current := root
	for _, component := range strings.Split(rel, string(os.PathSeparator)) {
		if component == "" || component == "." {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("cannot inspect %q: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("path traverses symlink %q", current)
		}
	}
	return nil
}

// ensureBindSource creates the source of a built-in bind mount (see
// MountPoint.CreateSource) when it does not exist. When the target already
// exists as a regular file, create a file: creating a directory there would
// make the bind fail. Otherwise keep creating a directory: the built-in
// backing directories (/var/etc, /var/home, ...) are all directories.
func ensureBindSource(source, target string, mode os.FileMode) error {
	if _, err := os.Lstat(source); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}

	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		return os.MkdirAll(source, mode)
	}

	if err := os.MkdirAll(filepath.Dir(source), mode); err != nil {
		return err
	}
	f, err := os.OpenFile(source, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	return f.Close()
}

// isCriticalMount reports whether a mount failure must abort the boot.
// Only /var and /etc are critical: every default bind (home, root, opt,
// kubernetes, local) hangs off /var, and systemd needs /etc before exec.
func isCriticalMount(target string) bool {
	clean := filepath.Clean("/" + strings.TrimPrefix(filepath.Clean(target), "/"))
	return clean == "/var" || clean == "/etc"
}

// fsModuleHint explains a mount that failed with ENODEV: the initramfs
// filesystem drivers are loadable modules, and loading them requires
// /lib/modules to provide the exact running kernel version. Without this
// hint the console only shows the bare "no such device", which is
// indistinguishable from other failures.
func fsModuleHint(err error) string {
	if !errors.Is(err, syscall.ENODEV) {
		return ""
	}
	release := "unknown"
	if b, rerr := os.ReadFile("/proc/sys/kernel/osrelease"); rerr == nil {
		release = strings.TrimSpace(string(b))
	}
	var sets []string
	if entries, rerr := os.ReadDir("/lib/modules"); rerr == nil {
		for _, e := range entries {
			if e.IsDir() {
				sets = append(sets, e.Name())
			}
		}
	}
	if len(sets) == 0 {
		return fmt.Sprintf(" (kernel %s: no /lib/modules in initramfs, filesystem driver unavailable)", release)
	}
	return fmt.Sprintf(" (kernel %s; /lib/modules only provides: %s)", release, strings.Join(sets, ", "))
}

// rootCause returns the innermost error, so a skipped mount reports the kernel
// reason ("invalid argument") instead of the wrapped path pair it repeats in
// the bullet.
func rootCause(err error) error {
	for {
		inner := errors.Unwrap(err)
		if inner == nil {
			return err
		}
		err = inner
	}
}

// deviceInventory summarizes the disk handles udev actually published, so a
// mount source typo or an absent disk is visible in the error itself.
func deviceInventory() string {
	for _, dir := range []string{"/dev/disk/by-label", "/dev/disk/by-uuid"} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) == 0 {
			continue
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return fmt.Sprintf("%s provides: %s", dir, strings.Join(names, ", "))
	}
	return "no /dev/disk/by-label nor /dev/disk/by-uuid entries"
}

// Because of the next requirements, we are going to mount all
// mountpoints in the initrd stage:
//
//   - /sysroot/etc must be mounted by initrd, because systemd requires rootfs
//     or /etc to be mounted before exec /sbin/init.
//   - /sysroot/etc requires /sysroot/var to be mounted, because /sysroot/etc
//     binds to /sysroot/var/etc by default.
//   - simplek8s.yaml could defines more complex environments to mount /etc.
func writeMounts(mounts []mount.MountPoint, where string) ([]string, error) {
	log.WithFields(log.Fields{
		"mountCount": len(mounts),
		"where":      where,
	}).Trace("start")
	defer log.Trace("end")

	// Ensure that /dev is populated by udev. devtmpfs may already provide
	// the device nodes needed by direct /dev/sdX mounts, so do not abort
	// the boot just because udev is unavailable.
	if err := populateDev(); err != nil {
		log.WithField("udevErr", err).Warn("cannot populate /dev by udev, continuing with devtmpfs")
	}

	var warnings []string
	for _, m := range mounts {
		origTarget := m.Target
		var skip bool
		var err error
		m, skip, err = prepareMount(m, where, &warnings)
		if err != nil {
			return warnings, err
		}
		if skip {
			continue
		}

		log.WithField("mountpoint", m).Trace()
		if err := sysMount(m); err != nil {
			// Name source, target AND data: the kernel EINVAL alone
			// never says which option the filesystem rejected.
			// On ENODEV, say why: missing/incompatible /lib/modules.
			hint := fsModuleHint(err)
			detail := fmt.Sprintf("skip mount %s: cannot mount %s in %s (data %q)%s: %v", origTarget, m.Source, m.Target, m.Data, hint, err)
			if isCriticalMount(origTarget) {
				return warnings, fmt.Errorf("cannot mount critical %s (%s in %s, data %q)%s: %w", origTarget, m.Source, m.Target, m.Data, hint, err)
			}
			log.Warn(detail)
			warnings = append(warnings, fmt.Sprintf("mount %s skipped: %v", origTarget, rootCause(err)))
			continue
		}
	}

	return warnings, nil
}

func prepareMount(m mount.MountPoint, where string, warnings *[]string) (mount.MountPoint, bool, error) {
	origTarget := m.Target

	// Fix target for /sysroot mounts. Normally, all mountpoints must be
	// relative to /sysroot. The target is validated before anything else:
	// an invalid one must not create or touch a source.
	target, err := safeJoin(where, m.Target)
	if err != nil {
		if err := mountFailure(warnings, origTarget,
			fmt.Sprintf("mount %s skipped: invalid target %s", origTarget, m.Target),
			fmt.Errorf("invalid target %s: %w", m.Target, err)); err != nil {
			return m, false, err
		}
		return m, true, nil
	}
	m.Target = target

	if m.Flags&mount.MountFlagBind != 0 {
		var skip bool
		m, skip, err = prepareBindMount(m, where, origTarget, warnings)
		if err != nil || skip {
			return m, skip, err
		}
	}
	// Device sources must exist before mount(2), which otherwise only
	// reports a bare ENOENT: tell a typo/missing disk (and list what IS
	// present) apart from every other failure.
	if m.Flags&mount.MountFlagBind == 0 && strings.HasPrefix(m.Source, "/dev/") && !common.IsPathExists(m.Source) {
		if err := mountFailure(warnings, origTarget,
			fmt.Sprintf("mount %s skipped: device %s does not exist", origTarget, m.Source),
			fmt.Errorf("device %s does not exist (currently %s)", m.Source, deviceInventory())); err != nil {
			return m, false, err
		}
		return m, true, nil
	}

	return m, false, nil
}

func prepareBindMount(m mount.MountPoint, where, origTarget string, warnings *[]string) (mount.MountPoint, bool, error) {
	// Fix source for bind mounts. A relative source is interpreted
	// from the root of the new filesystem.
	sourcePath := m.Source
	if !filepath.IsAbs(sourcePath) {
		sourcePath = "/" + sourcePath
	}
	source, err := safeJoin(where, sourcePath)
	if err != nil {
		if err := mountFailure(warnings, origTarget,
			fmt.Sprintf("mount %s skipped: invalid source %s", origTarget, m.Source),
			fmt.Errorf("invalid source %s: %w", m.Source, err)); err != nil {
			return m, false, err
		}
		return m, true, nil
	}
	m.Source = source

	// A missing source is only created when the mount owns a built-in
	// backing directory (ex: /var/home). A source named by the user in
	// simplek8s.yaml is never invented: mounting an empty directory
	// over a populated target would hide its content.
	if m.CreateSource {
		if err := ensureBindSource(m.Source, m.Target, m.Chmod); err != nil {
			if err := mountFailure(warnings, origTarget,
				fmt.Sprintf("mount %s skipped: cannot create source %s", origTarget, m.Source),
				fmt.Errorf("cannot create source %s: %w", m.Source, err)); err != nil {
				return m, false, err
			}
			return m, true, nil
		}
	} else if _, err := os.Lstat(m.Source); err != nil {
		if err := mountFailure(warnings, origTarget,
			fmt.Sprintf("mount %s skipped: source %s does not exist", origTarget, m.Source),
			fmt.Errorf("source %s does not exist: %w", m.Source, err)); err != nil {
			return m, false, err
		}
		return m, true, nil
	}

	return m, false, nil
}

// mountFailure reports a mount that cannot be applied. A critical target (/etc,
// /var) aborts the boot, because everything else hangs off them; any other
// target is skipped with a warning so the machine still boots.
func mountFailure(warnings *[]string, target, warning string, err error) error {
	if isCriticalMount(target) {
		return fmt.Errorf("cannot mount critical %s: %w", target, err)
	}
	log.Warnf("skip mount %s: %v", target, err)
	*warnings = append(*warnings, warning)
	return nil
}

func writeShadows(shadows []passwd.Shadow, where string) error {
	log.WithFields(log.Fields{
		"shadowCount": len(shadows),
		"where":       where,
	}).Trace("start")
	defer log.Trace("end")

	for _, s := range shadows {
		dst, err := safeJoin(where, fmt.Sprintf("/run/credstore/passwd.hashed-password.%s", s.Name))
		if err != nil {
			return fmt.Errorf("invalid credential path: %w", err)
		}
		if err := ensureWriteFile(dst, fmt.Appendf(nil, "%s", s.Password), 0o400, 0, 0); err != nil {
			return fmt.Errorf("cannot write credential %s: %w", dst, err)
		}

		// Drop-in for systemd-sysusers.service to ImportCredential.
		// The "root" user is already defined by the service itself.
		if s.Name != "root" {
			dst, err = safeJoin(where, fmt.Sprintf("/run/systemd/system/systemd-sysusers.service.d/10-import-credential-%s.conf", s.Name))
			if err != nil {
				return fmt.Errorf("invalid drop-in path: %w", err)
			}
			if err := ensureWriteFile(dst, fmt.Appendf(nil, "[Service]\nImportCredential=passwd.hashed-password.%s\n", s.Name), 0o644, 0, 0); err != nil {
				return fmt.Errorf("cannot write drop-in %s: %w", dst, err)
			}
		}
	}

	return nil
}

func writeGroups(groups []passwd.Group, where string) error {
	log.WithFields(log.Fields{
		"groupCount": len(groups),
		"where":      where,
	}).Trace("start")
	defer log.Trace("end")

	for _, g := range groups {
		dst, err := safeJoin(where, fmt.Sprintf("/run/sysusers.d/group-%s.conf", g.Name))
		if err != nil {
			return fmt.Errorf("invalid group configuration path: %w", err)
		}
		data := fmt.Appendf(nil, "g %s %d\n", g.Name, g.GID)
		for _, u := range g.UserList {
			data = fmt.Appendf(data, "m %s %s\n", u, g.Name)
		}
		if err := ensureWriteFile(dst, data, 0o644, 0, 0); err != nil {
			return fmt.Errorf("cannot write group %s: %w", dst, err)
		}
	}

	return nil
}

// quoteSysusersField renders a value as a quoted systemd-sysusers field. The
// GECOS description comes straight from simplek8s.yaml: quotes and
// backslashes must be escaped to keep it inside the field, while colons and
// control characters must be replaced because systemd-sysusers accepts only
// \" and \\ escapes, and rejects the whole user line when the GECOS holds a
// colon or a control character.
func quoteSysusersField(value string) string {
	var b strings.Builder
	b.Grow(len(value) + 2)
	b.WriteByte('"')
	for _, r := range value {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == '"':
			b.WriteString(`\"`)
		case r == ':' || r < 0x20 || r == 0x7f:
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func writeUsers(users []passwd.User, where string) error {
	log.WithFields(log.Fields{
		"userCount": len(users),
		"where":     where,
	}).Trace("start")
	defer log.Trace("end")

	for _, u := range users {
		// Create sysusers.d configuration file to create the user.
		dst, err := safeJoin(where, fmt.Sprintf("/run/sysusers.d/user-%s.conf", u.Name))
		if err != nil {
			return fmt.Errorf("invalid user configuration path: %w", err)
		}
		data := fmt.Appendf(nil, "u %s %d:%d %s %s %s\n", u.Name, u.UID, u.GID, quoteSysusersField(u.Gecos), u.Home, u.Shell)
		if err := ensureWriteFile(dst, data, 0o644, 0, 0); err != nil {
			return fmt.Errorf("cannot write sysusers.d configuration %s: %w", dst, err)
		}

		// Create tmpfiles.d configuration file to create user's home
		// directory. System users have "/" as home: writing a tmpfiles
		// entry for "/" would chown the root of the new filesystem.
		if u.Home == "/" || u.Home == "" {
			continue
		}
		dst, err = safeJoin(where, fmt.Sprintf("/run/tmpfiles.d/home-%s.conf", u.Name))
		if err != nil {
			return fmt.Errorf("invalid tmpfiles configuration path: %w", err)
		}
		// tmpfiles.d syntax: type path mode user group age. Use numeric
		// IDs so the entry also works before /etc/passwd is updated.
		homeData := fmt.Appendf(nil, "d %s 0750 %d %d -\n", u.Home, u.UID, u.GID)
		if err := ensureWriteFile(dst, homeData, 0o644, 0, 0); err != nil {
			return fmt.Errorf("cannot write tmpfiles configuration %s: %w", dst, err)
		}
	}

	return nil
}

func writeLinks(links []sysroot.Link, where string) error {
	log.WithFields(log.Fields{
		"links": links,
		"where": where,
	}).Trace("start")
	defer log.Trace("end")

	for _, l := range links {
		dst, err := safeJoin(where, l.Path)
		if err != nil {
			return err
		}

		target := l.Target
		if l.Hard {
			// Hard link targets are paths in the new root, not host
			// paths relative to the current process directory.
			target, err = safeJoin(where, l.Target)
			if err != nil {
				return fmt.Errorf("invalid hard link target %q: %w", l.Target, err)
			}
		}

		if err := common.CreateSymlink(
			dst,
			target,
			l.Overwrite,
			l.UID,
			l.GID,
			l.Hard,
		); err != nil {
			return err
		}
	}

	return nil
}

// writeDirectories creates the configured directories. It returns the warnings
// collected on the way: emptying a directory that holds a mounted descendant is
// skipped, since it would delete the content of another filesystem.
func writeDirectories(directories []sysroot.Directory, where string) ([]string, error) {
	log.WithFields(log.Fields{
		"directories": directories,
		"where":       where,
	}).Trace("start")
	defer log.Trace("end")

	var warnings []string
	for _, d := range directories {
		dst, err := safeJoin(where, d.Path)
		if err != nil {
			return warnings, err
		}

		// `overwrite: true` empties the directory, as documented. Never
		// empty a mountpoint nor a directory holding one: os.RemoveAll follows
		// the descendant mount and deletes the content of another filesystem.
		if d.Overwrite {
			mounted, err := hasMountpoint(dst)
			if err != nil {
				warning := fmt.Sprintf("directory %s not emptied: cannot inspect mountpoints: %v", d.Path, err)
				log.WithField("path", dst).Warn(warning)
				warnings = append(warnings, warning)
			} else if mounted {
				warning := fmt.Sprintf("directory %s not emptied: it is or contains a mountpoint", d.Path)
				log.WithField("path", dst).Warn(warning)
				warnings = append(warnings, warning)
			} else if err := os.RemoveAll(dst); err != nil {
				return warnings, fmt.Errorf("cannot empty directory %s: %w", dst, err)
			}
		}

		if err := os.MkdirAll(dst, d.Mode); err != nil {
			return warnings, fmt.Errorf("cannot create directory %s: %w", dst, err)
		}
		// MkdirAll keeps the mode of existing directories and honours the
		// umask for new ones, so enforce both explicitly. chown must run
		// before chmod because changing owner clears setgid.
		if err := osChown(dst, d.UID, d.GID); err != nil {
			return warnings, fmt.Errorf("cannot chown directory %s: %w", dst, err)
		}
		if err := os.Chmod(dst, d.Mode); err != nil {
			return warnings, fmt.Errorf("cannot chmod directory %s: %w", dst, err)
		}
	}

	return warnings, nil
}

// mountTargets returns the targets that are currently mounted. It is a
// variable so tests can inject them: checking for mountpoints needs no
// privileged mount.
var mountTargets = func() ([]string, error) {
	data, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return nil, err
	}
	entries, err := procfs.ParseMounts(string(data))
	if err != nil {
		return nil, err
	}
	targets := make([]string, 0, len(entries))
	for _, entry := range entries {
		targets = append(targets, entry.Target)
	}
	return targets, nil
}

// hasMountpoint reports whether path is a mountpoint or contains one. Emptying
// such a directory must be skipped: os.RemoveAll would follow the descendant
// mount and delete the contents of another filesystem. An unreadable mount table
// is returned as an error so callers fail closed and preserve the directory.
func hasMountpoint(path string) (bool, error) {
	targets, err := mountTargets()
	if err != nil {
		return false, err
	}
	clean := filepath.Clean(path)
	for _, target := range targets {
		target = filepath.Clean(target)
		if target == clean || strings.HasPrefix(target, clean+string(os.PathSeparator)) {
			return true, nil
		}
	}
	return false, nil
}

func writeFiles(files []sysroot.File, where string) error {
	log.WithFields(log.Fields{
		"fileCount": len(files),
		"where":     where,
	}).Trace("start")
	defer log.Trace("end")

	for _, f := range files {
		dst, err := safeJoin(where, f.Filename)
		if err != nil {
			return err
		}

		// If overwrite == false and file exists, skip it.
		if !f.Overwrite && common.IsPathExists(dst) {
			continue
		}

		if err := ensureWriteFile(dst, f.Content, f.Mode, f.UID, f.GID); err != nil {
			return err
		}
	}

	return nil
}

func writeNonPersistentSession(sr *sysroot.Sysroot) error {
	// Do nothing if simplek8s.yaml is found.
	if slices.IndexFunc(sr.Files, func(f sysroot.File) bool {
		return f.Filename == "/run/simplek8s/simplek8s.yaml"
	}) >= 0 {
		return nil
	}

	// Generate root password.
	plain, hash, err := generateshadow.GeneratePwdWithDefault("root")
	if err != nil {
		return fmt.Errorf("can not generate root pwd: %w", err)
	}
	for _, f := range []sysroot.File{{
		Overwrite: true,
		Filename:  "/run/credstore/passwd.hashed-password.root",
		Content:   []byte(hash),
		Mode:      0o400,
		UID:       0,
		GID:       0,
	}, {
		Overwrite: true,
		Filename:  "/run/issue.d/80-root-random-password.issue",
		Content:   fmt.Appendf(nil, "\n\\e{red}You are running a non persistent session!\\e{reset}\n  Root pwd: %s\n", plain),
		Mode:      0o644,
		UID:       0,
		GID:       0,
	}} {
		sr.Files = common.UpdateOrAppend(sr.Files, f, func(a sysroot.File, b sysroot.File) bool {
			return a.Filename == b.Filename
		})
	}

	return nil
}

// warningsOnScreen is how many boot warnings the login banner lists. A broken
// config can produce dozens, and they would push the login prompt off screen.
const warningsOnScreen = 5

// warningsWidth is the wrapping width of the banner: 80 columns minus a
// margin, because agetty breaks longer lines wherever they overflow and the
// leftover would look like another warning.
const warningsWidth = 76

// writeWarnings renders every warning collected during boot as a single issue
// banner, so the login screen says what went wrong instead of pointing at a
// log file. The full, unwrapped text is already in the kernel log: every
// warning is logged when it is produced.
func writeWarnings(sr *sysroot.Sysroot) {
	if len(sr.Warnings) == 0 {
		return
	}

	var b strings.Builder
	b.WriteString("\n\\e{yellow}Warnings:\\e{reset}\n")
	for i, warning := range sr.Warnings {
		if i == warningsOnScreen {
			fmt.Fprintf(&b, "- and %d more (see dmesg)\n", len(sr.Warnings)-warningsOnScreen)
			break
		}
		writeWarningBullet(&b, warning)
	}

	sr.Files = common.UpdateOrAppend(sr.Files, sysroot.File{
		Overwrite: true,
		Filename:  "/run/issue.d/79-warnings.issue",
		Content:   []byte(b.String()),
		Mode:      0o644,
		UID:       0,
		GID:       0,
	}, func(a, b sysroot.File) bool {
		return a.Filename == b.Filename
	})
}

// writeWarningBullet writes one warning as a "- " bullet wrapped at
// warningsWidth, indenting the continuation lines so a long message is not
// mistaken for several warnings.
func writeWarningBullet(b *strings.Builder, warning string) {
	words := strings.Fields(warning)
	if len(words) == 0 {
		return
	}

	line := "- " + words[0]
	for _, word := range words[1:] {
		if len(line)+1+len(word) > warningsWidth {
			b.WriteString(line + "\n")
			line = "  " + word
			continue
		}
		line += " " + word
	}
	b.WriteString(line + "\n")
}

// Write populates a directory `where` with the contents of a Sysroot using
// Systemd toolsets as tmpfiles and sysusers.
//
// Mountpoints will be mounted without using systemd because systemd does not
// reloads /etc.
func Write(sr *sysroot.Sysroot, where string) error {
	log.WithFields(log.Fields{
		"where": where,
	}).Trace("start")
	defer log.Trace("end")

	if !common.IsDir(where) {
		return fmt.Errorf("%q is not a directory", where)
	}

	if err := writeNonPersistentSession(sr); err != nil {
		log.WithError(err).Error("cannot write non persistent session")
		return err
	}
	mountWarnings, err := writeMounts(sr.Mounts, where)
	if err != nil {
		log.WithError(err).Error("cannot write mounts")
		return err
	}
	sr.Warnings = append(sr.Warnings, mountWarnings...)
	// Directories go before links and files: emptying an overwrite directory
	// would delete a link or a file created by this same config. Files go
	// before links so a hard link can point at a file declared above: a hard
	// link needs its target to exist.
	directoryWarnings, err := writeDirectories(sr.Directories, where)
	if err != nil {
		log.WithError(err).Error("cannot write directories")
		return err
	}
	sr.Warnings = append(sr.Warnings, directoryWarnings...)
	writeWarnings(sr)
	if err := writeFiles(sr.Files, where); err != nil {
		log.WithError(err).Error("cannot write files")
		return err
	}
	if err := writeLinks(sr.Links, where); err != nil {
		log.WithError(err).Error("cannot write links")
		return err
	}
	if err := writeShadows(sr.Shadows, where); err != nil {
		log.WithError(err).Error("cannot write " + filepath.Join(where, "/etc/shadow"))
		return err
	}
	if err := writeGroups(sr.Groups, where); err != nil {
		log.WithError(err).Error("cannot write " + filepath.Join(where, "/etc/groups"))
		return err
	}
	if err := writeUsers(sr.Users, where); err != nil {
		log.WithError(err).Error("cannot write " + filepath.Join(where, "/etc/passwd"))
		return err
	}

	return nil
}
