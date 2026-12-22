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
	"path/filepath"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/runtimecmd"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/tool"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/workflow"
	"github.com/goplus/spx/v4/internal/release"
)

type setupConfig struct {
	target           string
	mode             string
	assetDir         string
	publishedRuntime bool
	exportBundle     bool
}

func setupAssets(cfg setupConfig, runner shared.ScriptRunner) error {
	switch cfg.target {
	case "host", "full":
		if err := prepareRuntimeAssets(runner, cfg.assetDir, cfg.publishedRuntime); err != nil {
			return err
		}
		if cfg.target == "host" {
			return tool.InstallTools(tool.InstallConfig{}, runner)
		}
	case "web":
		if cfg.assetDir == "" && !cfg.exportBundle {
			return workflow.Install(workflow.InstallConfig{Mode: cfg.mode, WebOnly: true}, runner)
		}
	case "preview":
		return preparePreview(runner)
	default:
		return fmt.Errorf("unsupported setup target: %s", cfg.target)
	}
	return prepareWebAssets(cfg, runner)
}

func prepareRuntimeAssets(runner shared.ScriptRunner, assetDir string, publishedRuntime bool) error {
	// A same-run release directory contains the canonical runtime pack built by
	// build_runtime_pack.yml. Install that exact pack so every standalone
	// product consumes the bytes that will be published in runtime-v*.
	useLockedRuntimePack := assetDir != "" || publishedRuntime
	if err := engine.DownloadEngineAssets(engine.DownloadConfig{
		Runtime:          true,
		SkipRuntimePack:  !useLockedRuntimePack,
		AssetDir:         assetDir,
		SameRunArtifacts: assetDir != "",
	}, runner.RepoRootDir()); err != nil {
		return err
	}
	if useLockedRuntimePack {
		return nil
	}
	return ensureRuntimePack(runner)
}

func ensureRuntimePack(runner shared.ScriptRunner) error {
	binDir, err := shared.ResolveBinDir(runner.RepoRootDir())
	if err != nil {
		return err
	}
	version := release.DefaultRuntimeLock().RuntimeVersion
	packPath := filepath.Join(binDir, fmt.Sprintf("gdspxrt%s.pck", version))
	if !engine.ShouldRefreshPreparedAssets() && shared.FileExists(packPath) {
		return nil
	}
	return runtimecmd.ExportPack(runner)
}

func preparePreview(runner shared.ScriptRunner) error {
	root := runner.RepoRootDir()
	bin, err := shared.ResolveBinDir(root)
	if err != nil {
		return err
	}
	const mode = webmode.Normal
	web := spxpath.WebRuntimeDir(bin, release.DefaultRuntimeLock().RuntimeVersion, mode)
	if spxpath.CheckWebRuntime(web) != nil {
		if err := workflow.PrepareWebRuntime(mode, runner); err != nil {
			return err
		}
	}
	if spxpath.CheckRuntimeFiles(filepath.Join(bin, "ispx.wasm")) != nil {
		return tool.InstallWeb(root)
	}
	if spxpath.CheckRuntimeFiles(spxpath.BrowserFiles(filepath.Join(bin, "ispx"), mode)...) != nil {
		return tool.SyncBrowserFiles(root)
	}
	return nil
}

// Release setup always consumes the requested assets, independent of local build state.
func prepareWebAssets(cfg setupConfig, runner shared.ScriptRunner) error {
	if err := engine.PrepareWebAssets(runner.RepoRootDir(), cfg.mode, cfg.assetDir); err != nil {
		return err
	}
	if err := tool.InstallTools(tool.InstallConfig{Web: true, NoEmbedRuntime: cfg.target == "web"}, runner); err != nil {
		return err
	}
	if err := runtimecmd.ExportWebTemplate(cfg.mode, runner); err != nil {
		return err
	}
	if cfg.exportBundle {
		return runtimecmd.ExportWebBundle(cfg.mode, runner)
	}
	return nil
}
