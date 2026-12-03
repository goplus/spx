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

package command

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestInitSourceLinkMatchesNativeOpen(t *testing.T) {
	for _, tc := range []struct {
		name, dest string
		existing   bool
	}{
		{"existing file", "folder/../script", true},
		{"dangling chain", "folder/../script", false},
		{"missing parent", "missing/../script", false},
		{"non-directory parent", "go.mod/../script", false},
		{"cycle", "main.spx", false},
		{"file with trailing slash", "script/", true},
		{"rooted Windows path", "", false},
		{"drive-relative Windows path", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			actual := filepath.Join(root, "actual")
			nested := filepath.Join(actual, "nested")
			if err := os.MkdirAll(nested, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(nested, filepath.Join(root, "folder")); err != nil {
				const windowsPrivilegeNotHeld = syscall.Errno(1314)
				if errors.Is(err, os.ErrPermission) || runtime.GOOS == "windows" && errors.Is(err, windowsPrivilegeNotHeld) {
					t.Skipf("symlink privilege unavailable: %v", err)
				}
				t.Fatal(err)
			}
			paths := []string{filepath.Join(root, "script"), filepath.Join(actual, "script")}
			if tc.existing {
				for _, path := range paths {
					writeCommandTestFile(t, path, "keep")
				}
			}
			module := filepath.Join(root, "go.mod")
			writeCommandTestFile(t, module, "old module")
			source := filepath.Join(root, "main.spx")
			dest := filepath.FromSlash(tc.dest) // preserve ".." in the link text
			if dest == "" {
				if runtime.GOOS != "windows" {
					t.Skip("Windows drive path")
				}
				volume := filepath.VolumeName(root)
				if len(volume) != 2 || volume[1] != ':' {
					t.Skip("temporary directory is not on a drive letter")
				}
				if tc.name == "rooted Windows path" {
					dest = strings.TrimPrefix(paths[1], volume)
				} else {
					t.Chdir(actual)
					dest = volume + "script"
				}
			}
			link := source
			if tc.name == "dangling chain" {
				link = filepath.Join(root, "hop")
				if err := os.Symlink(link, source); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(dest, link); err != nil {
				t.Fatal(err)
			}
			if tc.name == "drive-relative Windows path" {
				t.Chdir(root) // drive-relative links capture the directory at creation
			}

			want, probeErr := nativeInitTarget(t, source, paths, tc.existing)
			if runtime.GOOS != "windows" && tc.dest == "folder/../script" && want != 1 {
				t.Fatalf("native open must follow folder before ..: %v", probeErr)
			}
			cmd := CmdTool{Args: ExtraArgs{Path: root}, GoModTemplate: "new module"}
			err := cmd.Init()
			if (err == nil) != (probeErr == nil) {
				t.Fatalf("init returned %v, native open returned %v", err, probeErr)
			}
			for i, path := range paths {
				switch {
				case i == want:
					if got := readTestFile(t, path); got != initSource {
						t.Errorf("init did not update native target %q", path)
					}
				case tc.existing || want >= 0:
					if got := readTestFile(t, path); got != "keep" {
						t.Errorf("init modified unrelated file %q", path)
					}
				default:
					if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("unexpected fixture file %q: %v", path, err)
					}
				}
			}
			if probeErr != nil && readTestFile(t, module) != "old module" {
				t.Error("failed init overwrote go.mod")
			}
		})
	}
}

// Find the file selected by opening the original link with the host OS.
// Restore a dangling fixture by removing only the file created through it.
func nativeInitTarget(t *testing.T, source string, paths []string, existing bool) (int, error) {
	t.Helper()
	if !existing {
		if err := os.WriteFile(source, []byte("probe"), 0o644); err != nil {
			return -1, err
		}
	}
	file, err := os.OpenFile(source, os.O_RDWR, 0)
	if err != nil {
		return -1, err
	}
	opened, err := file.Stat()
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	for i, path := range paths {
		if info, err := os.Stat(path); err == nil && os.SameFile(opened, info) {
			if !existing {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				writeCommandTestFile(t, paths[1-i], "keep")
			}
			return i, nil
		}
	}
	t.Fatal("native open did not select either fixture file")
	return -1, nil
}

func TestInitPrepareReportsStatFailure(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "ordinary-file")
	writeCommandTestFile(t, parent, "contents")
	f := initFile{name: "main.spx"}
	_, statErr := os.Stat(filepath.Join(parent, f.name))
	if errors.Is(statErr, os.ErrNotExist) {
		t.Skip("host does not report a distinct stat error for a non-directory parent")
	}
	var pathErr *os.PathError
	if !errors.As(statErr, &pathErr) {
		t.Fatalf("unexpected Stat result: %v", statErr)
	}
	if err := f.prepare(parent); !errors.Is(err, pathErr.Err) {
		t.Fatalf("prepare returned %v, want %v", err, pathErr.Err)
	}
}
