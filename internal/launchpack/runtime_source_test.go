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

func TestSourceRuntimePrefersPublishedAssets(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	cacheRoot := t.TempDir()
	cfg := installedSourceConfig(t, cacheRoot, fixture.spec, "local-engine", "local-pack")
	fetchCalls := 0
	dependencies := fixture.dependencies(cacheRoot, fixture.fetcher(nil, &fetchCalls))
	assets, err := acquireRuntimeAssetsWith(context.Background(), cfg, fixture.lock, dependencies)
	if err != nil {
		t.Fatal(err)
	}
	defer assets.Cleanup()
	assertRuntimeFile(t, assets.EnginePath, "fixture-engine-"+runtime.GOOS+"-"+runtime.GOARCH)
	if fetchCalls != 3 {
		t.Fatalf("fetch calls = %d, want 3", fetchCalls)
	}
}

func TestSourceRuntimeFallsBackAfterPublishedFetchFailure(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	cacheRoot := t.TempDir()
	cfg := installedSourceConfig(t, cacheRoot, fixture.spec, "local-engine", "local-pack")
	fetchCalls := 0
	dependencies := fixture.dependencies(cacheRoot, func(context.Context, string, io.Writer) error {
		fetchCalls++
		return fmt.Errorf("%w: network unavailable", errReleaseUnavailable)
	})
	assets, err := acquireRuntimeAssetsWith(context.Background(), cfg, fixture.lock, dependencies)
	if err != nil {
		t.Fatal(err)
	}
	defer assets.Cleanup()
	assertRuntimeFile(t, assets.EnginePath, "local-engine")
	if fetchCalls != 1 {
		t.Fatalf("fetch calls = %d, want 1", fetchCalls)
	}
	manifestPath, err := release.LocalRuntimeManifestPath(spxpath.WorktreeBin(cfg.RuntimeSourceRoot), fixture.lock, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(manifestPath); !os.IsNotExist(err) {
		t.Fatalf("fallback wrote source manifest: %v", err)
	}
}

func TestSourceRuntimeRejectsPublishedIntegrityFailure(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	badArchive := append([]byte(nil), fixture.assets[fixture.spec.ArchiveName]...)
	badArchive[len(badArchive)/2] ^= 1
	for _, test := range []struct {
		name         string
		replacements map[string][]byte
		digestError  bool
	}{
		{name: "manifest", replacements: map[string][]byte{fixture.lock.Manifest: []byte("tampered manifest")}},
		{name: "archive", replacements: map[string][]byte{fixture.spec.ArchiveName: badArchive}, digestError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			cacheRoot := t.TempDir()
			cfg := installedSourceConfig(t, cacheRoot, fixture.spec, "local-engine", "local-pack")
			calls := 0
			dependencies := fixture.dependencies(cacheRoot, fixture.fetcher(test.replacements, &calls))
			_, err := acquireRuntimeAssetsWith(context.Background(), cfg, fixture.lock, dependencies)
			if test.digestError && !errors.Is(err, runtimebundle.ErrDigestMismatch) {
				t.Fatalf("archive integrity failure = %v, want ErrDigestMismatch", err)
			}
			if !test.digestError && (err == nil || !strings.Contains(err.Error(), "decode runtime manifest")) {
				t.Fatalf("malformed manifest error = %v", err)
			}
		})
	}
}

func TestSourceRuntimeRejectsMalformedPublishedManifest(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	malformed := append(append([]byte(nil), fixture.manifestData...), 'x')
	cacheRoot := t.TempDir()
	cfg := installedSourceConfig(t, cacheRoot, fixture.spec, "local-engine", "local-pack")
	calls := 0
	dependencies := fixture.dependencies(cacheRoot, fixture.fetcher(map[string][]byte{fixture.lock.Manifest: malformed}, &calls))
	_, err := acquireRuntimeAssetsWith(context.Background(), cfg, fixture.lock, dependencies)
	if err == nil || errors.Is(err, errReleaseUnavailable) {
		t.Fatalf("malformed manifest error = %v", err)
	}
}

