/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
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

package engine

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

func TestParseEngineExecArgsCommand(t *testing.T) {
	cfg, err := parseEngineExecArgs([]string{"--lock-dir", "godot/.spx_build_lock", "--workdir", "godot", "--", "scons", "target=editor"})
	if err != nil {
		t.Fatalf("parseEngineExecArgs returned error: %v", err)
	}
	if cfg.lockDir != "godot/.spx_build_lock" {
		t.Fatalf("unexpected lock dir: %s", cfg.lockDir)
	}
	if cfg.workdir != "godot" {
		t.Fatalf("unexpected workdir: %s", cfg.workdir)
	}
	if len(cfg.command) != 2 || cfg.command[0] != "scons" || cfg.command[1] != "target=editor" {
		t.Fatalf("unexpected command: %#v", cfg.command)
	}
}

func TestParseEngineExecArgsScript(t *testing.T) {
	cfg, err := parseEngineExecArgs([]string{"--lock-dir", "godot/.spx_build_lock", "--script", "echo ok"})
	if err != nil {
		t.Fatalf("parseEngineExecArgs returned error: %v", err)
	}
	if cfg.script != "echo ok" {
		t.Fatalf("unexpected script: %s", cfg.script)
	}
	if len(cfg.command) != 0 {
		t.Fatalf("unexpected command: %#v", cfg.command)
	}
}

func TestEngineProcessTrackingUnsupportedPlatform(t *testing.T) {
	switch runtime.GOOS {
	case "js", "wasip1", "plan9":
	default:
		t.Skip("process tracking is supported on Unix and Windows")
	}
	t.Run("command", func(t *testing.T) {
		err := runTrackedEngineCommand(t.TempDir(), "child")
		if !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("runTrackedEngineCommand() = %v, want unsupported error", err)
		}
		if !strings.Contains(err.Error(), runtime.GOOS+"/"+runtime.GOARCH) {
			t.Fatalf("runTrackedEngineCommand() error lacks platform: %v", err)
		}
	})
	t.Run("preserves unknown PID lock", func(t *testing.T) {
		assertEngineBuildLockPreservedOnProbeError(t, 123456789, errors.ErrUnsupported)
	})
}

func TestDetectStaleEngineBuildLockInvalidPID(t *testing.T) {
	lockDir := filepath.Join(t.TempDir(), ".spx_build_lock")
	mustMkdirAll(t, lockDir)
	mustWriteFile(t, filepath.Join(lockDir, "pid"), []byte("invalid"))

	stale, message, err := detectStaleEngineBuildLock(lockDir)
	if err != nil {
		t.Fatalf("detectStaleEngineBuildLock returned error: %v", err)
	}
	if !stale {
		t.Fatal("expected invalid pid metadata lock to be stale")
	}
	if !strings.Contains(message, "invalid pid metadata") {
		t.Fatalf("unexpected stale lock message: %s", message)
	}
}

func TestDetectStaleEngineBuildLockMissingPIDAfterGracePeriod(t *testing.T) {
	lockDir := filepath.Join(t.TempDir(), ".spx_build_lock")
	mustMkdirAll(t, lockDir)
	oldTime := time.Now().Add(-10 * time.Second)
	if err := os.Chtimes(lockDir, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes lock dir: %v", err)
	}

	stale, message, err := detectStaleEngineBuildLock(lockDir)
	if err != nil {
		t.Fatalf("detectStaleEngineBuildLock returned error: %v", err)
	}
	if !stale {
		t.Fatal("expected missing pid metadata lock to be stale")
	}
	if !strings.Contains(message, "missing pid metadata") {
		t.Fatalf("unexpected stale lock message: %s", message)
	}
}

