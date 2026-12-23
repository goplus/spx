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
	"os"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/tool"
)

type InstallConfig struct {
	Mode           string
	WebOnly, Force bool
}

// Install reuses local runtime assets without inspecting Godot sources.
func Install(cfg InstallConfig, runner shared.ScriptRunner) error {
	s, err := loadBuildState(runner.RepoRootDir(), "install", cfg.Force)
	if err != nil {
		return err
	}
	// Web setup must neither fetch desktop assets nor strip an existing runtime.
	tools := tool.InstallConfig{Web: cfg.Mode != ""}
	if cfg.WebOnly {
		tools.NoEmbedRuntime = spxpath.CheckRuntimeFiles(s.desktopFiles()...) != nil
	}
	// Validate tool inputs before downloading or exporting assets.
	plan, err := s.planTools(tools, false)
	if err != nil {
		return err
	}
	if cfg.Mode != "" {
		resources, err := templateInputs(s.root)
		if err != nil {
			return err
		}
		if s.webChanged(cfg.Mode, resources, engine.ShouldRefreshPreparedAssets()) {
			if err := PrepareWebRuntime(cfg.Mode, runner); err != nil {
				return err
			}
		}
	}
	return s.install(plan, runner)
}

func (s *buildState) desktopFiles() []string {
	return []string{filepath.Join(s.bin, s.names.Engine), filepath.Join(s.bin, s.names.Pack)}
}

type toolPlan struct {
	cfg              tool.InstallConfig
	cli, syncBrowser bool
}

func (s *buildState) planTools(cfg tool.InstallConfig, runtimeChanged bool) (toolPlan, error) {
	plan := toolPlan{cfg: cfg}
	bridge, err := goInputs(s.root, "./cmd/ispxnative", "cmd/ispxnative/build.sh", "cmd/internal/macos_go_toolchain.sh")
	if err != nil {
		return plan, err
	}
	cli, err := goInputs(s.root, "./cmd/spx", "cmd/spx/install.sh", "cmd/internal/macos_go_toolchain.sh", ".github/cmd/runtime-manifest/*.go")
	if err != nil {
		return plan, err
	}
	buildBridge := s.changed("native bridge", bridge, false, filepath.Join(s.bin, s.names.Bridge))
	plan.cfg.ReuseBridge = !buildBridge
	outputs := []string{spxpath.Executable(s.bin, "spx")}
	embed := !cfg.NoEmbedRuntime && embedRuntime()
	if embed {
		// The installer may supply a missing runtime on the first run. Capture
		// exactly the installed files after a successful build, including local builds.
		outputs = append(outputs, s.desktopFiles()...)
	}
	plan.cli = s.changed("spx", cli, buildBridge || embed && runtimeChanged, outputs...)
	if !cfg.Web {
		return plan, nil
	}

	wasm, err := goInputs(s.root, "./cmd/ispx", "internal/cmd/buildctl/tool/web.go")
	if err != nil {
		return plan, err
	}
	files, err := tool.BrowserSources(s.root)
	if err != nil {
		return plan, err
	}
	browser, err := hashFiles("", files)
	if err != nil {
		return plan, err
	}
	// Both WASM installation paths already stage the browser files.
	plan.cfg.Web = s.changed("ispx.wasm", wasm, false, filepath.Join(s.bin, "ispx.wasm"))
	scripts := spxpath.BrowserFiles(filepath.Join(s.bin, "ispx"), webmode.Normal)
	plan.syncBrowser = s.changed("browser files", browser, plan.cfg.Web, scripts...) && !plan.cfg.Web
	return plan, nil
}

func (s *buildState) install(p toolPlan, runner shared.ScriptRunner) error {
	if p.cli {
		if err := tool.InstallTools(p.cfg, runner); err != nil {
			return err
		}
	} else if p.cfg.Web {
		if err := tool.InstallWeb(s.root); err != nil {
			return err
		}
	}
	if p.syncBrowser {
		if err := tool.SyncBrowserFiles(s.root); err != nil {
			return err
		}
	}
	return s.save()
}

// Keep the default and accepted values aligned with cmd/spx/install.sh.
func embedRuntime() bool {
	switch os.Getenv("SPX_EMBED_RUNTIME") {
	case "", "1", "true", "TRUE", "yes", "YES", "on", "ON":
		return true
	}
	return false
}