func TestPublishedFetchFailureDoesNotFallbackOutsideSourceMode(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	cacheRoot := t.TempDir()
	dependencies := fixture.dependencies(cacheRoot, func(context.Context, string, io.Writer) error {
		return fmt.Errorf("%w: network unavailable", errReleaseUnavailable)
	})
	cfg := installedSourceConfig(t, cacheRoot, fixture.spec, "local-engine", "local-pack")
	cfg.Source.SourceMode = false
	if _, err := acquireRuntimeAssetsWith(context.Background(), cfg, fixture.lock, dependencies); err == nil {
		t.Fatal("published fetch failure was accepted outside source mode")
	}
}

func TestUnpublishedSourceRuntimeFallsBackAfterManifestMiss(t *testing.T) {
	lock := release.DefaultRuntimeLock()
	spec, err := release.HostRuntimeSpecFor(lock, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	cacheRoot := t.TempDir()
	cfg := installedSourceConfig(t, cacheRoot, spec, "dev-engine", "dev-pack")
	fetchCalls := 0
	dependencies := localRuntimeTestDependencies(cacheRoot, func(context.Context, string, io.Writer) error {
		fetchCalls++
		return fmt.Errorf("%w: unpublished runtime", errReleaseUnavailable)
	})
	assets, err := acquireRuntimeAssetsWith(context.Background(), cfg, lock, dependencies)
	if err != nil {
		t.Fatal(err)
	}
	defer assets.Cleanup()
	assertRuntimeFile(t, assets.PackPath, "dev-pack")
	if fetchCalls != 1 {
		t.Fatalf("fetch calls = %d, want 1", fetchCalls)
	}
}

func TestOfflineSourceRuntimeFallsBackWithoutFetch(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	cacheRoot := t.TempDir()
	cfg := installedSourceConfig(t, cacheRoot, fixture.spec, "offline-engine", "offline-pack")
	fetchCalls := 0
	dependencies := fixture.dependencies(cacheRoot, func(context.Context, string, io.Writer) error {
		fetchCalls++
		return errors.New("offline acquisition fetched")
	})
	cfg.RuntimeOffline = true
	assets, err := acquireRuntimeAssetsWith(context.Background(), cfg, fixture.lock, dependencies)
	if err != nil {
		t.Fatal(err)
	}
	defer assets.Cleanup()
	assertRuntimeFile(t, assets.EnginePath, "offline-engine")
	if fetchCalls != 0 {
		t.Fatalf("fetch calls = %d, want 0", fetchCalls)
	}
}

func TestExplicitReleaseDirectoryFailureDoesNotUseInstalledRuntime(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	cacheRoot := t.TempDir()
	dependencies := fixture.dependencies(cacheRoot, fixture.fetcher(nil, new(int)))
	cfg := installedSourceConfig(t, cacheRoot, fixture.spec, "local-engine", "local-pack")
	cfg.RuntimeAssetDir = t.TempDir()
	if _, err := acquireRuntimeAssetsWith(context.Background(), cfg, fixture.lock, dependencies); err == nil {
		t.Fatal("missing explicit release directory assets were accepted")
	}
}

func TestRuntimeManifestVersionMismatchDoesNotUseInstalledRuntime(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	wrongVersion := fixture.manifest
	wrongVersion.RuntimeVersion = "9.9.9"
	data, err := wrongVersion.JSON()
	if err != nil {
		t.Fatal(err)
	}
	cacheRoot := t.TempDir()
	dependencies := fixture.dependencies(cacheRoot, fixture.fetcher(map[string][]byte{fixture.lock.Manifest: data}, new(int)))
	cfg := installedSourceConfig(t, cacheRoot, fixture.spec, "local-engine", "local-pack")
	if _, err := acquireRuntimeAssetsWith(context.Background(), cfg, fixture.lock, dependencies); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("runtime manifest version mismatch = %v", err)
	}
}