func TestDetectStaleEngineBuildLockMissingPIDWithinGracePeriod(t *testing.T) {
	lockDir := filepath.Join(t.TempDir(), ".spx_build_lock")
	mustMkdirAll(t, lockDir)
	freshTime := time.Now()
	if err := os.Chtimes(lockDir, freshTime, freshTime); err != nil {
		t.Fatal(err)
	}
	stale, message, err := detectStaleEngineBuildLock(lockDir)
	if time.Since(freshTime) >= 4*time.Second {
		t.Skip("scheduler delay consumed the fresh lock's grace period")
	}
	if err != nil || stale || message != "" {
		t.Fatalf("fresh lock = (%v, %q, %v), want non-stale with no message", stale, message, err)
	}
}

func TestDetectStaleEngineBuildLockProtectsLivePID(t *testing.T) {
	lockDir := filepath.Join(t.TempDir(), ".spx_build_lock")
	pidPath := filepath.Join(lockDir, "pid")
	pidData := fmt.Sprintf("  %d\n", os.Getpid())
	mustWriteFile(t, pidPath, []byte(pidData))
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(lockDir, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	stale, message, err := detectStaleEngineBuildLock(lockDir)
	if err != nil || stale || message != "" {
		t.Fatalf("live lock = (%v, %q, %v), want non-stale with no message", stale, message, err)
	}
	if data, err := os.ReadFile(pidPath); err != nil || string(data) != pidData {
		t.Fatalf("live lock metadata = %q (%v), want %q", data, err, pidData)
	}
}

func TestEngineBuildLockRecoversExitedPID(t *testing.T) {
	const helperPID = "SPX_BUILDCTL_EXITED_PID_HELPER"
	if path := os.Getenv(helperPID); path != "" {
		if err := os.WriteFile(path, fmt.Appendf(nil, "%d\n", os.Getpid()), 0o600); err != nil {
			t.Fatal(err)
		}
		// Keep the child's test summary out of the tracked command's output.
		os.Exit(0)
	}
	// Reap a real helper rather than assuming an arbitrary PID is unused.
	workdir := t.TempDir()
	env := shared.CurrentEnvMap()
	env[helperPID] = "child.pid"
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := runTrackedEngineCommandWithEnv(workdir, env, executable, "-test.run=^TestEngineBuildLockRecoversExitedPID$"); err != nil {
		t.Fatalf("run tracked helper: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(workdir, env[helperPID]))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 || pid == os.Getpid() {
		t.Fatalf("tracked helper PID = %q, %v", data, err)
	}
	lockDir := filepath.Join(t.TempDir(), ".spx_build_lock")
	mustWriteFile(t, filepath.Join(lockDir, "pid"), fmt.Appendf(nil, "%d\n", pid))
	stale, message, err := detectStaleEngineBuildLock(lockDir)
	if err != nil || !stale || !strings.Contains(message, fmt.Sprintf("pid %d is dead", pid)) {
		t.Fatalf("exited PID lock = (%v, %q, %v), want stale dead-PID message", stale, message, err)
	}
	t.Cleanup(func() { releaseEngineBuildLock(lockDir) })
	for i := 0; i < 2; i++ {
		if err := acquireEngineBuildLock(lockDir); err != nil {
			t.Fatalf("acquire lock (attempt %d): %v", i+1, err)
		}
		wantPID := fmt.Sprintf("%d\n", os.Getpid())
		if data, err := os.ReadFile(filepath.Join(lockDir, "pid")); err != nil || string(data) != wantPID {
			t.Fatalf("acquired lock metadata = %q (%v), want %q", data, err, wantPID)
		}
		releaseEngineBuildLock(lockDir)
		if _, err := os.Lstat(lockDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("released lock still exists: %v", err)
		}
	}
}

func TestEngineBuildLockReplacesSymlinkWithoutRemovingTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "preserved")
	pidData := fmt.Sprintf("%d\n", os.Getpid())
	mustWriteFile(t, filepath.Join(target, "pid"), []byte(pidData))
	mustWriteFile(t, filepath.Join(target, "artifact"), []byte("preserved artifact"))
	lockDir := filepath.Join(root, ".spx_build_lock")
	if err := os.Symlink(target, lockDir); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	stale, message, err := detectStaleEngineBuildLock(lockDir)
	if err != nil || !stale || !strings.Contains(message, "invalid build lock symlink") {
		t.Fatalf("symlink lock = (%v, %q, %v), want stale symlink message", stale, message, err)
	}
	if err := acquireEngineBuildLock(lockDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { releaseEngineBuildLock(lockDir) })
	if info, err := os.Lstat(lockDir); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("replacement lock is not a directory: %v (%v)", info, err)
	}
	releaseEngineBuildLock(lockDir)
	if _, err := os.Lstat(lockDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("released lock still exists: %v", err)
	}
	for name, want := range map[string]string{"pid": pidData, "artifact": "preserved artifact"} {
		if data, err := os.ReadFile(filepath.Join(target, name)); err != nil || string(data) != want {
			t.Fatalf("symlink target %s = %q (%v), want %q", name, data, err, want)
		}
	}
}

