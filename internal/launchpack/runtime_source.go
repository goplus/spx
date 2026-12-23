/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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

package launchpack

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/release"
)

func acquireSourceRuntime(ctx context.Context, root string, env []string, cacheRoot string, lock release.RuntimeLock, spec release.HostRuntimeSpec, publishedErr error) (Assets, error) {
	if err := ctx.Err(); err != nil {
		return Assets{}, err
	}
	local, err := resolveSourceRuntime(root, env, lock, spec)
	if err != nil {
		return Assets{}, sourceRuntimeError(root, publishedErr, err)
	}
	assets, err := materializeLocalRuntime(ctx, cacheRoot, lock, spec, local)
	if err != nil {
		return Assets{}, sourceRuntimeError(root, publishedErr, err)
	}
	return assets, nil
}

func resolveSourceRuntime(root string, env []string, lock release.RuntimeLock, spec release.HostRuntimeSpec) (localRuntimeSource, error) {
	if root == "" {
		return localRuntimeSource{}, errors.New("SPX source root is unavailable")
	}
	if !isCleanAbsolutePath(root) {
		return localRuntimeSource{}, fmt.Errorf("SPX source root must be absolute and clean: %q", root)
	}
	override, _, err := lookupRuntimeEnv(env, "SPX_BIN")
	if err != nil {
		return localRuntimeSource{}, err
	}
	binDir, err := spxpath.BinDir(root, override)
	if err != nil {
		return localRuntimeSource{}, err
	}
	path, err := release.LocalRuntimeManifestPath(binDir, lock, spec.GOOS, spec.GOARCH)
	if err != nil {
		return localRuntimeSource{}, err
	}
	if local, found, err := readLocalRuntimeManifest(path, lock, spec, false); err != nil || found {
		return local, err
	}

	// The selected source graph supplies the bridge. Take the Engine and PCK
	// together from this installation when no verified snapshot is available.
	enginePath, packPath := filepath.Join(binDir, spec.RuntimeName), filepath.Join(binDir, spec.PackName)
	manifest, err := release.NewLocalRuntimeManifest(lock, spec.GOOS, spec.GOARCH, enginePath, packPath)
	if err != nil {
		return localRuntimeSource{}, fmt.Errorf("inspect %s: %w", binDir, err)
	}
	data, err := manifest.JSON()
	if err != nil {
		return localRuntimeSource{}, err
	}
	return localRuntimeSource{manifest: manifest, bytes: data, enginePath: enginePath, packPath: packPath}, nil
}

func sourceRuntimeError(root string, publishedErr, localErr error) error {
	hint := "run make dev in the SPX source checkout"
	if root != "" {
		hint = "run make dev in " + root
	}
	return fmt.Errorf("launchpack: published runtime unavailable: %w; local runtime unavailable: %w; %s", publishedErr, localErr, hint)
}