func TestSourceRuntimeRejectsInvalidInstalledPair(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	for _, test := range []struct {
		name  string
		setup func(*testing.T, string)
	}{
		{name: "missing Engine", setup: func(t *testing.T, bin string) {
			if err := os.WriteFile(filepath.Join(bin, spec.PackName), []byte("pack"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "missing PCK", setup: func(t *testing.T, bin string) {
			if err := os.WriteFile(filepath.Join(bin, spec.RuntimeName), []byte("engine"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "PCK from another version", setup: func(t *testing.T, bin string) {
			writeProjectTestFile(t, filepath.Join(bin, spec.RuntimeName), "engine")
			writeProjectTestFile(t, filepath.Join(bin, "gdspxrt0.0.0-other.pck"), "other pack")
		}},
		{name: "Engine symlink", setup: func(t *testing.T, bin string) {
			target := filepath.Join(bin, "engine-target")
			if err := os.WriteFile(target, []byte("engine"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, filepath.Join(bin, spec.RuntimeName)); err != nil {
				t.Skip(err)
			}
			if err := os.WriteFile(filepath.Join(bin, spec.PackName), []byte("pack"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "PCK directory", setup: func(t *testing.T, bin string) {
			if err := os.WriteFile(filepath.Join(bin, spec.RuntimeName), []byte("engine"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(filepath.Join(bin, spec.PackName), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			bin := t.TempDir()
			test.setup(t, bin)
			cacheRoot := t.TempDir()
			dependencies := localRuntimeTestDependencies(cacheRoot, func(context.Context, string, io.Writer) error {
				return fmt.Errorf("%w: unpublished runtime", errReleaseUnavailable)
			})
			cfg := sourceRuntimeConfig(t.TempDir(), cacheRoot)
			cfg.IO.Env = []string{"SPX_BIN=" + bin}
			_, err := acquireRuntimeAssetsWith(context.Background(), cfg, lock, dependencies)
			if err == nil || !strings.Contains(err.Error(), "make dev") || !strings.Contains(err.Error(), bin) {
				t.Fatalf("invalid installed pair error = %v", err)
			}
		})
	}
}

func TestLocalRuntimeMaterializationDetectsRewrite(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	bin := writeInstalledRuntimeTest(t, spec, "engine-v1", "pack-v1")
	enginePath := filepath.Join(bin, spec.RuntimeName)
	packPath := filepath.Join(bin, spec.PackName)
	manifest, err := release.NewLocalRuntimeManifest(lock, runtime.GOOS, runtime.GOARCH, enginePath, packPath)
	if err != nil {
		t.Fatal(err)
	}
	data, err := manifest.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packPath, []byte("pack-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := localRuntimeSource{manifest: manifest, bytes: data, enginePath: enginePath, packPath: packPath}
	if _, err := materializeLocalRuntime(context.Background(), t.TempDir(), lock, spec, source); err == nil || !strings.Contains(err.Error(), "changed after manifest verification") {
		t.Fatalf("rewritten local runtime error = %v", err)
	}
}

func TestSourceManifestUsesVersionValidationButExplicitStaysStrict(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	root := t.TempDir()
	manifestPath, err := release.LocalRuntimeManifestPath(spxpath.WorktreeBin(root), lock, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	publishLocalRuntimeTest(t, root, manifestPath, spec, "source-engine", "source-pack")
	manifest, err := release.ParseLocalRuntimeManifest(mustReadLaunchpackTestFile(t, manifestPath))
	if err != nil {
		t.Fatal(err)
	}
	manifest.RuntimeABI++
	manifest.LockSHA256 = strings.Repeat("0", 64)
	data, err := manifest.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	cacheRoot := t.TempDir()
	dependencies := localRuntimeTestDependencies(cacheRoot, func(context.Context, string, io.Writer) error {
		return fmt.Errorf("%w: unpublished runtime", errReleaseUnavailable)
	})
	assets, err := acquireRuntimeAssetsWith(context.Background(), sourceRuntimeConfig(root, cacheRoot), lock, dependencies)
	if err != nil {
		t.Fatalf("source manifest: %v", err)
	}
	assets.Cleanup()
	explicit := sourceRuntimeConfig(root, t.TempDir())
	explicit.RuntimeManifestPath = manifestPath
	if _, err := acquireRuntimeAssetsWith(context.Background(), explicit, lock, dependencies); err == nil {
		t.Fatal("explicit manifest accepted stale lock metadata")
	}
}

func TestSourceRuntimeUsesSelectedInstallation(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	cfg := installedSourceConfig(t, t.TempDir(), spec, "source-engine", "source-pack")
	cfg.RuntimeOffline = true
	t.Setenv("SPX_BIN", writeInstalledRuntimeTest(t, spec, "process-engine", "process-pack"))
	override := writeInstalledRuntimeTest(t, spec, "custom-engine", "custom-pack")
	for _, tt := range []struct {
		name string
		env  []string
		want string
	}{
		{"empty environment", []string{}, "source"},
		{"empty override", []string{"SPX_BIN="}, "source"},
		{"process environment", nil, "process"},
		{"explicit override", []string{"SPX_BIN=" + override}, "custom"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := cfg
			cfg.IO.Env = tt.env
			local, err := resolveSourceRuntime(cfg.RuntimeSourceRoot, cfg.runtimeEnvironment(), lock, spec)
			if err != nil {
				t.Fatal(err)
			}
			assertRuntimeFile(t, local.enginePath, tt.want+"-engine")
			assertRuntimeFile(t, local.packPath, tt.want+"-pack")
		})
	}
	missing := t.TempDir()
	cfg.IO.Env = []string{"SPX_BIN=" + missing}
	if _, err := AcquireRuntimeAssets(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), missing) {
		t.Fatalf("missing override used another installation: %v", err)
	}
	path, err := release.LocalRuntimeManifestPath(override, lock, spec.GOOS, spec.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	publishLocalRuntimeTest(t, t.TempDir(), path, spec, "snapshot-engine", "snapshot-pack")
	cfg.IO.Env = []string{"SPX_BIN=" + override}
	assets, err := AcquireRuntimeAssets(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer assets.Cleanup()
	assertRuntimeFile(t, assets.EnginePath, "snapshot-engine")
	assertRuntimeFile(t, assets.PackPath, "snapshot-pack")

	writeProjectTestFile(t, path, "{")
	if _, err := resolveSourceRuntime(cfg.RuntimeSourceRoot, cfg.runtimeEnvironment(), lock, spec); err == nil || !strings.Contains(err.Error(), "decode local runtime manifest") {
		t.Fatalf("corrupt snapshot fell back to installed files: %v", err)
	}
}

func TestSourceRuntimeHonorsCanceledContextBeforeResolution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	dependencies := localRuntimeTestDependencies(t.TempDir(), func(context.Context, string, io.Writer) error {
		calls++
		return nil
	})
	_, err := acquireRuntimeAssetsWith(ctx, sourceRuntimeConfig(t.TempDir(), t.TempDir()), release.DefaultRuntimeLock(), dependencies)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled acquisition error = %v", err)
	}
	if calls != 0 {
		t.Fatalf("resolution calls = %d, want 0", calls)
	}
}

func TestSourceRuntimeDoesNotFallbackAfterFetchCancellation(t *testing.T) {
	fixture := newPublishedRuntimeFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	dependencies := fixture.dependencies(t.TempDir(), func(context.Context, string, io.Writer) error {
		cancel()
		return context.Canceled
	})
	_, err := acquireRuntimeAssetsWith(ctx, sourceRuntimeConfig(t.TempDir(), t.TempDir()), fixture.lock, dependencies)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled fetch error = %v", err)
	}
}

func TestSourceRuntimeMissingFilesSuggestsMakeDev(t *testing.T) {
	lock := release.DefaultRuntimeLock()
	cacheRoot := t.TempDir()
	dependencies := localRuntimeTestDependencies(cacheRoot, func(context.Context, string, io.Writer) error {
		return fmt.Errorf("%w: missing release", errReleaseUnavailable)
	})
	_, err := acquireRuntimeAssetsWith(context.Background(), sourceRuntimeConfig(t.TempDir(), cacheRoot), lock, dependencies)
	if err == nil || !strings.Contains(err.Error(), "make dev") || !strings.Contains(err.Error(), "gdspxrt"+lock.RuntimeVersion) {
		t.Fatalf("missing local runtime error = %v", err)
	}
	if !errors.Is(err, errReleaseUnavailable) {
		t.Fatalf("missing local runtime lost published cause: %v", err)
	}
}

func TestSourceRuntimeDoesNotSearchGlobalInstallations(t *testing.T) {
	_, spec := defaultHostRuntimeTest(t)
	gopath := t.TempDir()
	bin := filepath.Join(gopath, "bin")
	writeProjectTestFile(t, filepath.Join(bin, spec.RuntimeName), "global-engine")
	writeProjectTestFile(t, filepath.Join(bin, spec.PackName), "global-pack")
	cfg := sourceRuntimeConfig(t.TempDir(), t.TempDir())
	cfg.RuntimeOffline = true
	cfg.IO.Env = []string{"GOPATH=" + gopath, "GOBIN=" + bin, "PATH=" + bin}
	_, err := AcquireRuntimeAssets(t.Context(), cfg)
	if err == nil || !strings.Contains(err.Error(), filepath.Join(cfg.RuntimeSourceRoot, ".spx", "bin")) {
		t.Fatalf("source runtime error = %v, want missing worktree installation", err)
	}
}

func TestSourceRuntimeFallbackPreservesResolutionErrors(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	root := t.TempDir()
	published := fmt.Errorf("%w: unpublished", errReleaseUnavailable)
	for _, tt := range []struct {
		name, want string
		root       string
		env        []string
	}{
		{name: "no source root", want: "SPX source root is unavailable"},
		{name: "relative root", want: "absolute and clean", root: "relative"},
		{name: "relative override", want: "SPX_BIN must be an absolute path", root: root, env: []string{"SPX_BIN=relative"}},
		{name: "duplicate override", want: "duplicate SPX_BIN", root: root, env: []string{"SPX_BIN=", "SPX_BIN="}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := acquireSourceRuntime(t.Context(), tt.root, tt.env, t.TempDir(), lock, spec, published)
			if err == nil || !strings.Contains(err.Error(), tt.want) || !errors.Is(err, errReleaseUnavailable) {
				t.Fatalf("source fallback = %v, want %q and published cause", err, tt.want)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := acquireSourceRuntime(ctx, "", nil, t.TempDir(), lock, spec, published); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled fallback = %v", err)
	}
}

func TestSourceRuntimePreservesMaterializationFailures(t *testing.T) {
	lock, spec := defaultHostRuntimeTest(t)
	for _, discovered := range []bool{false, true} {
		t.Run(fmt.Sprintf("discovered=%v", discovered), func(t *testing.T) {
			root := t.TempDir()
			bin := writeInstalledRuntimeTest(t, spec, "engine", "pack")
			if discovered {
				path, err := release.LocalRuntimeManifestPath(bin, lock, spec.GOOS, spec.GOARCH)
				if err != nil {
					t.Fatal(err)
				}
				publishLocalRuntimeTest(t, root, path, spec, "engine", "pack")
			}
			cache := filepath.Join(t.TempDir(), "cache")
			writeProjectTestFile(t, cache, "blocked")
			_, err := acquireSourceRuntime(t.Context(), root, []string{"SPX_BIN=" + bin}, cache, lock, spec, errReleaseUnavailable)
			if err == nil || !errors.Is(err, errReleaseUnavailable) || !strings.Contains(err.Error(), "materialize verified Engine bundle") || !strings.Contains(err.Error(), "run make dev in "+root) {
				t.Fatalf("source materialization failure = %v", err)
			}
			assertRuntimeFile(t, cache, "blocked")
		})
	}
}

func sourceRuntimeConfig(sourceRoot, cacheRoot string) Config {
	return Config{
		RuntimeSourceRoot: sourceRoot,
		RuntimeCacheRoot:  cacheRoot,
		Source:            SourceIdentity{SourceMode: true},
		IO:                IO{Env: []string{}},
	}
}

func installedSourceConfig(t *testing.T, cacheRoot string, spec release.HostRuntimeSpec, engine, pack string) Config {
	t.Helper()
	cfg := sourceRuntimeConfig(t.TempDir(), cacheRoot)
	bin := spxpath.WorktreeBin(cfg.RuntimeSourceRoot)
	writeProjectTestFile(t, filepath.Join(bin, spec.RuntimeName), engine)
	writeProjectTestFile(t, filepath.Join(bin, spec.PackName), pack)
	return cfg
}

func writeInstalledRuntimeTest(t *testing.T, spec release.HostRuntimeSpec, engine, pack string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, spec.RuntimeName), []byte(engine), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, spec.PackName), []byte(pack), 0o644); err != nil {
		t.Fatal(err)
	}
	return bin
}

func assertRuntimeFile(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Fatalf("runtime file = %q, want %q", data, want)
	}
}
