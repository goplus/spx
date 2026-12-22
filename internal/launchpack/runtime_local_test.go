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
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/release"
	"github.com/goplus/spx/v4/internal/runtimebundle"
)

func TestAcquireRuntimeAssetsPrefersExplicitLocalManifest(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	sourceRoot, explicitRoot := t.TempDir(), t.TempDir()
	sourceManifest, err := release.LocalRuntimeManifestPath(spxpath.WorktreeBin(sourceRoot), lock, spec.GOOS, spec.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	publishLocalRuntimeTest(t, sourceRoot, sourceManifest, spec, "source-engine", "source-pack")
	explicitManifest := publishLocalRuntimeTest(t, explicitRoot, filepath.Join(explicitRoot, "engine-manifest.json"), spec, "explicit-engine", "explicit-pack")

	cfg := sourceRuntimeConfig(sourceRoot, t.TempDir())
	cfg.RuntimeOffline = true
	deps := localRuntimeTestDependencies(cfg.RuntimeCacheRoot, func(context.Context, string, io.Writer) error {
		t.Fatal("offline local manifest lookup attempted a download")
		return nil
	})
	for _, tt := range []struct {
		want, manifest string
		env            []string
	}{
		{"explicit", explicitManifest, []string{
			"SPX_RUNTIME_LOCAL_MANIFEST=ignored", "SPX_RUNTIME_LOCAL_MANIFEST=duplicate",
			"SPX_RUNTIME_ASSET_DIR=unused", "SPX_RUNTIME_ASSET_DIR=duplicate", "SPX_BIN=relative",
		}},
		{"source", "", []string{}},
	} {
		t.Run(tt.want, func(t *testing.T) {
			cfg := cfg
			cfg.RuntimeManifestPath = tt.manifest
			cfg.IO.Env = tt.env
			assets, err := acquireRuntimeAssetsWith(t.Context(), cfg, lock, deps)
			if err != nil {
				t.Fatal(err)
			}
			defer assets.Cleanup()
			assertRuntimeFile(t, assets.EnginePath, tt.want+"-engine")
			assertRuntimeFile(t, assets.PackPath, tt.want+"-pack")
		})
	}
}

func TestRuntimePathPrecedence(t *testing.T) {
	config, process, fallback := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv(runtimeCacheEnv, process)
	for _, tt := range []struct {
		name       string
		env        []string
		path, want string
	}{
		{"configuration", nil, config, config},
		{"duplicate environment overridden", []string{runtimeCacheEnv + "=first", runtimeCacheEnv + "=second"}, config, config},
		{"process", nil, "", process},
		{"empty environment", []string{}, "", fallback},
		{"empty cache", []string{runtimeCacheEnv + "="}, "", fallback},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{RuntimeCacheRoot: tt.path, IO: IO{Env: tt.env}}
			got, err := resolveRuntimePath(cfg.runtimeEnvironment(), runtimeCacheEnv, cfg.RuntimeCacheRoot, func() string { return fallback })
			if err != nil || got != tt.want {
				t.Fatalf("cache path = %q, %v, want %q", got, err, tt.want)
			}
		})
	}
}

