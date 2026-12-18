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
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diskfs/go-diskfs"
	"github.com/diskfs/go-diskfs/disk"
	"golang.org/x/sys/unix"
)

func countOpenFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skipf("cannot inspect /proc/self/fd: %v", err)
	}
	return len(entries)
}

func TestScanDeviceForYamlDoesNotLeakFDs(t *testing.T) {
	diskImage := filepath.Join(t.TempDir(), "disk.img")
	if err := os.WriteFile(diskImage, make([]byte, 1024*1024), 0o644); err != nil {
		t.Fatal(err)
	}

	before := countOpenFDs(t)
	for i := 0; i < 10; i++ {
		scanDeviceForYaml(diskImage)
	}
	after := countOpenFDs(t)

	if after-before > 1 {
		t.Fatalf("scanDeviceForYaml leaked %d file descriptors", after-before)
	}
}

func TestReadConfigFileSizeLimit(t *testing.T) {
	ok := bytes.Repeat([]byte("a"), MaxConfigSize)
	if _, err := readConfigFile(bytes.NewReader(ok)); err != nil {
		t.Fatalf("max-size file rejected: %v", err)
	}

	tooBig := bytes.Repeat([]byte("a"), MaxConfigSize+1)
	if _, err := readConfigFile(bytes.NewReader(tooBig)); err == nil {
		t.Fatal("expected an error for an oversized file")
	}
}

func TestGetConfigReportsTimeout(t *testing.T) {
	_, _, err := GetConfig(-time.Second)
	if !errors.Is(err, ErrConfigTimeout) {
		t.Fatalf("GetConfig() error = %v, want ErrConfigTimeout", err)
	}
}

func TestWaitForRetryStopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	if waitForRetry(ctx, time.Second) {
		t.Fatal("waitForRetry returned true for a cancelled context")
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("waitForRetry waited %s after cancellation, want an immediate return", elapsed)
	}
}

// A removable drive with no media (an empty optical drive or card reader) must
// not abort the scan or become a warning: it is simply not a candidate.
func TestScanDeviceForYamlIgnoresNoMedium(t *testing.T) {
	origOpenDisk := openDisk
	t.Cleanup(func() { openDisk = origOpenDisk })
	openDisk = func(device string, _ ...diskfs.OpenOpt) (*disk.Disk, error) {
		return nil, fmt.Errorf("could not open device %s with mode 0: %w", device, unix.ENOMEDIUM)
	}

	_, _, content, err := scanDeviceForYaml("/dev/sr0")
	if err != nil {
		t.Fatalf("scanDeviceForYaml() error = %v, want nil for a device with no medium", err)
	}
	if content != nil {
		t.Fatalf("scanDeviceForYaml() content = %q, want nil", content)
	}
}

func TestScanDeviceForYamlKeepsOtherOpenErrors(t *testing.T) {
	origOpenDisk := openDisk
	t.Cleanup(func() { openDisk = origOpenDisk })
	openDisk = func(device string, _ ...diskfs.OpenOpt) (*disk.Disk, error) {
		return nil, fmt.Errorf("could not open device %s with mode 0: %w", device, unix.EACCES)
	}

	if _, _, _, err := scanDeviceForYaml("/dev/sda"); !errors.Is(err, unix.EACCES) {
		t.Fatalf("scanDeviceForYaml() error = %v, want EACCES reported", err)
	}
}

func TestGetYamlContentIgnoresNoMediumDevice(t *testing.T) {
	diskFilename := newFAT32Disk(t, map[string][]byte{
		"/simplek8s/simplek8s.yaml": []byte("hello"),
	})
	noMedium := filepath.Join(t.TempDir(), "sr0")
	if err := os.WriteFile(noMedium, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	origOpenDisk := openDisk
	t.Cleanup(func() { openDisk = origOpenDisk })
	openDisk = func(device string, opts ...diskfs.OpenOpt) (*disk.Disk, error) {
		if device == noMedium {
			return nil, fmt.Errorf("could not open device %s with mode 0: %w", device, unix.ENOMEDIUM)
		}
		return origOpenDisk(device, opts...)
	}

	where, content, err := getYamlContent([]string{noMedium, diskFilename})
	if err != nil {
		t.Fatalf("getYamlContent() error = %v, want the readable disk", err)
	}
	if string(content) != "hello" {
		t.Fatalf("content = %q, want the readable disk config", content)
	}
	if !strings.HasSuffix(where, "/simplek8s/simplek8s.yaml") {
		t.Fatalf("where = %q, want the config path", where)
	}

	if where, content, err := getYamlContent([]string{noMedium}); err != nil {
		t.Fatalf("getYamlContent() error = %v, want no error for a device with no medium", err)
	} else if where != "" || content != nil {
		t.Fatalf("getYamlContent() = %q, %q; want no candidate", where, content)
	}
}
