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

// Package bootstrap get Config from a "simplek8s.yaml".
package bootstrap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/simplek8s/simplek8s-init/pkg/common"
	"github.com/simplek8s/simplek8s-init/pkg/linux/mount"
	"github.com/simplek8s/simplek8s-init/pkg/linux/sysfs"
	"github.com/simplek8s/simplek8s-init/pkg/simplek8s/udev"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/disk"
	"github.com/diskfs/go-diskfs/filesystem"
	"github.com/goccy/go-yaml"
	log "github.com/sirupsen/logrus"
	"golang.org/x/sys/unix"
)

const (
	ConfigVersion1         = "1"
	DefaultBlockdevTimeout = 1 * time.Second
	// MaxConfigSize caps how much of a candidate simplek8s.yaml is read.
	// The file lives on a FAT partition and is parsed in the initramfs, so
	// the cap bounds a corrupt or hostile file, not a usage quota: a real
	// configuration is a few KiB. 1 MiB is what systemd allows for a single
	// credential (CREDENTIAL_SIZE_MAX) and what the Kubernetes API allows
	// for a Secret or ConfigMap (MaxSecretSize). Larger payloads belong to
	// external fetching, not to the yaml.
	MaxConfigSize = 1 << 20 // 1 MiB
)

// ErrConfigTimeout means no simplek8s.yaml appeared before the rootwait
// window expired.
var ErrConfigTimeout = errors.New("simplek8s.yaml search timed out")

var simpleK8sYamlName = regexp.MustCompile("^simplek8s.ya?ml$")

// openDisk is a variable so tests can simulate devices that fail to open,
// such as an optical drive with no medium inserted.
var openDisk = diskfs.Open

type Group struct {
	GID    *int   `yaml:",omitempty"`
	Name   string `yaml:""`
	System *bool  `yaml:",omitempty"`
}
type User struct {
	UID                         *int     `yaml:",omitempty"`
	GID                         *int     `yaml:",omitempty"`
	Name                        string   `yaml:""`
	PasswordHash                *string  `yaml:"password_hash,omitempty"`
	DeprecatedPasswordHash      *string  `yaml:"passwordHash,omitempty"` // Deprecated: use PasswordHash
	SSHAuthorizedKeys           []string `yaml:"ssh_authorized_keys,omitempty"`
	DeprecatedSSHAuthorizedKeys []string `yaml:"sshAuthorizedKeys,omitempty"` // Deprecated: use SSHAuthorizedKeys
	Groups                      []string `yaml:",omitempty"`
	System                      *bool    `yaml:",omitempty"`
	Gecos                       *string  `yaml:",omitempty"`
}
type Mount struct {
	What    string   `yaml:""`
	Where   string   `yaml:""`
	Type    *string  `yaml:",omitempty"`
	Options *string  `yaml:",omitempty"`
	After   []string `yaml:",omitempty"`
}
type Link struct {
	Overwrite *bool   `yaml:",omitempty"`
	Path      string  `yaml:""`
	Target    string  `yaml:""`
	Owner     *string `yaml:",omitempty"`
	Hard      *bool   `yaml:",omitempty"`
}
type Directory struct {
	Overwrite   *bool   `yaml:",omitempty"`
	Path        string  `yaml:""`
	Owner       *string `yaml:",omitempty"`
	Permissions *string `yaml:",omitempty"`
}
type File struct {
	Overwrite   *bool   `yaml:",omitempty"`
	Path        string  `yaml:""`
	Encoding    *string `yaml:",omitempty"`
	Content     *string `yaml:",omitempty"`
	Owner       *string `yaml:",omitempty"`
	Permissions *string `yaml:",omitempty"`
}
type Storage struct {
	Mounts      []Mount     `yaml:",omitempty"`
	Links       []Link      `yaml:",omitempty"`
	Directories []Directory `yaml:",omitempty"`
	Files       []File      `yaml:",omitempty"`
}
type Config struct {
	Version string   `yaml:""`
	Groups  []Group  `yaml:",omitempty"`
	Users   []User   `yaml:",omitempty"`
	Storage *Storage `yaml:",omitempty"`
}

func (c *Config) String() string {
	j, _ := yaml.MarshalWithOptions(c, yaml.Indent(2))
	return string(j)
}

// readConfigFile reads at most MaxConfigSize bytes from a candidate file.
func readConfigFile(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxConfigSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxConfigSize {
		return nil, fmt.Errorf("file exceeds the %d byte limit", MaxConfigSize)
	}
	return b, nil
}

