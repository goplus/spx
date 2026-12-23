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

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/workflow"
)

func installGlobal(cfg workflow.InstallConfig, runner shared.CommandRunner) error {
	bin, err := globalBinDir()
	if err != nil {
		return err
	}
	// The install planner and its child processes share SPX_BIN.
	if old, ok := os.LookupEnv("SPX_BIN"); ok {
		defer os.Setenv("SPX_BIN", old)
	} else {
		defer os.Unsetenv("SPX_BIN")
	}
	if err := os.Setenv("SPX_BIN", bin); err != nil {
		return err
	}
	return workflow.Install(cfg, runner)
}

func installWorktree(cfg workflow.InstallConfig, runner shared.CommandRunner) error {
	root := runner.RepoRoot
	bin, err := shared.ResolveBinDir(root)
	if err != nil {
		return err
	}
	global, registerErr := globalBinDir()
	if registerErr == nil && samePath(bin, global) {
		return fmt.Errorf("%s is Go's global bin directory; choose a separate SPX_BIN or use make install-global", bin)
	}
	if err := workflow.Install(cfg, runner); err != nil {
		return err
	}

	// Even a cached install can repair a missing launcher or registration.
	if registerErr == nil {
		registerErr = registerWorktree(root, bin, global)
	}
	if registerErr != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not register this worktree: %v\nUse %s directly or retry make install.\n", registerErr, spxpath.Executable(bin, "spx"))
	}
	return nil
}

func samePath(a, b string) bool {
	if a == b {
		return true
	}
	first, err := os.Stat(a)
	if err != nil {
		return false
	}
	second, err := os.Stat(b)
	return err == nil && os.SameFile(first, second)
}

func registerWorktree(root, bin, global string) error {
	registry, err := spxlink.Open()
	if err != nil {
		return err
	}
	dst := spxpath.Executable(global, "spx")
	if err := ensureDispatcher(root, dst); err != nil {
		return err
	}
	if err := registry.Register(root, bin); err != nil {
		return err
	}
	if found, err := exec.LookPath("spx"); err != nil || !samePath(found, dst) {
		fmt.Printf("Put %s first on PATH to use the shared spx launcher.\n", global)
	}
	return nil
}

// A different worktree may publish a launcher while this one is building.
func ensureDispatcher(root, dst string) error {
	if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) {
		if err := createDispatcher(root, dst); !errors.Is(err, os.ErrExist) {
			return err
		}
	} else if err != nil {
		return err
	}
	if !shared.IsDispatcher(dst) {
		return fmt.Errorf("keeping existing command %s", dst)
	}
	return nil
}

func createDispatcher(root, dst string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".spx-launcher-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	next := filepath.Join(stage, filepath.Base(dst))
	if err := shared.RunStreamingCommand(root, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", next, "./internal/cmd/spxlink"); err != nil {
		return err
	}
	// Publish the complete binary without replacing any existing command.
	return os.Link(next, dst)
}
