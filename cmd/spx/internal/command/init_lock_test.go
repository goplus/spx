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
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func setInitTestCache(t *testing.T, root string) string {
	t.Helper()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	t.Setenv("LocalAppData", filepath.Join(root, "cache"))
	dir, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func setInitTestTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, dir)
	}
	actual, err := os.Stat(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(actual, want) {
		t.Skip("system temp directory cannot be overridden for this test")
	}
	return dir
}

func TestInitWithUnavailableRuntimeCache(t *testing.T) {
	setInitTestTemp(t)
	for _, kind := range []string{"symlink", "blocked", "read-only"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			cache := setInitTestCache(t, filepath.Join(root, "home"))
			if err := os.MkdirAll(filepath.Dir(cache), 0o700); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "symlink":
				if err := os.Symlink(t.TempDir(), cache); err != nil {
					t.Skipf("cannot create symlink: %v", err)
				}
			case "blocked":
				if err := os.WriteFile(cache, []byte("file"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "read-only":
				if runtime.GOOS == "windows" || os.Geteuid() == 0 {
					t.Skip("requires POSIX mode enforcement")
				}
				if err := os.Mkdir(cache, 0o555); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(cache, 0o700) })
			}
			path := filepath.Join(root, "game")
			cmd := &CmdTool{Args: ExtraArgs{Path: path}, GoModTemplate: "module test"}
			if err := cmd.Init(); err != nil {
				t.Fatal(err)
			}
			if got := readTestFile(t, filepath.Join(path, "go.mod")); got != cmd.GoModTemplate {
				t.Fatalf("go.mod = %q", got)
			}
		})
	}
}

func TestInitLockFailurePreservesProject(t *testing.T) {
	for _, kind := range []string{"missing", "file", "read-only"} {
		t.Run(kind, func(t *testing.T) {
			project := t.TempDir()
			main := filepath.Join(project, "main.spx")
			writeCommandTestFile(t, main, "original source")
			temp := setInitTestTemp(t)
			var want error
			switch kind {
			case "missing", "file":
				if err := os.Remove(temp); err != nil {
					t.Fatal(err)
				}
				if kind == "file" {
					writeCommandTestFile(t, temp, "not a directory")
					if runtime.GOOS != "windows" {
						want = syscall.ENOTDIR
					}
				} else {
					want = os.ErrNotExist
					if runtime.GOOS != "windows" {
						// A temp directory can also disappear after EvalSymlinks.
						if _, err := initLockDir(temp); !errors.Is(err, want) {
							t.Fatalf("initLockDir for missing temp = %v", err)
						}
					}
				}
			case "read-only":
				if runtime.GOOS == "windows" || os.Geteuid() == 0 {
					t.Skip("requires POSIX mode enforcement")
				}
				if err := os.Chmod(temp, 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(temp, 0o700) })
				want = os.ErrPermission
			}
			cmd := &CmdTool{Args: ExtraArgs{Path: project}}
			err := cmd.Init()
			if err == nil || !strings.HasPrefix(err.Error(), "lock project initialization: ") || errors.Unwrap(err) == nil {
				t.Fatalf("Init returned %v, want a wrapped lock error", err)
			}
			if want != nil && !errors.Is(err, want) {
				t.Fatalf("Init returned %v, want %v", err, want)
			}
			entries, err := os.ReadDir(project)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Name() != "main.spx" || readTestFile(t, main) != "original source" {
				t.Fatalf("failed lock changed project: %v", entries)
			}
		})
	}
}

func TestInitLockAcrossRuntimeCaches(t *testing.T) {
	const child = "SPX_TEST_INIT_LOCK_CHILD"
	if os.Getenv(child) == "1" {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		lease, err := acquireInitLock(ctx)
		if err == nil {
			lease.Close()
			t.Fatal("second process acquired the held init lock")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("acquire contender: %v", err)
		}
		return
	}
	setInitTestTemp(t)
	setInitTestCache(t, t.TempDir())
	lease, err := acquireInitLock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	setInitTestCache(t, t.TempDir())
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestInitLockAcrossRuntimeCaches$")
	cmd.Env = append(os.Environ(), child+"=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("competing init: %v\n%s", err, out)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := acquireInitLock(t.Context())
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	next.Close()
}

func TestInitLockUsesPrivateDirectory(t *testing.T) {
	temp := setInitTestTemp(t)
	lease, err := acquireInitLock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Close(); err != nil {
		t.Fatal(err)
	}
	id := strconv.Itoa(os.Geteuid())
	if runtime.GOOS == "windows" {
		u, err := user.Current()
		if err != nil {
			t.Fatal(err)
		}
		id = u.Uid
	}
	dir := filepath.Join(temp, "spx-init-"+id)
	if _, err := os.Stat(filepath.Join(dir, "scaffold.lock")); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		t.Run("public lock directory", func(t *testing.T) {
			if err := os.Chmod(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) })
			if lease, err := acquireInitLock(t.Context()); err == nil {
				lease.Close()
				t.Fatal("accepted publicly accessible lock directory")
			}
		})
		t.Run("shared temp directory", func(t *testing.T) {
			if err := os.Chmod(temp, 0o777); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(temp, 0o700) })
			if lease, err := acquireInitLock(t.Context()); err == nil {
				lease.Close()
				t.Fatal("accepted mutable lock parent in a shared temp directory")
			}
			if err := os.Chmod(temp, os.ModeSticky|0o777); err != nil {
				t.Fatal(err)
			}
			lease, err := acquireInitLock(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			lease.Close()
		})
	}
	t.Run("symlink", func(t *testing.T) {
		original := dir + "-original"
		if err := os.Rename(dir, original); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(original, dir); err != nil {
			t.Skipf("cannot create symlink: %v", err)
		}
		if lease, err := acquireInitLock(t.Context()); err == nil {
			lease.Close()
			t.Fatal("accepted symlink lock directory")
		}
	})
}
