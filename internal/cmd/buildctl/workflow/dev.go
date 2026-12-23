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

func buildDev(cfg BuildConfig, runner shared.ScriptRunner) error {
	root := runner.RepoRootDir()
	env, err := shared.ResolveBuildEnvironment(root, "")
	if err != nil {
		return err
	}
	engineKey, err := engineInputs(env)
	if err != nil {
		return err
	}
	resources, err := templateInputs(root)
	if err != nil {
		return err
	}
	state, err := loadBuildState(root, "dev", cfg.Force)
	if err != nil {
		return err
	}
	bin, names := state.bin, state.names
	manifest, err := release.LocalRuntimeManifestPath(bin, release.DefaultRuntimeLock(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	spec, err := webmode.Lookup(cfg.Mode)
	if err != nil {
		return err
	}
	linkMode := "profile"
	if cfg.WebLinkOptimize != nil {
		linkMode = fmt.Sprint(*cfg.WebLinkOptimize)
	}

	rebuildEditor := state.changed("editor", engineKey, false, spxpath.Executable(bin, "gdspx"+env.Version))
	rebuildDesktop := state.changed("desktop", engineKey, false, filepath.Join(bin, names.Engine))
	exportPack := state.changed("pack", resources, rebuildEditor || rebuildDesktop || !validRuntimeSnapshot(manifest),
		filepath.Join(bin, names.Pack), filepath.Join(bin, "runtime.gdextension"),
		filepath.Join(bin, release.RuntimeAssetZipName), manifest)
	rebuildWeb := state.changed("web engine "+cfg.Mode, engineKey+linkMode, false, spec.TemplatePath(bin, env.Version))
	exportWeb := state.webChanged(cfg.Mode, resources, rebuildEditor || rebuildWeb)
	tools, err := state.planTools(tool.InstallConfig{Web: true}, exportPack)
	if err != nil {
		return err
	}

	if rebuildEditor {
		if err := engine.BuildEngine(engine.BuildConfig{Target: "editor", TestModule: true}, root); err != nil {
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
	if err := state.install(tools, runner); err != nil {
		return err
	}
	if len(state.pending) != 0 {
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