// scanDirectoryForYaml returns the first readable simplek8s.yaml candidate in
// path. A candidate that exists but cannot be read (too large, I/O error) is
// reported as an error while the scan continues, so a valid candidate further
// down the search order still wins and a broken one is not reported as "not
// found".
func scanDirectoryForYaml(fs filesystem.FileSystem, path string) (string, []byte, error) {
	// ReadDir expects an io/fs path: relative, with "." for the root.
	readPath := strings.Trim(path, "/")
	if readPath == "" {
		readPath = "."
	}
	fis, err := fs.ReadDir(readPath)
	if err != nil {
		log.WithFields(log.Fields{
			"readDirErr": err,
			"path":       path,
		}).Debug("skipping")
		// A missing directory is not a candidate: do not report it.
		return "", nil, nil
	}

	var candidateErr error

	for _, fi := range fis {
		filename := fi.Name()
		fullFilename := filepath.Join(path, filename)
		isDir := fi.IsDir()
		rMath := simpleK8sYamlName.MatchString(filename)
		log.WithFields(log.Fields{
			"fullFilename": fullFilename,
			"isDir":        isDir,
			"rMath":        rMath,
		}).Debug()

		if isDir || !rMath {
			log.WithFields(log.Fields{
				"fullFilename": fullFilename,
				"filename":     filename,
			}).Debug("skipping")
			continue
		}

		file, err := fs.OpenFile(fullFilename, os.O_RDONLY)
		if err != nil {
			log.WithField("openFileErr", err).Warn()
			if candidateErr == nil {
				candidateErr = fmt.Errorf("cannot open %s: %w", fullFilename, err)
			}
			continue
		}

		b, err := readConfigFile(file)
		file.Close()
		if err != nil {
			log.WithField("filename", fullFilename).Warn(err)
			if candidateErr == nil {
				candidateErr = fmt.Errorf("cannot read %s: %w", fullFilename, err)
			}
			continue
		}

		// Trim NUL chars. Never log the content itself: it holds password
		// hashes, SSH keys and other credentials.
		b = bytes.Trim(b, "\x00")

		return fullFilename, b, nil
	}

	return "", nil, candidateErr
}

func scanPartitionForYaml(disk *disk.Disk, partitionIndex int) (string, []byte, error) {
	directories := []string{
		"/",
		"/simplek8s/",
		"/EFI/",
		"/EFI/simplek8s/",
		"/boot/",
		"/boot/simplek8s/",
		"/boot/EFI/",
		"/boot/EFI/simplek8s/",
	}

	fs, err := disk.GetFilesystem(partitionIndex)
	if err != nil {
		log.Debug("fs err", err)
		return "", nil, nil
	}

	if fs.Type() != filesystem.TypeFat32 {
		log.WithField("partitionIndex", partitionIndex).Debug("skipping")
		return "", nil, nil
	}

	// Search first readable simplek8s.yaml file. A candidate that exists but
	// cannot be read is remembered so it is reported if no other candidate in
	// this partition is usable.
	var candidateErr error
	for _, path := range directories {
		fullFilename, b, err := scanDirectoryForYaml(fs, path)
		if b != nil {
			return fullFilename, b, nil
		}
		if err != nil && candidateErr == nil {
			candidateErr = err
		}
	}

	return "", nil, candidateErr
}

func scanDeviceForYaml(device string) (int, string, []byte, error) {
	disk, err := openDisk(device, diskfs.WithOpenMode(diskfs.ReadOnly))
	if err != nil {
		log.WithField("diskErr", err).Debug()
		// Optical drives and card readers show up as block devices even with
		// no media inserted. That is not a config candidate to report.
		if errors.Is(err, unix.ENOMEDIUM) {
			return 0, "", nil, nil
		}
		return 0, "", nil, err
	}
	defer disk.Close()

	nPartitions := 0
	if pt, err := disk.GetPartitionTable(); err != nil {
		// Maybe the block device has not partition table because the filesystem
		// is on the entire block device. Ex: `blockDevices = ["/dev/vda1"]`.
		log.WithField("partitionTableErr", err).Debug()
	} else {
		nPartitions = len(pt.GetPartitions())
	}

	// A candidate that exists but cannot be read is remembered so it is
	// reported if no partition holds a usable one.
	var candidateErr error
	for partitionIndex := 0; partitionIndex <= nPartitions; partitionIndex++ {
		log.WithField("partitionIndex", partitionIndex).Debug()

		fullFilename, b, err := scanPartitionForYaml(disk, partitionIndex)
		if b != nil {
			return partitionIndex, fullFilename, b, nil
		}
		if err != nil && candidateErr == nil {
			candidateErr = err
		}
	}

	return 0, "", nil, candidateErr
}

// Could returns `nil, nil` if it can't find any `simplek8s.yaml` file.
func getYamlContent(blockDevices []string) (string, []byte, error) {
	log.WithFields(log.Fields{
		"blockDevices": blockDevices,
	}).Trace("start")
	defer log.Trace("end")

	if len(blockDevices) == 0 {
		return "", nil, nil
	}

	// diskfs requires "/dev" to open raw devices.
	if !common.IsPathExists(blockDevices[0]) {
		err := mount.Mount(mount.Mountpoints.Dev)
		if err != nil {
			return "", nil, err
		}
		defer mount.Unmount(mount.Mountpoints.Dev.Target, 0)
	}

	// A candidate that exists but cannot be read is remembered so it is
	// reported if no device holds a usable one.
	var candidateErr error
	for _, device := range blockDevices {
		log.WithField("device", device).Debug()

		partitionIndex, fullFilename, b, err := scanDeviceForYaml(device)
		if b != nil {
			log.WithFields(log.Fields{
				"device":         device,
				"partitionIndex": partitionIndex,
				"fullFilename":   fullFilename,
			}).Info("simplek8s yaml found")
			where := fmt.Sprintf("%s p%d %s", device, partitionIndex, fullFilename)
			return where, b, nil
		}
		if err != nil && candidateErr == nil {
			candidateErr = err
		}
	}
	return "", nil, candidateErr
}

