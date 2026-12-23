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

package engine

import (
	"cmp"
	"fmt"
	"runtime"
	"strings"

	"github.com/goplus/spx/v4/internal/base/webmode"
)

func DownloadEngineAssets(cfg DownloadConfig, repoRoot string) error {
	env, err := prepareEngineDownloadEnv(repoRoot, cfg.Platform, cfg.AssetDir, cfg.SameRunArtifacts)
	if err != nil {
		return err
	}

	if cfg.Runtime {
		if err := downloadHostRuntimeAssets(env); err != nil {
			return err
		}
		if cfg.SkipRuntimePack {
			return nil
		}
		if err := downloadRuntimePack(env); err != nil {
			return fmt.Errorf("download runtime asset bundle: %w", err)
		}
		return nil
	}

	return downloadPlatformAssets(env, cfg.Mode, false)
}

func PrepareHostEditorAsset(repoRoot, assetDir string) error {
	return prepareEditorAsset(repoRoot, "", assetDir)
}

// PrepareLinuxRuntimePackAssets installs the Linux/amd64 editor used by the
// release runtime pack workflow. Resource-only export does not need templates.
func PrepareLinuxRuntimePackAssets(repoRoot, assetDir string) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return fmt.Errorf("preparing Linux runtime packs requires linux/amd64, got %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if strings.TrimSpace(assetDir) == "" {
		return fmt.Errorf("preparing Linux runtime packs requires an engine asset directory")
	}

	return prepareEditorAsset(repoRoot, "linux", assetDir)
}

func prepareEditorAsset(repoRoot, platform, assetDir string) error {
	env, err := prepareEngineDownloadEnv(repoRoot, platform, assetDir, true)
	if err != nil {
		return err
	}
	return downloadPlatformAssets(env, "editor", true)
}

func downloadHostRuntimeAssets(env engineDownloadEnv) error {
	if err := downloadPlatformAssets(env, "", false); err != nil {
		return err
	}
	return downloadPlatformAssets(env, "editor", true)
}

func downloadPlatformAssets(env engineDownloadEnv, mode string, editor bool) error {
	switch env.platform {
	case "android":
		return downloadAndroidAssets(env)
	case "ios":
		return downloadIOSAssets(env)
	case "web":
		return downloadWebAssets(env, cmp.Or(mode, webmode.Normal))
	case "linux", "windows", "macos":
		return downloadDesktopAssets(env, editor)
	default:
		return fmt.Errorf("unsupported platform for engine download: %s", env.platform)
	}
}
