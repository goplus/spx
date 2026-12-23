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
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goplus/spx/v4/internal/release"
	"github.com/goplus/spx/v4/internal/runtimebundle"
)

const (
	runtimeOfflineEnv       = "SPX_RUNTIME_OFFLINE"
	runtimeLocalManifestEnv = "SPX_RUNTIME_LOCAL_MANIFEST"
	runtimeAssetDirEnv      = "SPX_RUNTIME_ASSET_DIR"
	runtimeCacheEnv         = "SPX_RUNTIME_CACHE"
	maxRuntimeManifestSize  = 16 << 20
)

type runtimeAssetDependencies struct {
	fetch     runtimebundle.FetchFunc
	cacheRoot func() string
}

type runtimeAssetSource struct {
	manifest       release.RuntimeManifest
	manifestSHA256 string
	manifestDir    string
	fetch          runtimebundle.FetchFunc
}

type localRuntimeSource struct {
	manifest   release.LocalRuntimeManifest
	bytes      []byte
	enginePath string
	packPath   string
}

func defaultRuntimeAssetDependencies() runtimeAssetDependencies {
	return runtimeAssetDependencies{
		fetch:     fetchRuntimeURL,
		cacheRoot: runtimebundle.DefaultCacheRoot,
	}
}

func acquireRuntimeAssetsWith(ctx context.Context, cfg Config, lock release.RuntimeLock, dependencies runtimeAssetDependencies) (Assets, error) {
	if ctx == nil {
		return Assets{}, errors.New("launchpack: nil context")
	}
	if err := ctx.Err(); err != nil {
		return Assets{}, err
	}
	if dependencies.fetch == nil || dependencies.cacheRoot == nil {
		return Assets{}, errors.New("launchpack: incomplete runtime acquisition dependencies")
	}
	env := cfg.runtimeEnvironment()
	spec, err := release.HostRuntimeSpecFor(lock, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return Assets{}, err
	}
	cacheRoot, err := resolveRuntimePath(env, runtimeCacheEnv, cfg.RuntimeCacheRoot, dependencies.cacheRoot)
	if err != nil {
		return Assets{}, err
	}
	offline, err := runtimeOffline(env)
	if err != nil {
		return Assets{}, err
	}
	offline = offline || cfg.RuntimeOffline

	// Read source settings in priority order so an unused fallback cannot
	// invalidate an explicitly selected runtime.
	manifestPath, err := resolveRuntimePath(env, runtimeLocalManifestEnv, cfg.RuntimeManifestPath, nil)
	if err != nil {
		return Assets{}, err
	}
	if manifestPath != "" {
		local, _, err := readLocalRuntimeManifest(manifestPath, lock, spec, true)
		if err != nil {
			return Assets{}, err
		}
		return materializeLocalRuntime(ctx, cacheRoot, lock, spec, local)
	}

	assetDir, err := resolveRuntimePath(env, runtimeAssetDirEnv, cfg.RuntimeAssetDir, nil)
	if err != nil {
		return Assets{}, err
	}
	source, err := resolvePublishedRuntime(ctx, cacheRoot, lock, assetDir, offline, dependencies.fetch)
	if err == nil {
		var assets Assets
		assets, err = materializePublishedRuntime(ctx, cacheRoot, lock, spec, source, offline)
		if err == nil {
			return assets, nil
		}
	}
	if assetDir != "" || !cfg.Source.SourceMode {
		return Assets{}, err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return Assets{}, ctxErr
	}
	if !runtimeReleaseUnavailable(err) {
		return Assets{}, err
	}
	return acquireSourceRuntime(ctx, cfg.RuntimeSourceRoot, env, cacheRoot, lock, spec, err)
}

func runtimeReleaseUnavailable(err error) bool {
	return errors.Is(err, errReleaseUnavailable) || errors.Is(err, runtimebundle.ErrOfflineCacheMiss)
}

func runtimeOffline(env []string) (bool, error) {
	value, _, err := lookupRuntimeEnv(env, runtimeOfflineEnv)
	if err != nil {
		return false, err
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "", "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("launchpack: invalid %s value %q", runtimeOfflineEnv, value)
	}
}

func lookupRuntimeEnv(env []string, key string) (value string, found bool, err error) {
	for _, entry := range env {
		name, current, ok := strings.Cut(entry, "=")
		matches := name == key || runtime.GOOS == "windows" && strings.EqualFold(name, key)
		if !ok || !matches {
			continue
		}
		if found {
			return "", false, fmt.Errorf("launchpack: duplicate %s", key)
		}
		value, found = current, true
	}
	return value, found, nil
}

// An explicit setting overrides even a duplicated environment entry. Only the
// cache has a default. An explicitly empty source must never select another.
func resolveRuntimePath(env []string, key, path string, defaultPath func() string) (string, error) {
	if path == "" {
		value, found, err := lookupRuntimeEnv(env, key)
		if err != nil {
			return "", err
		}
		switch {
		case value != "":
			path = value
		case defaultPath != nil:
			path = filepath.Clean(defaultPath())
		case found:
			return "", fmt.Errorf("launchpack: %s must not be empty", key)
		default:
			return "", nil
		}
	}
	if !isCleanAbsolutePath(path) {
		return "", fmt.Errorf("launchpack: %s must be an absolute clean path", key)
	}
	return path, nil
}

func (cfg Config) runtimeEnvironment() []string {
	if cfg.IO.Env == nil {
		return os.Environ()
	}
	return cfg.IO.Env
}

// Only an absent worktree snapshot allows loading the installed Engine/PCK.
// Once a manifest is found, every read or verification failure is final.
func readLocalRuntimeManifest(path string, lock release.RuntimeLock, spec release.HostRuntimeSpec, explicit bool) (localRuntimeSource, bool, error) {
	info, err := os.Lstat(path)
	if !explicit && errors.Is(err, os.ErrNotExist) {
		return localRuntimeSource{}, false, nil
	}
	if err != nil {
		return localRuntimeSource{}, false, fmt.Errorf("launchpack: inspect local runtime manifest %q: %w", path, err)
	}
	if !isRegularNonSymlink(info) {
		return localRuntimeSource{}, false, fmt.Errorf("launchpack: local runtime manifest %q is not a regular non-symlink file", path)
	}
	data, err := readRegularFile(path)
	if err != nil {
		return localRuntimeSource{}, false, err
	}
	manifest, err := release.ParseLocalRuntimeManifest(data)
	if err != nil {
		return localRuntimeSource{}, false, err
	}
	validate := manifest.ValidateForVersion
	if explicit {
		validate = manifest.ValidateForLock
	}
	if err := validate(lock, spec.GOOS, spec.GOARCH); err != nil {
		return localRuntimeSource{}, false, err
	}
	directory := filepath.Dir(path)
	if err := manifest.VerifyFiles(directory); err != nil {
		return localRuntimeSource{}, false, err
	}
	return localRuntimeSource{
		manifest: manifest, bytes: data,
		enginePath: filepath.Join(directory, manifest.Engine.Name),
		packPath:   filepath.Join(directory, manifest.Pack.Name),
	}, true, nil
}