func TestAcquireRuntimeAssetsRejectsInvalidExplicitManifestWithoutFetch(t *testing.T) {
	manifestPath := filepath.Join(t.TempDir(), "engine-manifest.json")
	if err := os.WriteFile(manifestPath, []byte(`{"schema":"spx-local-engine/v1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	fetch := func(context.Context, string, io.Writer) error {
		calls++
		return errors.New("invalid local manifest must not fetch")
	}
	cacheRoot := t.TempDir()
	dependencies := localRuntimeTestDependencies(cacheRoot, fetch)
	cfg := Config{RuntimeCacheRoot: cacheRoot, RuntimeManifestPath: manifestPath, Source: SourceIdentity{SourceMode: true}, IO: IO{Env: []string{runtimeCacheEnv + "=" + cacheRoot}}}
	_, err := acquireRuntimeAssetsWith(context.Background(), cfg, release.DefaultRuntimeLock(), dependencies)
	if err == nil {
		t.Fatal("invalid explicit local manifest was accepted")
	}
	if calls != 0 {
		t.Fatalf("fetch count = %d, want 0", calls)
	}
}

func TestAcquireRuntimeAssetsRejectsTamperedLocalRuntimeFilesWithoutFetch(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	root := t.TempDir()
	manifestPath := publishLocalRuntimeTest(t, root, filepath.Join(root, "engine-manifest.json"), spec, "local-engine", "local-pack")
	cacheRoot := filepath.Join(root, "cache")
	calls := 0
	fetch := func(context.Context, string, io.Writer) error {
		calls++
		return errors.New("local manifest must not fetch")
	}
	cfg := Config{RuntimeManifestPath: manifestPath, RuntimeCacheRoot: cacheRoot}
	cfg.IO.Env = []string{}
	dependencies := localRuntimeTestDependencies(cacheRoot, fetch)
	assets, err := acquireRuntimeAssetsWith(context.Background(), cfg, lock, dependencies)
	if err != nil {
		t.Fatalf("valid local runtime acquisition: %v", err)
	}
	assets.Cleanup()
	if calls != 0 {
		t.Fatalf("initial fetch count = %d, want 0", calls)
	}

	manifest, err := release.ParseLocalRuntimeManifest(mustReadLaunchpackTestFile(t, manifestPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{manifest.Engine.Name, manifest.Pack.Name} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(root, name)
			original := mustReadLaunchpackTestFile(t, path)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("tampered"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := acquireRuntimeAssetsWith(context.Background(), cfg, lock, dependencies); err == nil {
				t.Fatalf("tampered local runtime asset %q was accepted", name)
			}
			if calls != 0 {
				t.Fatalf("fetch count = %d, want 0", calls)
			}
			if err := os.WriteFile(path, original, info.Mode().Perm()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAcquireRuntimeAssetsAutoDiscoveredManifestIdentityMismatchFailsClosed(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	sourceRoot := t.TempDir()
	buildRoot := t.TempDir()
	enginePath := filepath.Join(buildRoot, spec.RuntimeName)
	packPath := filepath.Join(buildRoot, spec.PackName)
	if err := os.WriteFile(enginePath, []byte("auto-local-engine"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packPath, []byte("auto-local-pack"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest, err := release.NewLocalRuntimeManifest(lock, runtime.GOOS, runtime.GOARCH, enginePath, packPath)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath, err := release.LocalRuntimeManifestPath(spxpath.WorktreeBin(sourceRoot), lock, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	if err := release.PublishLocalRuntimeManifest(manifestPath, manifest, enginePath, packPath); err != nil {
		t.Fatal(err)
	}

	cacheRoot := filepath.Join(sourceRoot, "cache")
	calls := 0
	fetch := func(context.Context, string, io.Writer) error {
		calls++
		return fmt.Errorf("%w: unpublished runtime", errReleaseUnavailable)
	}
	cfg := Config{RuntimeSourceRoot: sourceRoot, RuntimeCacheRoot: cacheRoot, Source: SourceIdentity{SourceMode: true}}
	cfg.IO.Env = []string{}
	dependencies := localRuntimeTestDependencies(cacheRoot, fetch)
	assets, err := acquireRuntimeAssetsWith(context.Background(), cfg, lock, dependencies)
	if err != nil {
		t.Fatalf("valid auto-discovered local runtime: %v", err)
	}
	assets.Cleanup()

	manifest.RuntimeVersion = "9.9.9"
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := acquireRuntimeAssetsWith(context.Background(), cfg, lock, dependencies); err == nil {
		t.Fatal("identity-mismatched auto-discovered manifest fell back to published runtime")
	}
	if calls != 2 {
		t.Fatalf("fetch count = %d, want 2", calls)
	}
}

func TestEngineBundleRejectsMissingFilesAndUnsafeDestinations(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		change     func(*testing.T, *string, *string, *string)
	}{
		{"missing destination parent", "", func(t *testing.T, out, engine, pack *string) {
			*out = filepath.Join(t.TempDir(), "missing", "bundle.zip")
		}},
		{"missing engine", "add Engine to bundle", func(t *testing.T, out, engine, pack *string) { *engine += ".missing" }},
		{"missing pack", "add runtime PCK to bundle", func(t *testing.T, out, engine, pack *string) { *pack += ".missing" }},
		{"directory destination", "not a regular non-symlink file", func(t *testing.T, out, engine, pack *string) {
			if err := os.Mkdir(*out, 0700); err != nil {
				t.Fatal(err)
			}
		}},
		{"symlink destination", "not a regular non-symlink file", func(t *testing.T, out, engine, pack *string) {
			if err := os.Symlink(*engine, *out); err != nil {
				t.Skip(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			output, engine, pack := filepath.Join(root, "bundle.zip"), filepath.Join(root, "engine"), filepath.Join(root, "pack")
			writeProjectTestFile(t, engine, "engine")
			writeProjectTestFile(t, pack, "pack")
			tt.change(t, &output, &engine, &pack)
			err := writeEngineBundle(output, []byte("manifest"), "engine", "pack", engine, pack)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("writeEngineBundle = %v, want %q", err, tt.want)
			}
			if tt.name == "missing destination parent" && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing destination parent: %v", err)
			}
			leaks, err := filepath.Glob(filepath.Join(root, ".spx-launchpack-engine-*"))
			if err != nil || len(leaks) > 0 {
				t.Fatalf("temporary bundles = %q, %v", leaks, err)
			}
		})
	}
	root := t.TempDir()
	dst := filepath.Join(root, "dst")
	writeProjectTestFile(t, dst, "new")
	if err := validateRuntimeEntry(dst, "engine", runtimebundle.Bundle{}); err == nil || !strings.Contains(err.Error(), "archive is missing") {
		t.Fatalf("unlisted runtime entry: %v", err)
	}
	if err := validateRuntimeEntry(filepath.Join(root, "missing"), "engine", runtimebundle.Bundle{}); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing runtime file: %v", err)
	}
	if err := validateRuntimeFile(root, "Engine"); err == nil {
		t.Fatal("runtime directory accepted")
	}
	if isRegularNonSymlink(nil) {
		t.Fatal("nil metadata accepted")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := addFileToZip(zw, "engine", root, 0600); err == nil {
		t.Fatal("directory added as runtime file")
	}
	_ = zw.Close()
}

func TestPinnedRuntimeOperationPreservesFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine")
	writeProjectTestFile(t, path, "engine")
	sentinel := errors.New("inspect failed")
	if err := withPinnedFile("Engine", path, func(*pinnedFile) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("callback error = %v", err)
	}
	if err := withPinnedFile("Engine", path, func(f *pinnedFile) error { return f.file.Close() }); err == nil || !strings.Contains(err.Error(), "stat Engine") {
		t.Fatalf("closed pinned file = %v", err)
	}
	if _, _, err := hashRuntimeFile(path + ".missing"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing runtime hash = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := copyLocalRuntimeAsset(ctx, path, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled copy = %v", err)
	}
	if err := copyLocalRuntimeAsset(context.Background(), path, launchpackErrorWriter{sentinel}); !errors.Is(err, sentinel) {
		t.Fatalf("copy destination error = %v", err)
	}
	if err := copyLocalRuntimeAsset(context.Background(), path+".missing", io.Discard); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing copy source = %v", err)
	}
}

func TestRuntimeAcquisitionRejectsInvalidEnvironmentBeforeFetch(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		env        []string
	}{
		{"duplicate cache", "duplicate SPX_RUNTIME_CACHE", []string{runtimeCacheEnv + "=/one", runtimeCacheEnv + "=/two"}},
		{"relative cache", "absolute clean path", []string{runtimeCacheEnv + "=relative"}},
		{"duplicate offline", "duplicate SPX_RUNTIME_OFFLINE", []string{runtimeOfflineEnv + "=1", runtimeOfflineEnv + "=0"}},
		{"invalid offline", "invalid SPX_RUNTIME_OFFLINE", []string{runtimeOfflineEnv + "=perhaps"}},
		{"duplicate manifest", "duplicate SPX_RUNTIME_LOCAL_MANIFEST", []string{runtimeLocalManifestEnv + "=/one", runtimeLocalManifestEnv + "=/two"}},
		{"empty manifest", "must not be empty", []string{runtimeLocalManifestEnv + "="}},
		{"relative manifest", "absolute clean path", []string{runtimeLocalManifestEnv + "=relative"}},
		{"duplicate mirror", "duplicate SPX_RUNTIME_ASSET_DIR", []string{runtimeAssetDirEnv + "=/one", runtimeAssetDirEnv + "=/two"}},
		{"empty mirror", "must not be empty", []string{runtimeAssetDirEnv + "="}},
		{"relative mirror", "absolute clean path", []string{runtimeAssetDirEnv + "=relative"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			deps := localRuntimeTestDependencies(t.TempDir(), func(context.Context, string, io.Writer) error {
				t.Fatal("invalid environment triggered a fetch")
				return nil
			})
			if _, err := acquireRuntimeAssetsWith(context.Background(), Config{IO: IO{Env: tt.env}}, release.DefaultRuntimeLock(), deps); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("acquisition error = %v, want %q", err, tt.want)
			}
		})
	}
	for _, value := range []string{"", "  ", "0", "false", "NO", "off"} {
		if offline, err := runtimeOffline([]string{runtimeOfflineEnv + "=" + value}); err != nil || offline {
			t.Fatalf("runtimeOffline(%q) = %v, %v", value, offline, err)
		}
	}
	for _, value := range []string{"1", "true", " YES ", "on"} {
		if offline, err := runtimeOffline([]string{runtimeOfflineEnv + "=" + value}); err != nil || !offline {
			t.Fatalf("runtimeOffline(%q) = %v, %v", value, offline, err)
		}
	}
	if _, err := acquireRuntimeAssetsWith(context.Background(), Config{}, release.DefaultRuntimeLock(), runtimeAssetDependencies{}); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("missing acquisition dependencies = %v", err)
	}
}

func TestLocalRuntimeManifestRejectsUnsafeDiscoveryPaths(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	for _, name := range []string{"directory", "symlink", "blocked ancestor", "oversized metadata"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path, err := release.LocalRuntimeManifestPath(root, lock, spec.GOOS, spec.GOARCH)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			switch name {
			case "directory":
				err = os.Mkdir(path, 0700)
			case "symlink":
				writeProjectTestFile(t, path+".target", "{}")
				if err := os.Symlink(path+".target", path); err != nil {
					t.Skip(err)
				}
			case "blocked ancestor":
				if err := os.Remove(filepath.Dir(path)); err != nil {
					t.Fatal(err)
				}
				err = os.WriteFile(filepath.Dir(path), []byte("blocked"), 0600)
			case "oversized metadata":
				writeProjectTestFile(t, path, "{}")
				err = os.Truncate(path, maxRuntimeManifestSize+1)
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, explicit := range []bool{false, true} {
				_, found, err := readLocalRuntimeManifest(path, lock, spec, explicit)
				want := "not a regular non-symlink file"
				if name == "blocked ancestor" {
					want = "inspect local runtime manifest"
				} else if name == "oversized metadata" {
					want = "exceeds"
				}
				if err == nil || found || !strings.Contains(err.Error(), want) {
					t.Fatalf("explicit=%v: found=%v, error=%v, want %q", explicit, found, err, want)
				}
			}
		})
	}
	path := filepath.Join(t.TempDir(), "missing.json")
	if _, found, err := readLocalRuntimeManifest(path, lock, spec, false); found || err != nil {
		t.Fatalf("absent snapshot: found=%v, error=%v", found, err)
	}
	if _, found, err := readLocalRuntimeManifest(path, lock, spec, true); found || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing explicit manifest: found=%v, error=%v", found, err)
	}
}

func TestRuntimeAcquisitionRejectsInvalidLockBeforeResolution(t *testing.T) {
	lock := release.DefaultRuntimeLock()
	lock.RuntimeVersion = "invalid version"
	deps := localRuntimeTestDependencies(t.TempDir(), func(context.Context, string, io.Writer) error {
		t.Fatal("invalid lock caused a download")
		return nil
	})
	deps.cacheRoot = func() string {
		t.Fatal("invalid lock resolved cache storage")
		return ""
	}
	if _, err := acquireRuntimeAssetsWith(context.Background(), Config{}, lock, deps); err == nil {
		t.Fatal("invalid runtime lock accepted")
	}
}

func TestRuntimeNamesMatchReleaseAndDevelopmentNames(t *testing.T) {
	lock := release.DefaultRuntimeLock()
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for _, version := range []string{lock.RuntimeVersion, "1.0.0-local.exe"} {
			t.Run(goos+"/"+version, func(t *testing.T) {
				names, err := RuntimeNamesFor(version, goos, "amd64")
				if err != nil {
					t.Fatal(err)
				}
				versionLock := lock
				versionLock.RuntimeVersion = version
				spec, err := release.HostRuntimeSpecFor(versionLock, goos, "amd64")
				if err != nil {
					t.Fatal(err)
				}
				if names.Engine != spec.RuntimeName || names.Pack != spec.PackName {
					t.Fatalf("names = %+v, release spec = %+v", names, spec)
				}
				assets := names.inDirectory(t.TempDir())
				for _, path := range []string{assets.EnginePath, assets.PackPath, assets.BridgePath} {
					writeProjectTestFile(t, path, "asset")
				}
				if err := assets.ValidateFiles(names); err != nil {
					t.Fatal(err)
				}
				mixed := names
				mixed.Pack = "gdspxrt2.0.0-other.exe.pck"
				if err := assets.ValidateFiles(mixed); err == nil || !strings.Contains(err.Error(), "same version") {
					t.Fatalf("mixed runtime versions accepted: %v", err)
				}
			})
		}
	}
	names, err := RuntimeNamesFor("dev-test", "windows", "arm64")
	if err != nil || names.Engine != "gdspxrtdev-test.exe" || names.Pack != "gdspxrtdev-test.pck" || names.Bridge != "gdspx-windows-arm64.dll" {
		t.Fatalf("development names = %+v, %v", names, err)
	}
	for _, version := range []string{"", "../other", `a\b`} {
		if _, err := RuntimeNamesFor(version, "linux", "amd64"); err == nil {
			t.Fatalf("accepted version %q", version)
		}
	}
	if names, err := RuntimeNamesFor("dev-test", "plan9", "amd64"); err == nil || !strings.Contains(err.Error(), "host platform plan9/amd64 is not supported") || names != (RuntimeNames{}) {
		t.Fatalf("unsupported platform names = %+v, %v", names, err)
	}
}

func TestResolveInstalledRuntimeRejectsInvalidConfiguration(t *testing.T) {
	valid := RuntimeNames{Engine: "gdspxrt1", Pack: "gdspxrt1.pck", Bridge: "gdspx-linux-amd64.so"}
	for _, tt := range []struct {
		name, want string
		change     func(*RuntimeNames)
	}{
		{"missing engine name", "invalid runtime file name", func(n *RuntimeNames) { n.Engine = "" }},
		{"pack outside installation", "invalid runtime file name", func(n *RuntimeNames) { n.Pack = "../gdspxrt1.pck" }},
		{"bridge path separator", "invalid runtime file name", func(n *RuntimeNames) { n.Bridge = `lib\gdspx.dll` }},
		{"mixed version names", "must identify the same version", func(n *RuntimeNames) { n.Pack = "gdspxrt2.pck" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			names := valid
			tt.change(&names)
			assets, err := ResolveInstalledRuntime(t.TempDir(), names)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ResolveInstalledRuntime = %+v, %v; want %q", assets, err, tt.want)
			}
			if assets.EnginePath != "" || assets.PackPath != "" || assets.BridgePath != "" || assets.Cleanup != nil {
				t.Fatalf("invalid configuration returned runtime assets: %+v", assets)
			}
		})
	}
}

func TestResolveInstalledRuntimeRequiresCompleteInstallation(t *testing.T) {
	names := RuntimeNames{Engine: "gdspxrt1", Pack: "gdspxrt1.pck", Bridge: "gdspx-linux-amd64.so"}
	for _, dir := range []string{"", "relative", t.TempDir() + string(filepath.Separator) + "."} {
		if _, err := ResolveInstalledRuntime(dir, names); err == nil || !strings.Contains(err.Error(), "absolute and clean") {
			t.Fatalf("invalid installation directory %q: %v", dir, err)
		}
	}

	complete := t.TempDir()
	for _, name := range []string{names.Engine, names.Pack, names.Bridge} {
		writeProjectTestFile(t, filepath.Join(complete, name), "asset")
	}
	assets, err := ResolveInstalledRuntime(complete, names)
	if err != nil {
		t.Fatal(err)
	}
	if assets.EnginePath != filepath.Join(complete, names.Engine) || assets.PackPath != filepath.Join(complete, names.Pack) || assets.BridgePath != filepath.Join(complete, names.Bridge) {
		t.Fatalf("installation = %+v, want directory %q", assets, complete)
	}
	if assets.Lock.RuntimeVersion != "" || assets.Cleanup != nil {
		t.Fatalf("installation acquired manifest identity or ownership: %+v", assets)
	}

	t.Setenv("PATH", complete)
	for _, tt := range []struct {
		name  string
		files []string
		want  string
	}{
		{"missing engine", []string{names.Pack, names.Bridge}, names.Engine},
		{"missing bridge", []string{names.Engine, names.Pack}, names.Bridge},
		{"different version", []string{names.Engine, "gdspxrt2.pck", names.Bridge}, names.Pack},
		{"different platform", []string{names.Engine, names.Pack, "gdspx-linux-arm64.so"}, names.Bridge},
		{"pack directory", []string{names.Engine, names.Bridge}, names.Pack},
		{"bridge symlink", []string{names.Engine, names.Pack}, names.Bridge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range tt.files {
				writeProjectTestFile(t, filepath.Join(dir, name), "asset")
			}
			switch tt.name {
			case "pack directory":
				if err := os.Mkdir(filepath.Join(dir, names.Pack), 0o755); err != nil {
					t.Fatal(err)
				}
			case "bridge symlink":
				if err := os.Symlink(filepath.Join(complete, names.Bridge), filepath.Join(dir, names.Bridge)); err != nil {
					t.Skip(err)
				}
			}
			assets, err := ResolveInstalledRuntime(dir, names)
			if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("%q", dir)) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("installation error = %v, want directory %q and file %q", err, dir, tt.want)
			}
			if assets.EnginePath != "" || assets.PackPath != "" || assets.BridgePath != "" {
				t.Fatalf("incomplete installation returned assets: %+v", assets)
			}
		})
	}
}

func TestRuntimeAssetsValidateSelectedNamesAndSourceBridge(t *testing.T) {
	names, err := RuntimeNamesFor("1", "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	assets := names.inDirectory(t.TempDir())
	assets.BridgePath = filepath.Join(t.TempDir(), names.Bridge)
	for _, path := range []string{assets.EnginePath, assets.PackPath, assets.BridgePath} {
		writeProjectTestFile(t, path, "asset")
	}
	if err := assets.ValidateFiles(names); err != nil {
		t.Fatalf("source bridge in a separate build directory: %v", err)
	}
	for _, tt := range []struct {
		name, want string
		change     func(*Assets)
	}{
		{"relative engine", "Engine path must be absolute and clean", func(a *Assets) { a.EnginePath = names.Engine }},
		{"unclean engine", "Engine path must be absolute and clean", func(a *Assets) {
			a.EnginePath = filepath.Dir(a.EnginePath) + string(filepath.Separator) + "." + string(filepath.Separator) + names.Engine
		}},
		{"wrong engine version", "does not match selected runtime", func(a *Assets) { a.EnginePath = filepath.Join(filepath.Dir(a.EnginePath), "gdspxrt2") }},
		{"wrong pack version", "does not match selected runtime", func(a *Assets) { a.PackPath = filepath.Join(filepath.Dir(a.PackPath), "gdspxrt2.pck") }},
		{"relative bridge", "interpreter bridge path must be absolute and clean", func(a *Assets) { a.BridgePath = names.Bridge }},
		{"wrong bridge platform", "does not match selected runtime", func(a *Assets) { a.BridgePath = filepath.Join(filepath.Dir(a.BridgePath), "gdspx-linux-arm64.so") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			invalid := assets
			tt.change(&invalid)
			if err := invalid.ValidateFiles(names); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ValidateFiles = %v, want %q", err, tt.want)
			}
		})
	}
	names.Pack = "gdspxrt2.pck"
	if err := assets.ValidateFiles(names); err == nil || !strings.Contains(err.Error(), "same version") {
		t.Fatalf("mixed version names = %v", err)
	}
	names.Pack = "gdspxrt1.pck"
	assets.PackPath = filepath.Join(t.TempDir(), names.Pack)
	writeProjectTestFile(t, assets.PackPath, "pack")
	if err := assets.ValidateFiles(names); err == nil || !strings.Contains(err.Error(), "share one directory") {
		t.Fatalf("separate engine and pack = %v", err)
	}
}

func defaultHostRuntimeTest(t *testing.T) (release.RuntimeLock, release.HostRuntimeSpec) {
	t.Helper()
	lock := release.DefaultRuntimeLock()
	spec, err := release.HostRuntimeSpecFor(lock, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	return lock, spec
}

func localRuntimeTestDependencies(cacheRoot string, fetch func(context.Context, string, io.Writer) error) runtimeAssetDependencies {
	dependencies := defaultRuntimeAssetDependencies()
	dependencies.fetch = fetch
	dependencies.cacheRoot = func() string { return cacheRoot }
	return dependencies
}

func mustReadLaunchpackTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func publishLocalRuntimeTest(t *testing.T, root, manifestPath string, spec release.HostRuntimeSpec, engine, pack string) string {
	t.Helper()
	enginePath := filepath.Join(root, spec.RuntimeName)
	packPath := filepath.Join(root, spec.PackName)
	if err := os.WriteFile(enginePath, []byte(engine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packPath, []byte(pack), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := release.NewLocalRuntimeManifest(release.DefaultRuntimeLock(), runtime.GOOS, runtime.GOARCH, enginePath, packPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := release.PublishLocalRuntimeManifest(manifestPath, manifest, enginePath, packPath); err != nil {
		t.Fatal(err)
	}
	return manifestPath
}

func TestRuntimeEnvMatchesHostKeys(t *testing.T) {
	env := []string{"spx_bin=custom=bin", "SPX_BIN_BACKUP=backup", "SPX_BIN"}
	value, found, err := lookupRuntimeEnv(env, "SPX_BIN")
	if err != nil || found != (runtime.GOOS == "windows") || found && value != "custom=bin" {
		t.Fatalf("lookup SPX_BIN = %q, %t, %v", value, found, err)
	}
	if _, _, err := lookupRuntimeEnv(append(env, "SPX_BIN=second"), "SPX_BIN"); (err != nil) != found {
		t.Fatalf("duplicate SPX_BIN check = %v, case insensitive = %t", err, found)
	}
}
