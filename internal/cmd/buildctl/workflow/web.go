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

package workflow

import (
	"path/filepath"
	"slices"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/runtimecmd"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

// PrepareWebRuntime exports a local template, fetching only missing inputs.
func PrepareWebRuntime(mode string, runner shared.ScriptRunner) error {
	if err := engine.PrepareWebAssets(runner.RepoRootDir(), mode, ""); err != nil {
		return err
	}
	return runtimecmd.ExportWebTemplate(mode, runner)
}

// A source build and a local installation share one export per mode.
func (s *buildState) webChanged(mode string, rebuild bool) bool {
	version := release.DefaultRuntimeLock().RuntimeVersion
	dir := spxpath.WebRuntimeDir(s.bin, version, mode)
	name := filepath.Base(dir)
	signature := func() (string, error) {
		if err := spxpath.CheckWebRuntime(dir); err != nil {
			return "", err
		}
		spec, err := webmode.Lookup(mode)
		if err != nil {
			return "", err
		}
		// A complete runtime remains usable after removing the editor or ZIP.
		inputs := []string{spxpath.Executable(s.bin, "gdspx"+version), spec.TemplatePath(s.bin, version)}
		key := name + " inputs"
		if spxpath.CheckRuntimeFiles(inputs...) == nil {
			digest, err := hashFiles("", inputs)
			if err != nil {
				return "", err
			}
			s.signatures[key] = digest
		}
		resources, err := templateInputs(s.root)
		if err != nil {
			return "", err
		}
		// Brotli compression is an independent, optional post-processing step.
		files := slices.DeleteFunc(sources(dir, "engine.*"), func(path string) bool {
			return filepath.Ext(path) == ".br"
		})
		return hashFiles(resources+s.signatures[key], files)
	}
	// Adopt an existing export on first use, including a local build-web.
	if !s.force && !rebuild && s.signatures[name] == "" && spxpath.CheckWebRuntime(dir) == nil {
		s.pending = append(s.pending, buildStep{name, signature})
		return false
	}
	return s.track(name, rebuild, signature)
}
