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

package runtimecmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

func ExportWebTemplate(mode string, runner shared.ScriptRunner) error {
	if err := webmode.Validate(mode); err != nil {
		return err
	}
	publish := func(buildDir, binDir string) error {
		dst := spxpath.WebRuntimeDir(binDir, release.DefaultRuntimeLock().RuntimeVersion, mode)
		return installWebTemplate(filepath.Join(buildDir, "webi"), dst, mode)
	}
	return runExport(runner, "exporttemplateweb", publish, "--mode="+mode)
}

func installWebTemplate(src, dst, mode string) error {
	return fileutil.ReplaceDir(dst, func(next string) error {
		if err := fileutil.CopyDir(src, next); err != nil {
			return err
		}
		return prepareWebTemplate(next, mode)
	})
}

func prepareWebTemplate(dir, mode string) error {
	if err := os.Rename(filepath.Join(dir, "engine.pck"), filepath.Join(dir, "engine.zip")); err != nil {
		return err
	}

	if err := spxpath.CheckWebRuntime(dir); err != nil {
		return err
	}
	script := filepath.Join(dir, "engine.js")
	content, err := os.ReadFile(script)
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("var EnginePackMode = '%s';\n", mode)
	return os.WriteFile(script, append([]byte(prefix), content...), 0o644)
}

// ExportWebBundle packages an already prepared interpreter and template.
func ExportWebBundle(mode string, runner shared.ScriptRunner) error {
	spec, err := webmode.Lookup(mode)
	if err != nil {
		return err
	}
	return runExport(runner, spec.ExportCommand, func(buildDir, _ string) error {
		return fileutil.ZipDirectory(filepath.Join(buildDir, "web"), filepath.Join(runner.RepoRootDir(), spec.ExportZip))
	})
}