// sanitizeParseError strips the YAML source excerpts that the parser embeds in
// its errors: the offending lines may hold a password hash, an SSH key or a
// secret, and errors are both logged and shown to the operator. Only the
// position and the reason are kept.
func sanitizeParseError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("cannot parse simplek8s.yaml: %s", yaml.FormatError(err, false, false))
}

func unmarshal(yamlContent []byte) (*Config, error) {
	config := &Config{
		Version: ConfigVersion1,
	}

	if err := yaml.UnmarshalWithOptions(yamlContent, config, yaml.Strict()); err != nil {
		// Do not log the content: it contains password hashes.
		sanitized := sanitizeParseError(err)
		log.WithField("bytes", len(yamlContent)).Warn(sanitized)
		return nil, sanitized
	}

	// An empty document (empty file, only comments) leaves the struct at its
	// zero value, so default the version again after parsing.
	if config.Version == "" {
		config.Version = ConfigVersion1
	}

	if config.Version != ConfigVersion1 {
		err := fmt.Errorf("unsupported simplek8s config version %q, want %q", config.Version, ConfigVersion1)
		log.Warn(err)
		return nil, err
	}

	for i := range config.Users {
		u := &config.Users[i]
		if u.PasswordHash == nil {
			u.PasswordHash = u.DeprecatedPasswordHash
		}
		u.DeprecatedPasswordHash = nil
		if u.SSHAuthorizedKeys == nil {
			u.SSHAuthorizedKeys = u.DeprecatedSSHAuthorizedKeys
		}
		u.DeprecatedSSHAuthorizedKeys = nil
	}

	return config, nil
}

// waitForRetry waits one retry interval, returning false early if the context
// expires so the rootwait timeout is honoured instead of overshooting by a
// full sleep.
func waitForRetry(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// This function will stay finding for block devices until `ctx`
// context is cancelled or `simplek8s.yaml` file is found and read.
func getFromBlockDevices(ctx context.Context) (string, []byte, error) {
	log.Trace("start")
	defer log.Trace("end")

	// Ensure that /dev is populated by udev. devtmpfs already creates
	// block device nodes on boot, so a missing or broken udev only means
	// labels may not resolve; keep scanning instead of aborting.
	if err := udev.PopulateDev(); err != nil {
		log.WithField("udevErr", err).Warn("cannot populate /dev by udev, continuing with devtmpfs")
	}

	timeoutErr := func() error {
		return fmt.Errorf("%w after the rootwait window: %v", ErrConfigTimeout, ctx.Err())
	}

	for {
		select {
		case <-ctx.Done():
			// Context was canceled or deadline exceeded: no config found
			// within the rootwait window.
			return "", nil, timeoutErr()

		default:
			// Get all block devices.
			blockDevices, err := sysfs.GetBlockDevices()
			if err != nil {
				log.Error(err)
				return "", nil, err
			}

			// TODO: Add support for cmdline blockdev=<device>.
			// if blockdev, err := procfs.GetCmdlineValue("blockdev", ""); err != nil {
			// 	log.Error(err)
			// 	return nil, err
			// } else if blockdev != "" {
			// 	blockDevices = append(blockDevices, blockdev)
			// }

			if len(blockDevices) == 0 {
				// No block devices, try again later.
				if !waitForRetry(ctx, time.Second) {
					return "", nil, timeoutErr()
				}
				continue
			}

			// Search for `simplek8s.yaml` content across all block devices.
			where, data, err := getYamlContent(blockDevices)
			if err != nil {
				log.Error(err)
				return "", nil, err
			}
			if data == nil {
				// File not found, try again later.
				if !waitForRetry(ctx, time.Second) {
					return "", nil, timeoutErr()
				}
				continue
			}

			// File found.
			return where, data, nil
		}
	}
}

// GetConfig retrieves SimpleK8s Config.
func GetConfig(timeout time.Duration) (string, *Config, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	if err := ctx.Err(); err != nil {
		return "", nil, fmt.Errorf("%w: %v", ErrConfigTimeout, err)
	}

	// TODO: Fetch from URLs (static and kernel args):
	// 		 https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/instancedata-data-retrieval.html
	// 		 http://169.254.169.254/latest/user-data
	//		 https://cloudinit.readthedocs.io/en/latest/reference/datasources/nocloud.html

	where, data, err := getFromBlockDevices(ctx)
	if err != nil {
		return "", nil, err
	}
	if data == nil {
		return "", nil, nil
	}
	config, err := unmarshal(data)
	return where, config, err
}
