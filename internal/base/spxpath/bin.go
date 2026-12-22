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

// Package spxpath defines the SPX installation layout.
package spxpath

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/goplus/spx/v4/internal/base/webmode"
)

// BinDir resolves the installation shared by a worktree's tools and runtimes.
// An override must stay stable when a child process changes working directory.
func BinDir(repoRoot, override string) (string, error) {
	if override != "" {
		if !filepath.IsAbs(override) {
			return "", fmt.Errorf("SPX_BIN must be an absolute path, got %q", override)
		}
		return filepath.Clean(override), nil
	}
	if repoRoot == "" {
		return "", errors.New("cannot locate SPX installation without a repository root")
	}
	return filepath.Abs(WorktreeBin(repoRoot))
}

// WorktreeBin is the default installation owned by this checkout.
func WorktreeBin(repoRoot string) string {
	return filepath.Join(repoRoot, ".spx", "bin")
}

// Executable resolves an installed host tool without searching PATH.
func Executable(binDir, name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(binDir, name)
}

// WebRuntimeDir names the files exported from the corresponding template.
func WebRuntimeDir(binDir, version, mode string) string {
	return filepath.Join(binDir, "gdspxrt"+version+"_web"+mode)
}

// CheckWebRuntime validates the engine files required by every Web mode.
func CheckWebRuntime(dir string) error {
	return CheckRuntimeFiles(
		filepath.Join(dir, "engine.html"),
		filepath.Join(dir, "engine.js"),
		filepath.Join(dir, "engine.wasm"),
		filepath.Join(dir, "engine.zip"),
	)
}

// BrowserFiles resolves the scripts and page used alongside ispx.wasm.
func BrowserFiles(dir, mode string) []string {
	files := webmode.InterpreterFiles(mode)
	for i, name := range files {
		files[i] = filepath.Join(dir, name)
	}
	return files
}

// CheckRuntimeFiles reports the first missing, empty or non-regular runtime file.
func CheckRuntimeFiles(files ...string) error {
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		if info.Size() == 0 {
			return fmt.Errorf("%s is empty", path)
		}
	}
	return nil
}
