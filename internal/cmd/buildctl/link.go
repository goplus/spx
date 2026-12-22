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
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

func runLink(args []string) error {
	if err := shared.ParseNoArgs("link", args, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	root, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}
	bin, err := shared.ResolveBinDir(root)
	if err != nil {
		return err
	}
	cli, err := spxlink.Executable(bin)
	if err != nil {
		return err
	}
	global, err := globalBinDir()
	if err != nil {
		return err
	}
	dst := spxpath.Executable(global, "spx")
	if err := installDispatcher(root, dst); err != nil {
		return err
	}
	registry, err := spxlink.Open()
	if err != nil {
		return err
	}
	if err := registry.Register(root, bin); err != nil {
		return err
	}
	fmt.Printf("Linked %s -> %s\n", dst, cli)
	if found, err := exec.LookPath("spx"); err != nil || filepath.Clean(found) != dst {
		fmt.Printf("Put %s first on PATH for this shell.\n", global)
	}
	return nil
}

// Never replace a standalone spx or an unrelated command in the user's bin.
func installDispatcher(root, dst string) error {
	if err := fileutil.CheckFileDestination(dst); err != nil {
		return err
	}
	if _, err := os.Stat(dst); err == nil {
		if !shared.IsDispatcher(dst) {
			return fmt.Errorf("%s already exists; move the existing command before running make link", dst)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".spx-link-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	next := filepath.Join(stage, filepath.Base(dst))
	if err := shared.RunStreamingCommand(root, "go", "build", "-trimpath", "-ldflags=-s -w", "-o", next, "./internal/cmd/spxlink"); err != nil {
		return err
	}
	return fileutil.ReplaceFile(next, dst)
}