func TestLockedEngineScriptCommand(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	for _, tt := range []struct{ name, workdir string }{
		{"engine", "godot"},
		{"android-post", "godot/platform/android/java"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			workdir := filepath.Join(root, tt.workdir)
			mustMkdirAll(t, workdir)
			engineDir := filepath.Join(root, "godot")
			lockDir := filepath.Join(engineDir, ".spx_build_lock")
			env := shared.CurrentEnvMap()
			env["SPX_EXPECTED_DIR"] = workdir
			env["SPX_EXPECTED_LOCK"] = lockDir
			env["SPX_MARKER"] = "space ' quote $literal"
			run := func(name string, args ...string) error {
				return withEngineBuildLock(engineBuildLockDir(engineDir), func() error {
					return runTrackedEngineCommandWithEnv(workdir, env, name, args...)
				})
			}
			for _, exitCode := range []int{0, 23} {
				t.Run(fmt.Sprintf("exit-%d", exitCode), func(t *testing.T) {
					script := fmt.Sprintf(`[[ "$PWD" == "$SPX_EXPECTED_DIR" ]] || exit 90
[[ -d "$SPX_EXPECTED_LOCK" && -s "$SPX_EXPECTED_LOCK/pid" ]] || exit 91
printf '%%s' "$SPX_MARKER" > captured
exit %d`, exitCode)
					err := run("bash", "-lc", script)
					if exitCode == 0 {
						if err != nil {
							t.Fatal(err)
						}
					} else {
						var exitErr *exec.ExitError
						if !errors.As(err, &exitErr) || exitErr.ExitCode() != exitCode {
							t.Fatalf("command error = %v, want exit %d", err, exitCode)
						}
					}
					got, err := os.ReadFile(filepath.Join(workdir, "captured"))
					if err != nil || string(got) != env["SPX_MARKER"] {
						t.Fatalf("command environment = %q (%v)", got, err)
					}
					if _, err := os.Stat(lockDir); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("lock was not released: %v", err)
					}
				})
			}
			if err := run(filepath.Join(root, "missing-command")); err == nil {
				t.Fatal("missing command succeeded")
			}
			if _, err := os.Stat(lockDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("start failure retained lock: %v", err)
			}
		})
	}
}

