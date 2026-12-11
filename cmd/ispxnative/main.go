//go:build !js || !wasm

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

package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	_ "unsafe"

	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/internal/base/fileutil"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/interpsession"
	"github.com/goplus/spx/v4/internal/spxdebug/probe"
	"github.com/goplus/spx/v4/pkg/ispx"
)

// pinnedProjectFiles preserves os.Root.FS's optional file operations.
type pinnedProjectFiles interface {
	fs.ReadDirFS
	fs.ReadFileFS
	fs.ReadLinkFS
	fs.StatFS
}

type directProjectFS struct {
	pinnedProjectFiles
	spxfs.NativeResourcePaths
}

var retainedProjectRoot struct {
	sync.Mutex
	root *os.Root
}

func main() {
	exitCode, err := run(os.Environ())
	if err != nil {
		fmt.Fprintf(os.Stderr, "ispxnative: %v\n", err)
		if exitCode == 0 {
			exitCode = 1
		}
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

func run(env []string) (int, error) {
	roots, err := interpsession.RootsFromEnv(env)
	if err != nil {
		return 1, err
	}
	if err := validateAssetIndex(roots.AssetDir); err != nil {
		return 1, err
	}
	configOverlay, err := loadPortableConfigOverlay(env, roots)
	if err != nil {
		return 1, err
	}
	if err := ispx.ConfigureFilesystemRoots(roots.ProjectDir, roots.AssetDir); err != nil {
		return 1, fmt.Errorf("configure filesystem roots: %w", err)
	}
	debugger, err := probe.Connect(env)
	if err != nil {
		return 1, fmt.Errorf("connect script debugger: %w", err)
	}
	if debugger == nil {
		return runProject(roots.ProjectDir, configOverlay)
	}
	code, err := runProject(roots.ProjectDir, configOverlay, ispx.WithScriptDebugger(debugger))
	// On success the engine keeps calling script callbacks after run returns.
	if err != nil || code != 0 {
		debugger.Close()
	}
	return code, err
}

func runProject(projectDir string, configOverlay *portableConfigOverlay, options ...ispx.InitOption) (int, error) {
	if err := ispx.Init(nil, options...); err != nil {
		return 1, fmt.Errorf("initialize interpreter: %w", err)
	}

	if err := buildPinnedProject(projectDir, configOverlay, ispx.BuildFS); err != nil {
		return 1, fmt.Errorf("build project: %w", err)
	}

	exitCode, err := ispx.Run()
	if err != nil {
		return exitCode, fmt.Errorf("interpreter exited with code %d: %w", exitCode, err)
	}
	return exitCode, nil
}

// buildPinnedProject keeps the root open for deferred resource loads.
func buildPinnedProject(projectDir string, configOverlay *portableConfigOverlay, build func(fs.FS) error) error {
	projectRoot, err := openPinnedProjectRoot(projectDir)
	if err != nil {
		return err
	}
	projectFS := projectRoot.FS()
	if configOverlay != nil {
		projectFS = newPortableConfigFS(projectFS, configOverlay)
	} else {
		projectFS = directProjectFS{pinnedProjectFiles: projectFS.(pinnedProjectFiles)}
	}
	if err := build(projectFS); err != nil {
		projectRoot.Close()
		return err
	}
	retainProjectRoot(projectRoot)
	return nil
}

func retainProjectRoot(root *os.Root) {
	retainedProjectRoot.Lock()
	previous := retainedProjectRoot.root
	retainedProjectRoot.root = root
	retainedProjectRoot.Unlock()
	if previous != nil {
		_ = previous.Close()
	}
}

func validateAssetIndex(assetDir string) error {
	found := false
	for _, name := range []string{coreproject.PackedIndexFile, "index.json"} {
		indexPath := filepath.Join(assetDir, name)
		exists, err := validateStableRegularFile(indexPath)
		if err != nil {
			return fmt.Errorf("validate asset index %q: %w", indexPath, err)
		}
		found = found || exists
	}
	if !found {
		return fmt.Errorf("validate asset index: neither %q nor %q exists", filepath.Join(assetDir, coreproject.PackedIndexFile), filepath.Join(assetDir, "index.json"))
	}
	return nil
}

func validateStableRegularFile(name string) (bool, error) {
	return validateStableFile(name, fileutil.StableReader{AllowMissing: true})
}

func validateStableFile(name string, reader fileutil.StableReader) (bool, error) {
	info, err := reader.Copy(name, io.Discard)
	if err == fileutil.ErrChangedOpening || err == fileutil.ErrChangedReading {
		return false, fmt.Errorf("changed while it was read")
	}
	return info != nil, err
}

func openPinnedProjectRoot(projectDir string) (*os.Root, error) {
	before, err := os.Lstat(projectDir)
	if err != nil {
		return nil, fmt.Errorf("inspect project root %q: %w", projectDir, err)
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.IsDir() {
		return nil, fmt.Errorf("project root %q must be a real directory", projectDir)
	}
	root, err := os.OpenRoot(projectDir)
	if err != nil {
		return nil, fmt.Errorf("open project root %q: %w", projectDir, err)
	}
	opened, statErr := root.Stat(".")
	after, lstatErr := os.Lstat(projectDir)
	if statErr != nil || lstatErr != nil || !opened.IsDir() || !os.SameFile(before, opened) || !os.SameFile(opened, after) {
		root.Close()
		return nil, fmt.Errorf("project root %q changed while opening", projectDir)
	}
	return root, nil
}
