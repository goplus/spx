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
	editor, template, err := webInputs(repoRoot, mode, assetDir)
	if err != nil {
		return err
	}
	if editor {
		if err := PrepareHostEditorAsset(repoRoot, assetDir); err != nil {
			return err
		}
	}
	if template {
		return DownloadEngineAssets(DownloadConfig{Platform: "web", Mode: mode, AssetDir: assetDir, SameRunArtifacts: assetDir != ""}, repoRoot)
	}
	return nil
}

func webInputs(repoRoot, mode, assetDir string) (editor, template bool, err error) {
	spec, err := webmode.Lookup(mode)
	if err != nil {
		return false, false, err
	}
	bin, err := shared.ResolveBinDir(repoRoot)
	if err != nil {
		return false, false, err
	}
	version := release.DefaultRuntimeLock().RuntimeVersion
	editor = shouldDownloadPreparedAsset(spxpath.Executable(bin, "gdspx"+version))
	template = assetDir != "" || needWebTemplate(spec.TemplatePath(bin, version))
	return editor, template, nil
}

func needWebTemplate(path string) bool {
	if shouldDownloadPreparedAsset(path) {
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
	cachedZip := spec.TemplatePath(env.binDir, env.version)
	if env.assetDir == "" && !needWebTemplate(cachedZip) {
		return nil
	}
	return fetchEngineAsset(env, spec.ReleaseTemplate, cachedZip)
}
