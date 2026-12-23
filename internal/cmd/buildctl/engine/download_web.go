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
	"archive/zip"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

// PrepareWebAssets only resolves published assets when a local export input
// is missing. A source-built editor and template work offline.
func PrepareWebAssets(repoRoot, mode, assetDir string) error {
	spec, err := webmode.Lookup(mode)
	if err != nil {
		return err
	}
	bin, err := shared.ResolveBinDir(repoRoot)
	if err != nil {
		return err
	}
	version := release.DefaultRuntimeLock().RuntimeVersion
	template := spec.TemplatePath(bin, version)
	needEditor := shouldDownloadPreparedAsset(spxpath.Executable(bin, "gdspx"+version))
	needTemplate := shouldDownloadWebTemplate(template, assetDir)
	if !needEditor && !needTemplate {
		return nil
	}

	// Both inputs share one manifest and the worktree's Web installation.
	env, err := prepareEngineDownloadEnv(repoRoot, "web", assetDir, true)
	if err != nil {
		return err
	}
	if needEditor {
		env.platform, err = shared.HostPlatform()
		if err != nil {
			return err
		}
		if err := downloadDesktopAssets(env, true); err != nil {
			return err
		}
	}
	if needTemplate {
		return fetchEngineAsset(env, spec.ReleaseTemplate, template)
	}
	return nil
}

func shouldDownloadWebTemplate(path, assetDir string) bool {
	if assetDir != "" || shouldDownloadPreparedAsset(path) {
		return true
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		return true
	}
	defer z.Close()
	return len(z.File) == 0
}

func downloadWebAssets(env engineDownloadEnv, mode string) error {
	spec, err := webmode.Lookup(mode)
	if err != nil {
		return err
	}
	template := spec.TemplatePath(env.binDir, env.version)
	if !shouldDownloadWebTemplate(template, env.assetDir) {
		return nil
	}
	return fetchEngineAsset(env, spec.ReleaseTemplate, template)
}
