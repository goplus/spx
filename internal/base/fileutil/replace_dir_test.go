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

package fileutil

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestReplaceDir(t *testing.T) {
	parent := t.TempDir()
	dst := filepath.Join(parent, "published")
	publish := func(dir string) error {
		return os.WriteFile(filepath.Join(dir, "data"), []byte("original"), 0o644)
	}
	if err := ReplaceDir(filepath.Join(dst, "nested"), publish); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing parent: %v", err)
	}
	if err := ReplaceDir(dst, publish); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("incomplete output")
	for _, tc := range []struct {
		name     string
		populate func(string) error
	}{
		{"prepare", func(string) error { return failure }},
		{"rename", os.Remove},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := ReplaceDir(dst, tc.populate); err == nil {
				t.Fatal("failed replacement reported success")
			}
			assertReplacementContent(t, filepath.Join(dst, "data"), "original")
			if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 {
				t.Fatalf("unexpected staging files: %v, %v", entries, err)
			}
		})
	}
	file := filepath.Join(dst, "data")
	if err := ReplaceDir(file, publish); err == nil {
		t.Fatal("published a directory over a regular file")
	}
	assertReplacementContent(t, file, "original")
	if err := ReplaceDir(dst, func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale file after successful replacement: %v", err)
	}
}

func TestPublishDirFallback(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		exchangeErr, wantErr error
	}{
		{"policy blocked", syscall.EPERM, nil},
		{"unknown flag", syscall.EINVAL, nil},
		{"unsupported", errors.ErrUnsupported, nil},
		{"exchange failure", syscall.EIO, syscall.EIO},
		{"backup failure", syscall.EPERM, os.ErrNotExist},
		{"rollback", syscall.EPERM, os.ErrNotExist},
		{"cleanup failure", syscall.EPERM, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			final, previous := filepath.Join(root, "web"), filepath.Join(root, "previous")
			staged := filepath.Join(root, "new")
			writeDirFixture(t, filepath.Join(final, "index.html"), "old")
			if tc.name != "rollback" {
				writeDirFixture(t, filepath.Join(staged, "index.html"), "new")
			}
			switch tc.name {
			case "backup failure":
				previous = filepath.Join(root, "missing", "previous")
			case "cleanup failure":
				if runtime.GOOS == "windows" || os.Geteuid() == 0 {
					t.Skip("requires POSIX permissions and an unprivileged user")
				}
				if err := os.Chmod(final, 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(previous, 0o755) })
			}
			err := publishDir(staged, final, previous, func(string, string) error { return tc.exchangeErr })
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("publish error = %v, want %v", err, tc.wantErr)
			}
			want := "new"
			if tc.wantErr != nil {
				want = "old"
			}
			assertReplacementContent(t, filepath.Join(final, "index.html"), want)
			if tc.name == "cleanup failure" {
				assertReplacementContent(t, filepath.Join(previous, "index.html"), "old")
			} else if _, err := os.Stat(previous); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("left backup: %v", err)
			}
		})
	}
}

func TestRestoreDirPreservesBlockedBackup(t *testing.T) {
	root := t.TempDir()
	previous, final := filepath.Join(root, "previous"), filepath.Join(root, "web")
	writeDirFixture(t, filepath.Join(previous, "index.html"), "working")
	writeDirFixture(t, filepath.Join(final, "index.html"), "another export")
	cause := errors.New("installation failed")
	err := restoreDir(previous, final, cause)
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), previous) {
		t.Fatalf("rollback lost the installation error or backup location: %v", err)
	}
	assertReplacementContent(t, filepath.Join(previous, "index.html"), "working")
	assertReplacementContent(t, filepath.Join(final, "index.html"), "another export")
}

func writeDirFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	writeReplacementFile(t, path, data, 0o600)
}