func TestEngineExecEntryPoint(t *testing.T) {
	for _, args := range [][]string{nil, {"--lock-dir", "lock"}, {"--lock-dir", "lock", "--script", "true", "echo"}, {"--invalid"}} {
		if err := runEngineExec(args); err == nil {
			t.Fatalf("invalid execution arguments accepted: %q", args)
		}
	}
	t.Run("missing repository", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if err := runEngineExec([]string{"--lock-dir", "lock", "--", os.Args[0], "-test.run=^$"}); err == nil || !strings.Contains(err.Error(), "repository root") {
			t.Fatalf("repository error = %v", err)
		}
	})
	if runtime.GOOS == "windows" {
		t.Skip("POSIX command/script fixtures")
	}
	for _, mode := range []string{"default directory", "relative directory", "absolute directory", "script"} {
		t.Run(mode, func(t *testing.T) {
			root := isolateEngineEnvironment(t)
			t.Chdir(root)
			workdir := root
			args := []string{"exec", "--lock-dir", "lock"}
			switch mode {
			case "relative directory":
				workdir = filepath.Join(root, "work")
				args = append(args, "--workdir", "work")
			case "absolute directory":
				workdir = filepath.Join(root, "work")
				args = []string{"exec", "--lock-dir", filepath.Join(root, "lock"), "--workdir", workdir}
			}
			mustMkdirAll(t, workdir)
			script := "printf '%s' \"$PWD\" > result"
			if mode == "script" {
				args = append(args, "--script", script)
			} else {
				args = append(args, "--", "sh", "-c", script)
			}
			if err := Run(args); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(filepath.Join(workdir, "result")); err != nil || string(data) != workdir {
				t.Fatalf("working directory = %q, %v; want %q", data, err, workdir)
			}
			if _, err := os.Stat(filepath.Join(root, "lock")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("lock was not released: %v", err)
			}
		})
	}
}

func TestEngineLockFilesystemErrors(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing", "lock")
	called := false
	if err := withEngineBuildLock(missing, func() error { called = true; return nil }); !errors.Is(err, os.ErrNotExist) || called {
		t.Fatalf("missing parent error=%v, callback=%v", err, called)
	}
	stale, message, err := detectStaleEngineBuildLock(missing)
	if err != nil || stale || message != "" {
		t.Fatalf("missing lock=(%v,%q,%v)", stale, message, err)
	}
	blocker := filepath.Join(root, "file")
	mustWriteFile(t, blocker, nil)
	if _, _, err := detectStaleEngineBuildLock(filepath.Join(blocker, "lock")); err == nil {
		t.Fatal("invalid parent accepted")
	}
	lock := filepath.Join(root, "lock")
	mustMkdirAll(t, filepath.Join(lock, "pid"))
	if err := acquireEngineBuildLock(lock); err == nil {
		t.Fatal("unreadable PID metadata accepted")
	}
}

func TestEngineLockWaitsForActiveOwner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		lock := filepath.Join(t.TempDir(), "lock")
		mustWriteFile(t, filepath.Join(lock, "pid"), []byte(fmt.Sprint(os.Getpid())))
		defer releaseEngineBuildLock(lock)
		acquired := make(chan error, 1)
		go func() { acquired <- acquireEngineBuildLock(lock) }()
		synctest.Wait()
		select {
		case err := <-acquired:
			t.Fatalf("lock acquisition completed before owner released it: %v", err)
		default:
		}
		releaseEngineBuildLock(lock)
		if err := <-acquired; err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(filepath.Join(lock, "pid")); err != nil || strings.TrimSpace(string(data)) != fmt.Sprint(os.Getpid()) {
			t.Fatalf("acquired owner=%q,%v", data, err)
		}
	})
}

func assertEngineBuildLockPreservedOnProbeError(t *testing.T, pid int, wantErr error) {
	t.Helper()
	lockDir := filepath.Join(t.TempDir(), ".spx_build_lock")
	pidPath := filepath.Join(lockDir, "pid")
	pidData := fmt.Sprintf("%d\n", pid)
	mustWriteFile(t, pidPath, []byte(pidData))

	stale, message, err := detectStaleEngineBuildLock(lockDir)
	if !errors.Is(err, wantErr) || stale || message != "" {
		t.Fatalf("lock probe = (%v, %q, %v), want %v without reclaiming lock", stale, message, err, wantErr)
	}
	err = withEngineBuildLock(lockDir, func() error {
		t.Error("failed lock probe invoked the build callback")
		return nil
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("lock acquisition = %v, want %v", err, wantErr)
	}
	if data, err := os.ReadFile(pidPath); err != nil || string(data) != pidData {
		t.Fatalf("lock metadata = %q (%v), want unchanged %q", data, err, pidData)
	}
}
