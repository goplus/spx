// SPDX-License-Identifier: Apache-2.0

package command

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

func startEngineProcess(engine *exec.Cmd) error {
	// The bridge timeout and context cancellation can both request a stop.
	// Keep the first signal's result so we know whether the engine was still alive.
	cancel := engine.Cancel
	engine.Cancel = sync.OnceValue(func() error {
		err := cancel()
		// On Windows, Kill returns EINVAL after Wait releases the process handle.
		if runtime.GOOS == "windows" && err == syscall.EINVAL {
			return os.ErrProcessDone
		}
		return err
	})
	// Descendants may inherit stdout or stderr and outlive the engine.
	engine.WaitDelay = debugExitGrace
	return engine.Start()
}

func waitEngine(engine *exec.Cmd) error {
	err := engine.Wait()
	// The process exited successfully, but a descendant kept its output open.
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil
	}
	return err
}

// On Linux a debugger can attach to its descendants with ptrace_scope=1.
// A debug installation runs the game as a child of its own Delve helper.
func startDebugEngine(engine *exec.Cmd) (pid int, socket string, err error) {
	if runtime.GOOS == "linux" {
		cli, err := os.Executable()
		if err != nil {
			return 0, "", err
		}
		helper := filepath.Join(filepath.Dir(cli), "spxgodebug")
		if _, err := os.Stat(helper); err == nil {
			return startSupervisedEngine(engine, helper)
		} else if !errors.Is(err, os.ErrNotExist) {
			return 0, "", err
		}
	}
	if err := startEngineProcess(engine); err != nil {
		return 0, "", err
	}
	return engine.Process.Pid, "", nil
}

func startSupervisedEngine(engine *exec.Cmd, helper string) (pid int, socket string, err error) {
	// Keep the socket path short enough for sockaddr_un, including when
	// TMPDIR is a deeply nested project path. MkdirTemp creates it mode 0700.
	dir, err := os.MkdirTemp("/tmp", "spx-host-")
	if err != nil {
		return 0, "", err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	socket = filepath.Join(dir, "dap")
	r, w, err := os.Pipe()
	if err != nil {
		return 0, "", err
	}
	defer r.Close()
	engine.Args = append([]string{helper, "--supervise", socket}, engine.Args...)
	engine.Path = helper
	engine.ExtraFiles = []*os.File{w}
	engine.Cancel = func() error { return engine.Process.Signal(os.Interrupt) }
	err = startEngineProcess(engine)
	w.Close()
	if err != nil {
		return 0, "", err
	}

	// Only our helper can report the actual game PID over this inherited pipe.
	// Its child never receives the pipe. A missing or obsolete helper therefore
	// cannot accidentally turn the supervisor itself into the debugger target.
	r.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err = fmt.Fscanln(r, &pid); err != nil || pid <= 0 {
		_ = engine.Process.Kill()
		waitErr := engine.Wait()
		return 0, "", errors.Join(fmt.Errorf("start supervised SPX engine: invalid PID %d", pid), err, waitErr)
	}
	return pid, socket, nil
}
