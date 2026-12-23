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

package tool

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

// Both installation and cleanup may replace ispx only if it contains SPX files.
func checkInterpreterDir(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a Web runtime directory at %q", dir)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	known := webmode.InterpreterFiles(webmode.Normal)
	names := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !slices.Contains(known, entry.Name()) {
			return fmt.Errorf("refusing to replace unrelated file %q", filepath.Join(dir, entry.Name()))
		}
		names[entry.Name()] = true
	}
	if len(entries) > 0 && !names["go.wasm.exec.js"] && !(names["game.js"] && names["runner.html"]) {
		return fmt.Errorf("unrecognized Web runtime directory %q", dir)
	}
	return nil
}

// InstallWeb builds the interpreter and installs its matching browser files.
func InstallWeb(root string) error {
	return installWeb(root, true)
}

// SyncBrowserFiles updates the loader and scripts without rebuilding ispx.wasm.
func SyncBrowserFiles(root string) error {
	return installWeb(root, false)
}

func installWeb(root string, buildWASM bool) error {
	bin, err := shared.ResolveBinDir(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(bin, "ispx")
	if err := checkInterpreterDir(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return err
	}
	return fileutil.ReplaceDir(dir, func(stage string) error {
		if err := stageBrowserFiles(root, stage); err != nil || !buildWASM {
			return err
		}
		return buildInterpreter(root, bin, stage)
	})
}

func buildInterpreter(root, bin, stage string) error {
	wasm := filepath.Join(bin, "ispx.wasm")
	for _, dst := range []string{wasm, wasm + ".br"} {
		if err := fileutil.CheckFileDestination(dst); err != nil {
			return err
		}
	}
	output := filepath.Join(stage, "ispx.wasm")
	cmd := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-ldflags=-s -w", "-o", output, "./cmd/ispx")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	if err := spxpath.CheckRuntimeFiles(output); err != nil {
		return err
	}
	// An old compressed interpreter would take precedence over the new one.
	if err := os.Remove(wasm + ".br"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return fileutil.ReplaceFile(output, wasm)
}

// BrowserSources returns the loader and scripts in webmode.InterpreterFiles order.
func BrowserSources(root string) ([]string, error) {
	// Resolve the loader with the same Go toolchain that builds the interpreter.
	goEnv := exec.Command("go", "env", "GOROOT")
	goEnv.Dir = root
	goRoot, err := goEnv.Output()
	if err != nil {
		return nil, fmt.Errorf("locate Go WASM loader: %w", err)
	}
	loader := filepath.Join(strings.TrimSpace(string(goRoot)), "lib", "wasm", "wasm_exec.js")
	files := spxpath.BrowserFiles(filepath.Join(root, "cmd", "ispx", "web"), webmode.Normal)
	for i, path := range files {
		if filepath.Base(path) == "go.wasm.exec.js" {
			files[i] = loader
		}
	}
	return files, spxpath.CheckRuntimeFiles(files...)
}

func stageBrowserFiles(root, stage string) error {
	files, err := BrowserSources(root)
	if err != nil {
		return err
	}
	for i, name := range webmode.InterpreterFiles(webmode.Normal) {
		if err := fileutil.CopyFile(files[i], filepath.Join(stage, name)); err != nil {
			return err
		}
	}
	return nil
}
