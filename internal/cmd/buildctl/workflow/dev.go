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

package workflow

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/runtimecmd"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/tool"
	"github.com/goplus/spx/v4/internal/release"
)

func (s *buildState) buildDev(cfg BuildConfig, runner shared.ScriptRunner) error {
	manifest, err := release.LocalRuntimeManifestPath(s.bin, release.DefaultRuntimeLock(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	spec, err := webmode.Lookup(cfg.Mode)
	if err != nil {
		return err
	}
	env, err := shared.ResolveBuildEnvironment(s.root, "")
	if err != nil {
		return err
	}
	engineKey, err := engineInputs(env)
	if err != nil {
		return err
	}
	resources, err := templateInputs(s.root)
	if err != nil {
		return err
	}
	linkMode := "profile"
	if cfg.WebLinkOptimize != nil {
		linkMode = fmt.Sprint(*cfg.WebLinkOptimize)
	}

	rebuildEditor := s.changed("editor", engineKey, false, spxpath.Executable(s.bin, "gdspx"+env.Version))
	rebuildDesktop := s.changed("desktop", engineKey, false, filepath.Join(s.bin, s.names.Engine))
	exportPack := s.changed("pack", resources, rebuildEditor || rebuildDesktop || !validRuntimeSnapshot(manifest),
		filepath.Join(s.bin, s.names.Pack), filepath.Join(s.bin, "runtime.gdextension"),
		filepath.Join(s.bin, release.RuntimeAssetZipName), manifest)
	rebuildWeb := s.changed("web engine "+cfg.Mode, engineKey+linkMode, false, spec.TemplatePath(s.bin, env.Version))
	exportWeb := s.webChanged(cfg.Mode, resources, rebuildEditor || rebuildWeb)
	tools, err := s.planTools(tool.InstallConfig{Web: true}, exportPack)
	if err != nil {
		return err
	}

	if rebuildEditor {
		if err := engine.BuildEngine(engine.BuildConfig{Target: "editor", TestModule: true}, s.root); err != nil {
			return err
		}
	}
	switch {
	case rebuildDesktop:
		err = buildHostRuntime(runner)
	case exportPack:
		err = runtimecmd.ExportPack(runner)
	}
	if err != nil {
		return err
	}
	switch {
	case rebuildWeb:
		err = buildWeb(cfg, runner)
	case exportWeb:
		err = runtimecmd.ExportWebTemplate(cfg.Mode, runner)
	}
	if err != nil {
		return err
	}
	if err := s.install(tools, runner); err != nil {
		return err
	}
	if len(s.pending) != 0 {
		fmt.Println("Build complete. Run a demo with: make run DEMO_INDEX=N")
	}
	return nil
}

func validRuntimeSnapshot(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	m, err := release.ParseLocalRuntimeManifest(data)
	return err == nil && m.VerifyFiles(filepath.Dir(path)) == nil
}
