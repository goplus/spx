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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

func exportPackFromAssets(engineAssetDir string, runner shared.ScriptRunner) error {
	if engineAssetDir != "" {
		if err := engine.PrepareLinuxRuntimePackAssets(runner.RepoRootDir(), engineAssetDir); err != nil {
			return err
		}
	}
	return ExportPack(runner)
}

func ExportPack(runner shared.ScriptRunner) error {
	src := filepath.Join(runner.RepoRootDir(), "cmd", "spx", "template", "project", "runtime.gdextension.txt")
	if err := spxpath.CheckRuntimeFiles(src); err != nil {
		return err
	}
	return runExport(runner, "exportpack", func(buildDir, binDir string) error {
		return installRuntimePack(buildDir, binDir, src)
	})
}

func installRuntimePack(buildDir, binDir, extensionSrc string) error {
	exportedPack, err := findExportedPack(buildDir)
	if err != nil {
		return err
	}
	extension := filepath.Join(binDir, "runtime.gdextension")
	if err := fileutil.CopyFile(extensionSrc, extension); err != nil {
		return err
	}
	pack := filepath.Join(binDir, release.RuntimeTag+release.DefaultRuntimeLock().RuntimeVersion+".pck")
	if err := fileutil.CopyFile(exportedPack, pack); err != nil {
		return err
	}
	if err := fileutil.WriteNamedZip(filepath.Join(binDir, release.RuntimeAssetZipName), map[string]string{
		"gdspxrt.pck":         pack,
		"runtime.gdextension": extension,
	}); err != nil {
		return err
	}
	return writeLocalRuntimeManifestIfComplete(binDir)
}

func findExportedPack(buildDir string) (string, error) {
	pcPack := filepath.Join(buildDir, "pc", "gdexport.pck")
	if err := spxpath.CheckRuntimeFiles(pcPack); err != nil {
		return "", fmt.Errorf("check exported runtime pack: %w", err)
	}
	return pcPack, nil
}

// writeLocalRuntimeManifestIfComplete publishes source-mode metadata only
// after both local runtime files exist.
func writeLocalRuntimeManifestIfComplete(binDir string) error {
	lock := release.DefaultRuntimeLock()
	spec, err := release.HostRuntimeSpecFor(lock, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	enginePath := filepath.Join(binDir, spec.RuntimeName)
	if _, err := os.Lstat(enginePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspect local runtime Engine: %w", err)
	}
	packPath := filepath.Join(binDir, spec.PackName)
	manifest, err := release.NewLocalRuntimeManifest(lock, spec.GOOS, spec.GOARCH, enginePath, packPath)
	if err != nil {
		return err
	}
	manifestPath, err := release.LocalRuntimeManifestPath(binDir, lock, spec.GOOS, spec.GOARCH)
	if err != nil {
		return err
	}
	if err := release.PublishLocalRuntimeManifest(manifestPath, manifest, enginePath, packPath); err != nil {
		return err
	}
	fmt.Println("Local runtime manifest:", manifestPath)
	return nil
}
