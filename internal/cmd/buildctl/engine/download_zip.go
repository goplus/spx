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
	"fmt"
	"os"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/runtimebundle"
)

const maxEngineArchiveEntrySize int64 = 2 << 30

type binaryInstall struct {
	assetName string
	dst       string
}

func downloadBinariesFromZip(env engineDownloadEnv, zipName string, installs ...binaryInstall) error {
	return withExtractedEngineArchive(env, zipName, func(extractDir string) error {
		return installEngineBinaries(extractDir, "engine archive "+zipName, installs)
	})
}

func installEngineBinaries(extractDir, description string, installs []binaryInstall) error {
	for _, install := range installs {
		info, err := os.Stat(filepath.Join(extractDir, install.assetName))
		if err != nil {
			return fmt.Errorf("%s is missing %s: %w", description, install.assetName, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("engine archive entry %s is not a regular file", install.assetName)
		}
		// A blocked later destination must not leave an earlier binary updated.
		if dst, err := os.Lstat(install.dst); err == nil {
			if dst.IsDir() {
				return fmt.Errorf("engine asset destination %q is a directory", install.dst)
			}
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	for _, install := range installs {
		if err := copyEngineAssetAtomically(filepath.Join(extractDir, install.assetName), install.dst, nil); err != nil {
			return err
		}
	}
	return nil
}

// Keep extracted files private to this install, even when the archive is shared.
func withExtractedEngineArchive(env engineDownloadEnv, zipName string, install func(string) error) error {
	if err := os.MkdirAll(env.workDir, 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(env.workDir, "engine-zip-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	contents := filepath.Join(work, "contents")
	if err := env.extractArchive(zipName, contents); err != nil {
		return err
	}
	return install(contents)
}

func (env engineDownloadEnv) extractArchive(name, dst string) error {
	if env.assetCacheDir != "" {
		return env.withCachedAsset(name, func(file *runtimebundle.AcquiredFile, size int64) error {
			_, err := runtimebundle.ExtractZipReader(file, size, dst, engineZipOptions())
			return err
		})
	}

	archive := filepath.Join(filepath.Dir(dst), "download")
	if err := fetchEngineAsset(env, name, archive); err != nil {
		return err
	}
	return extractZip(archive, dst)
}

func extractZip(srcZip, dstDir string) error {
	_, err := runtimebundle.ExtractZip(srcZip, dstDir, engineZipOptions())
	return err
}

func engineZipOptions() runtimebundle.VerifyOptions {
	return runtimebundle.VerifyOptions{Limits: runtimebundle.Limits{MaxEntrySize: maxEngineArchiveEntrySize}}
}
