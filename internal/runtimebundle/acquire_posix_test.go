//go:build darwin || linux

/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package runtimebundle

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestOpenVerifiedAcquireRootFileClosesRejectedAsset(t *testing.T) {
	// os.File cleanup must not hide a descriptor the verifier failed to close.
	previousGC := debug.SetGCPercent(-1)
	t.Cleanup(func() { debug.SetGCPercent(previousGC) })
	runtime.GC()
	for _, mismatch := range []string{"size", "digest"} {
		t.Run(mismatch, func(t *testing.T) {
			const payload = "trusted"
			path := filepath.Join(t.TempDir(), "asset")
			if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(filepath.Dir(path))
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()

			// Confirm inspection identifies this file, independently of unrelated
			// descriptors opened or closed elsewhere in the process.
			probe, err := root.Open("asset")
			if err != nil {
				t.Fatal(err)
			}
			defer probe.Close()
			if fds := acquireTestFileDescriptors(t, path); len(fds) != 1 || fds[0] != int(probe.Fd()) {
				t.Fatalf("open asset descriptors = %v, want [%d]", fds, probe.Fd())
			}
			if err := probe.Close(); err != nil {
				t.Fatal(err)
			}

			size, digest := int64(len(payload)), testDigest(payload)
			if mismatch == "size" {
				size++
			} else {
				digest = testDigest("changed")
			}
			file, err := openVerifiedAcquireRootFile(root, "asset", size, digest)
			if file != nil {
				defer file.Close()
			}
			if file != nil || !errors.Is(err, ErrDigestMismatch) {
				t.Fatalf("open rejected asset = %v, %v; want ErrDigestMismatch", file, err)
			}
			if fds := acquireTestFileDescriptors(t, path); len(fds) != 0 {
				t.Fatalf("verification failure leaked asset descriptors: %v", fds)
			}
		})
	}
}

func TestPublishAssetTemporaryFilePermissionFailure(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("permission failure requires an unprivileged process")
	}
	path := t.TempDir()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// The sidecar must already exist when we make the directory read-only.
	if err := os.WriteFile(filepath.Join(path, lockSidecarPath("asset")), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := root.Chmod(".", 0o500); err != nil {
		t.Fatal(err)
	}
	defer root.Chmod(".", 0o700)

	spec := acquireTestSpec("asset", "trusted")
	spec.Fetch = func(context.Context, string, io.Writer) error {
		t.Error("temporary-file failure fetched a payload")
		return nil
	}
	if err := publishAsset(t.Context(), path, root, spec); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("unwritable acquisition root: got %v, want permission error", err)
	}
	if names := acquireTestEntryNames(t, path); len(names) != 0 {
		t.Fatalf("temporary-file failure left assets: %v", names)
	}
}

func TestAcquireFileSyncFailuresReleaseLeases(t *testing.T) {
	for _, stage := range []string{"downloaded asset", "acquired asset directory"} {
		t.Run(stage, func(t *testing.T) {
			directory := stage == "acquired asset directory"
			if directory && os.Geteuid() == 0 {
				t.Skip("permission failure requires an unprivileged process")
			}
			root := t.TempDir()
			t.Cleanup(func() {
				if err := os.Chmod(root, 0o700); err != nil {
					t.Error(err)
				}
			})
			spec := acquireTestSpec("asset", "trusted")
			fetch := spec.Fetch
			spec.Fetch = func(ctx context.Context, url string, dst io.Writer) error {
				if err := fetch(ctx, url, dst); err != nil {
					return err
				}
				if directory {
					// Publication only needs write and search permissions. Opening
					// the directory for its final sync must fail without read access.
					return os.Chmod(root, 0o300)
				}
				return dst.(*acquireLimitWriter).destination.(*os.File).Close()
			}
			file, err := AcquireFile(t.Context(), root, spec)
			defer file.Close()
			if restoreErr := os.Chmod(root, 0o700); restoreErr != nil {
				t.Fatal(restoreErr)
			}
			want := os.ErrClosed
			if directory {
				want = os.ErrPermission
			}
			if file != nil || !errors.Is(err, want) || !strings.Contains(err.Error(), "sync "+stage) {
				t.Fatalf("failed sync = %v, %v; want nil file and sync %s: %v", file, err, stage, want)
			}
			names := acquireTestEntryNames(t, root)
			if directory {
				if len(names) != 1 || names[0] != spec.Name {
					t.Fatalf("directory sync failure left assets %v, want only %q", names, spec.Name)
				}
			} else if len(names) != 0 {
				t.Fatalf("asset sync failure left assets: %v", names)
			}

			// A new generation needs both publication and exclusive use locks,
			// including when the previous generation was already renamed.
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			file, err = AcquireFile(ctx, root, acquireTestSpec(spec.Name, "replacement"))
			if err != nil {
				t.Fatalf("acquire after failed sync: %v", err)
			}
			defer file.Close()
			if data, err := io.ReadAll(file); err != nil || string(data) != "replacement" {
				t.Fatalf("recovered asset = %q, %v; want replacement", data, err)
			}
		})
	}
}

func TestAcquireRepairsUnreadableRegularFileOnlyOnline(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read permissionless files")
	}
	root := t.TempDir()
	spec := acquireTestSpec("asset", "replacement")
	if err := os.WriteFile(filepath.Join(root, spec.Name), []byte("stale"), 0); err != nil {
		t.Fatal(err)
	}
	spec.Offline = true
	if file, err := AcquireFile(t.Context(), root, spec); file != nil || !errors.Is(err, os.ErrPermission) {
		file.Close()
		t.Fatalf("offline: got %v, want permission error", err)
	}
	spec.Offline = false
	file, err := AcquireFile(t.Context(), root, spec)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if got, err := io.ReadAll(file); err != nil || string(got) != "replacement" {
		t.Fatalf("online: read %q, %v", got, err)
	}
}

func acquireTestFileDescriptors(t *testing.T, path string) []int {
	t.Helper()
	var asset unix.Stat_t
	if err := unix.Stat(path, &asset); err != nil {
		t.Fatal(err)
	}
	fdDir := "/dev/fd"
	if runtime.GOOS == "linux" {
		fdDir = "/proc/self/fd"
	}
	directory, err := os.Open(fdDir)
	if err != nil {
		t.Skipf("file descriptor inspection unavailable: %v", err)
	}
	defer directory.Close()
	names, err := directory.Readdirnames(-1)
	if err != nil {
		t.Fatal(err)
	}
	var fds []int
	for _, name := range names {
		fd, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		var opened unix.Stat_t
		if err := unix.Fstat(fd, &opened); errors.Is(err, unix.EBADF) {
			// An unrelated descriptor may have closed since enumeration.
			continue
		} else if err != nil {
			t.Fatalf("inspect descriptor %d: %v", fd, err)
		}
		if opened.Dev == asset.Dev && opened.Ino == asset.Ino {
			fds = append(fds, fd)
		}
	}
	return fds
}
