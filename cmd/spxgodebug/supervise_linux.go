// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"
)

// Delve must be an ancestor of the engine under ptrace_scope=1. Give the
// engine a separate immediate parent for wait(2): Delve's wait4 events and
// os/exec must not consume each other's child exit status.
func supervise(args []string) (int, error) {
	if len(args) < 2 {
		return 2, errors.New("usage: spxgodebug --supervise <socket> <engine> [args...]")
	}
	report := os.NewFile(3, "engine status")
	defer report.Close()
	syscall.CloseOnExec(3)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	// Pdeathsig follows the OS thread that created each child.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if args[0] == "--wait" {
		return runEngine(ctx, report, args[1:])
	}
	ln, err := net.Listen("unix", args[0])
	if err != nil {
		return 1, err
	}
	defer ln.Close()
	r, w, err := os.Pipe()
	if err != nil {
		return 1, err
	}
	defer r.Close()
	// Use our own executable regardless of PATH or the project's working dir.
	waiter := supervisedCommand(ctx, "/proc/self/exe", append([]string{"--supervise", "--wait"}, args[1:]...)...)
	waiter.ExtraFiles = []*os.File{w}
	// Let the waiter reap the engine before it exits on session cancellation.
	waiter.Cancel = func() error { return waiter.Process.Signal(syscall.SIGTERM) }
	waiter.WaitDelay = 2 * time.Second
	err = waiter.Start()
	w.Close()
	if err != nil {
		return 1, err
	}
	defer waiter.Wait()
	status := bufio.NewReader(r)
	var pid int
	if _, err := fmt.Fscanln(status, &pid); err != nil {
		return 1, fmt.Errorf("get engine PID: %w", err)
	}
	if _, err := fmt.Fprintln(report, pid); err != nil {
		cancel()
		return 1, err
	}
	report.Close()
	go acceptHostDebugger(ln, pid)
	var code int
	if _, err := fmt.Fscanln(status, &code); err != nil {
		return 1, fmt.Errorf("get engine exit status: %w", err)
	}
	return code, nil
}

func acceptHostDebugger(ln net.Listener, pid int) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		if err := serve(pid, conn); err != nil {
			fmt.Fprintln(os.Stderr, "spxgodebug:", err)
		}
		conn.Close()
	}
}

func supervisedCommand(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	return cmd
}

func runEngine(ctx context.Context, report io.Writer, args []string) (int, error) {
	cmd := supervisedCommand(ctx, args[0], args[1:]...)
	if err := cmd.Start(); err != nil {
		return 1, err
	}
	if _, err := fmt.Fprintln(report, cmd.Process.Pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return 1, err
	}
	code := 0
	if err := cmd.Wait(); err != nil {
		var exited *exec.ExitError
		if !errors.As(err, &exited) {
			return 1, err
		}
		code = exited.ExitCode()
		if status, ok := exited.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			code = 128 + int(status.Signal())
		}
	}
	// Send the real status before this waiter exits, even when Delve is
	// handling a final trace event. Its own wait4 can also observe the waiter.
	_, err := fmt.Fprintln(report, code)
	return code, err
}
