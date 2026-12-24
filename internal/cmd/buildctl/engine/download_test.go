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
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
	"github.com/goplus/spx/v4/internal/runtimebundle"
)

func TestExtractZipRejectsPathTraversal(t *testing.T) {
	tempDir := t.TempDir()
	zipPath := filepath.Join(tempDir, "archive.zip")
	if err := writeZipFixture(zipPath, map[string]string{
		"../evil.txt": "bad",
	}); err != nil {
		t.Fatalf("writeZipFixture returned error: %v", err)
	}

	dstDir := filepath.Join(tempDir, "extract")
	if err := extractZip(zipPath, dstDir); err == nil {
		t.Fatal("expected extractZip to reject zip-slip path traversal")
	} else if !errors.Is(err, runtimebundle.ErrInvalidEntryName) {
		t.Fatalf("extractZip error = %v, want ErrInvalidEntryName", err)
	}

	if shared.FileExists(filepath.Join(tempDir, "evil.txt")) {
		t.Fatal("unexpected file extracted outside destination directory")
	}
}

func TestExtractZipAllowsEngineSizedEntryMetadata(t *testing.T) {
	// The Windows editor with debug symbols is the largest v3.3.0 engine asset.
	const windowsEditorEntrySize uint64 = 1_890_193_473
	declaredSize := windowsEditorEntrySize
	if declaredSize <= uint64(runtimebundle.MaxEntrySize) {
		t.Fatalf("test entry size %d does not exceed default limit %d", declaredSize, runtimebundle.MaxEntrySize)
	}
	if declaredSize > uint64(maxEngineArchiveEntrySize) {
		t.Fatalf("test entry size %d exceeds engine limit %d", declaredSize, maxEngineArchiveEntrySize)
	}

	zipPath := writeRawZipFixture(t, declaredSize)
	if err := shared.ExtractZip(zipPath, filepath.Join(t.TempDir(), "default")); !errors.Is(err, runtimebundle.ErrArchiveLimit) {
		t.Fatalf("default ZIP extraction error = %v, want ErrArchiveLimit", err)
	}

	dstDir := filepath.Join(t.TempDir(), "engine")
	err := extractZip(zipPath, dstDir)
	if err == nil {
		t.Fatal("expected inconsistent ZIP metadata to be rejected")
	}
	if errors.Is(err, runtimebundle.ErrArchiveLimit) {
		t.Fatalf("extractZip rejected entry metadata within the engine limit: %v", err)
	}
	if !errors.Is(err, runtimebundle.ErrUnsafeArchive) {
		t.Fatalf("extractZip error = %v, want ErrUnsafeArchive", err)
	}
	if _, err := os.Stat(dstDir); !os.IsNotExist(err) {
		t.Fatalf("extraction destination was created before verification completed: %v", err)
	}
}

func TestExtractZipRejectsEntryAboveEngineSizeLimit(t *testing.T) {
	declaredSize := uint64(maxEngineArchiveEntrySize + 1)
	zipPath := writeRawZipFixture(t, declaredSize)
	err := extractZip(zipPath, filepath.Join(t.TempDir(), "extract"))
	if !errors.Is(err, runtimebundle.ErrArchiveLimit) {
		t.Fatalf("extractZip error = %v, want ErrArchiveLimit", err)
	}
	if want := fmt.Sprintf("limit %d", maxEngineArchiveEntrySize); !strings.Contains(err.Error(), want) {
		t.Fatalf("extractZip error = %v, want %q", err, want)
	}
}

func TestDownloadBinariesFromZipValidatesBeforeInstalling(t *testing.T) {
	for _, tt := range []struct {
		name    string
		files   map[string]string
		single  bool
		wantErr error
		message string
	}{
		{
			name:  "complete archive",
			files: map[string]string{"release": "new release", "debug": "new debug"},
		},
		{
			name:   "single binary",
			files:  map[string]string{"release": "new release"},
			single: true,
		},
		{
			name:    "missing second binary",
			files:   map[string]string{"release": "new release"},
			wantErr: os.ErrNotExist,
			message: "missing debug",
		},
		{
			name:    "second binary is a directory",
			files:   map[string]string{"release": "new release", "debug/": ""},
			message: "entry debug is not a regular file",
		},
		{
			name:    "invalid ZIP",
			wantErr: runtimebundle.ErrUnsafeArchive,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := newEngineDownloadFixture(t, "")
			env.workDir = filepath.Join(env.workDir, "downloads") // Created on first use.
			const zipName = "binaries.zip"
			zipPath := filepath.Join(env.assetDir, zipName)
			if tt.files == nil {
				mustWriteFile(t, zipPath, []byte("not a ZIP archive"))
			} else if err := writeZipFixture(zipPath, tt.files); err != nil {
				t.Fatal(err)
			}
			installs := []binaryInstall{
				{assetName: "release", dst: filepath.Join(env.binDir, "runtime")},
				{assetName: "debug", dst: filepath.Join(env.binDir, "runtime-debug")},
			}
			if tt.single {
				installs = installs[:1]
			}
			for _, install := range installs {
				mustWriteFile(t, install.dst, []byte("old "+install.assetName))
			}

			err := downloadBinariesFromZip(env, zipName, installs...)
			wantFailure := tt.wantErr != nil || tt.message != ""
			if (err != nil) != wantFailure {
				t.Fatalf("downloadBinariesFromZip error = %v, want failure = %v", err, wantFailure)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Errorf("downloadBinariesFromZip error = %v, want %v", err, tt.wantErr)
			}
			if tt.message != "" && !strings.Contains(err.Error(), tt.message) {
				t.Errorf("downloadBinariesFromZip error = %v, want %q", err, tt.message)
			}
			want := make(map[string]string)
			for _, install := range installs {
				if wantFailure {
					want[install.dst] = "old " + install.assetName
				} else {
					want[install.dst] = "new " + install.assetName
				}
			}
			assertEngineDownloadFiles(t, env, want)
			if _, err := os.Stat(zipPath); err != nil {
				t.Errorf("local source archive was removed: %v", err)
			}
		})
	}
}

func TestConcurrentEngineDownloadsShareOneCacheEntry(t *testing.T) {
	const content = "verified"
	manifest := newEngineAssetManifestFixture(t, content)
	asset := manifest.Assets[0]
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, content)
	}))
	defer server.Close()
	env := engineDownloadEnv{assetCacheDir: t.TempDir(), urlPrefix: server.URL + "/", manifest: &manifest}
	cached := filepath.Join(env.assetCacheDir, asset.CacheName())
	paths := make([]string, 8)
	var group sync.WaitGroup
	for i := range paths {
		dst := filepath.Join(t.TempDir(), "work tree", asset.Name)
		paths[i] = dst
		group.Go(func() {
			if err := fetchEngineAsset(env, asset.Name, dst); err != nil {
				t.Errorf("fetchEngineAsset: %v", err)
			}
		})
	}
	group.Wait()
	if got := requests.Load(); got != 1 {
		t.Fatalf("concurrent downloads = %d, want 1", got)
	}
	for _, path := range paths {
		assertFileContent(t, path, content)
	}

	// Editing one worktree must not change either the cache or another install.
	mustWriteFile(t, paths[0], []byte("modified"))
	assertFileContent(t, cached, content)
	assertFileContent(t, paths[1], content)

	for i, bad := range []string{"tampered", "short"} {
		mustWriteFile(t, cached, []byte(bad))
		if err := fetchEngineAsset(env, asset.Name, paths[0]); err != nil {
			t.Fatal(err)
		}
		if got := requests.Load(); got != int32(i+2) {
			t.Fatalf("downloads after corruption %q = %d, want %d", bad, got, i+2)
		}
		assertFileContent(t, cached, content)
		assertFileContent(t, paths[0], content)
	}
}

func TestCachedAssetReleasesReaderOnPanic(t *testing.T) {
	manifest := newEngineAssetManifestFixture(t, "verified")
	asset := manifest.Assets[0]
	env := engineDownloadEnv{assetCacheDir: t.TempDir(), manifest: &manifest}
	mustWriteFile(t, filepath.Join(env.assetCacheDir, asset.CacheName()), []byte("verified"))
	var reader *runtimebundle.AcquiredFile
	defer func() {
		if got := recover(); got != "interrupted" {
			t.Fatalf("consumer panic = %v", got)
		}
		defer reader.Close()
		if _, err := reader.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("cache reader still open after panic: %v", err)
		}
	}()
	if err := env.withCachedAsset(asset.Name, func(file *runtimebundle.AcquiredFile, _ int64) error {
		reader = file
		panic("interrupted")
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEngineAssetCacheRejectsInvalidDownloads(t *testing.T) {
	manifest := newEngineAssetManifestFixture(t, "verified")
	asset := manifest.Assets[0]
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, "tampered")
	}))
	defer server.Close()
	env := engineDownloadEnv{assetCacheDir: t.TempDir(), urlPrefix: server.URL + "/", manifest: &manifest}
	dst := filepath.Join(t.TempDir(), asset.Name)
	mustWriteFile(t, dst, []byte("installed"))
	if err := fetchEngineAsset(env, asset.Name, dst); !errors.Is(err, runtimebundle.ErrDigestMismatch) {
		t.Fatalf("download error = %v, want digest mismatch", err)
	}
	if _, err := os.Stat(filepath.Join(env.assetCacheDir, asset.CacheName())); !os.IsNotExist(err) {
		t.Fatalf("invalid bytes published: %v", err)
	}
	// A non-file cache entry must not be overwritten or trigger a second download.
	mustMkdirAll(t, filepath.Join(env.assetCacheDir, asset.CacheName()))
	if err := fetchEngineAsset(env, asset.Name, dst); !errors.Is(err, runtimebundle.ErrUnsafeArchive) {
		t.Fatalf("directory in place of cached asset: %v", err)
	}
	if err := fetchEngineAsset(env, "unpublished.zip", dst); err == nil {
		t.Fatal("unlisted asset accepted")
	}
	manifest.Assets[0].Size = runtimebundle.MaxArchiveBytes + 1
	if err := fetchEngineAsset(env, asset.Name, dst); !errors.Is(err, runtimebundle.ErrArchiveLimit) {
		t.Fatalf("oversize asset error = %v", err)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("unlisted or oversize assets triggered requests: %d", got)
	}
	assertFileContent(t, dst, "installed")
}

func TestFetchEngineAssetRetriesInterruptedDownload(t *testing.T) {
	const payload = "0123456789"
	manifest := newEngineAssetManifestFixture(t, payload)
	asset := manifest.Assets[0]
	for _, mode := range []string{"cached", "refresh"} {
		t.Run(mode, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", "10")
				if requests.Add(1) == 1 {
					_, _ = io.WriteString(w, payload[:3])
					return
				}
				_, _ = io.WriteString(w, payload)
			}))
			defer server.Close()

			env := engineDownloadEnv{urlPrefix: server.URL + "/", manifest: &manifest}
			if mode == "cached" {
				env.assetCacheDir = t.TempDir()
			}
			dst := filepath.Join(t.TempDir(), asset.Name)
			mustWriteFile(t, dst, []byte("existing"))
			if err := fetchEngineAsset(env, asset.Name, dst); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatalf("interrupted download: %v", err)
			}
			assertFileContent(t, dst, "existing")
			if entries, err := os.ReadDir(filepath.Dir(dst)); err != nil || len(entries) != 1 {
				t.Fatalf("incomplete installation leaked files: %v, %v", entries, err)
			}
			if mode == "cached" {
				if _, err := os.Stat(filepath.Join(env.assetCacheDir, asset.CacheName())); !os.IsNotExist(err) {
					t.Fatalf("incomplete asset published: %v", err)
				}
			}
			if err := fetchEngineAsset(env, asset.Name, dst); err != nil {
				t.Fatal(err)
			}
			assertFileContent(t, dst, payload)
			if got := requests.Load(); got != 2 {
				t.Fatalf("download attempts = %d, want 2", got)
			}
		})
	}
}

func TestLoadEngineAssetManifestExplainsUnavailableRuntime(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	env := engineDownloadEnv{
		version:   release.DefaultRuntimeLock().RuntimeVersion,
		workDir:   t.TempDir(),
		urlPrefix: server.URL + "/",
	}
	err := loadEngineAssetManifest(&env)
	if err == nil {
		t.Fatal("expected missing runtime manifest to fail")
	}
	want := "locked runtime " + release.DefaultRuntimeLock().RuntimeReleaseTag() + " is unavailable: runtime-manifest.json returned 404 Not Found\n" +
		"Published-asset setup requires a complete runtime release.\n" +
		"Publish the locked runtime, or build from source with \"make dev MODE=normal\""
	if err.Error() != want {
		t.Fatalf("loadEngineAssetManifest error = %q, want %q", err, want)
	}
}

func TestLoadEngineAssetManifestKeepsNonNotFoundFailuresClosed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "temporary failure", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	env := engineDownloadEnv{
		version:   release.DefaultRuntimeLock().RuntimeVersion,
		workDir:   t.TempDir(),
		urlPrefix: server.URL + "/",
	}
	err := loadEngineAssetManifest(&env)
	if err == nil {
		t.Fatal("expected runtime manifest server failure")
	}
	if !strings.Contains(err.Error(), "download runtime manifest") || !strings.Contains(err.Error(), "503 Service Unavailable") {
		t.Fatalf("loadEngineAssetManifest error = %q, want original server failure", err)
	}
	if strings.Contains(err.Error(), "make dev") {
		t.Fatalf("server failure must not be classified as an unavailable release: %q", err)
	}
}

func TestLoadEngineAssetManifestRejectsOversizedDownload(t *testing.T) {
	tests := []struct {
		name    string
		handler http.Handler
	}{
		{
			name: "declared",
			handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Length", fmt.Sprint(maxRuntimeManifestBytes+1))
				w.WriteHeader(http.StatusOK)
			}),
		},
		{
			name: "chunked",
			handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusOK)
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				_, _ = io.Copy(w, strings.NewReader(strings.Repeat("x", int(maxRuntimeManifestBytes+1))))
			}),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(test.handler)
			defer server.Close()
			cacheDir := t.TempDir()
			manifestPath := filepath.Join(cacheDir, release.DefaultRuntimeLock().Manifest)
			if err := os.WriteFile(manifestPath, []byte("existing"), 0o644); err != nil {
				t.Fatal(err)
			}
			env := engineDownloadEnv{
				version: release.DefaultRuntimeLock().RuntimeVersion, workDir: cacheDir, urlPrefix: server.URL + "/",
			}
			if err := loadEngineAssetManifest(&env); !errors.Is(err, runtimebundle.ErrArchiveLimit) {
				t.Fatalf("loadEngineAssetManifest error = %v, want ErrArchiveLimit", err)
			}
			if data, err := os.ReadFile(manifestPath); err != nil || string(data) != "existing" {
				t.Fatalf("manifest content = %q, err = %v; want original content", data, err)
			}
			if matches, err := filepath.Glob(manifestPath + ".tmp-*"); err != nil || len(matches) != 0 {
				t.Fatalf("manifest temporary files = %v, err = %v", matches, err)
			}
		})
	}
}

func TestLoadEngineAssetManifestRejectsOversizedLocalFile(t *testing.T) {
	assetDir := t.TempDir()
	lock := release.DefaultRuntimeLock()
	manifestPath := filepath.Join(assetDir, lock.Manifest)
	file, err := os.Create(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(maxRuntimeManifestBytes + 1); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	env := engineDownloadEnv{version: lock.RuntimeVersion, workDir: t.TempDir(), assetDir: assetDir}
	if err := loadEngineAssetManifest(&env); !errors.Is(err, runtimebundle.ErrArchiveLimit) {
		t.Fatalf("loadEngineAssetManifest error = %v, want ErrArchiveLimit", err)
	}
}

func TestLoadEngineAssetManifestAcceptsSameVersionBuildMetadata(t *testing.T) {
	lock := release.DefaultRuntimeLock()
	assets := make([]release.RuntimeAsset, 0, len(lock.RequiredAssets))
	for _, name := range lock.RequiredAssets {
		assets = append(assets, release.RuntimeAsset{Name: name, Size: 1, SHA256: strings.Repeat("0", 64)})
	}
	manifest := release.RuntimeManifest{
		Schema:            release.RuntimeManifestSchema,
		RuntimeVersion:    lock.RuntimeVersion,
		RuntimeABI:        lock.RuntimeABI + 1,
		ReleaseRepository: "example/runtime",
		LockSHA256:        strings.Repeat("1", 64),
		Provenance: release.RuntimeProvenance{
			SPXCommit: strings.Repeat("2", 40), GodotCommit: strings.Repeat("3", 40), ModuleTree: strings.Repeat("4", 40),
			RuntimePackSourceSHA256: strings.Repeat("5", 64), BuildRecipeSHA256: strings.Repeat("6", 64), Toolchain: lock.Toolchain,
		},
		Assets: assets,
	}
	data, err := manifest.JSON()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(data)
	}))
	defer server.Close()

	env := engineDownloadEnv{
		version: lock.RuntimeVersion, workDir: t.TempDir(), urlPrefix: server.URL + "/",
	}
	if err := loadEngineAssetManifest(&env); err != nil {
		t.Fatalf("same-version manifest rejected stale build metadata: %v", err)
	}
	if env.manifest == nil || env.manifest.ReleaseRepository != "example/runtime" {
		t.Fatalf("loaded manifest = %#v", env.manifest)
	}
}

func TestLinkOrCopyFilePrefersHardLinkWhenAvailable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hard link behavior varies on Windows")
	}

	tempDir := t.TempDir()
	src := filepath.Join(tempDir, "src.bin")
	dst := filepath.Join(tempDir, "dst.bin")
	mustWriteFile(t, src, []byte("content"))

	if err := linkOrCopyFile(src, dst); err != nil {
		t.Fatalf("linkOrCopyFile returned error: %v", err)
	}

	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatalf("Stat(%s) returned error: %v", src, err)
	}
	dstInfo, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("Stat(%s) returned error: %v", dst, err)
	}
	if !os.SameFile(srcInfo, dstInfo) {
		t.Fatal("expected destination to be created as a hard link")
	}
}

func TestLinkOrCopyFilePreservesExistingHardLink(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src.bin")
	dst := filepath.Join(root, "dst.bin")
	mustWriteFile(t, src, []byte("content"))
	if err := os.Link(src, dst); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := linkOrCopyFile(src, dst); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, src, "content")
	assertFileContent(t, dst, "content")
}

func TestConcurrentTemplateReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows readers can prevent replacement of an open file")
	}
	root := t.TempDir()
	dst := filepath.Join(root, "templates", "linux_debug.x86_64")
	mustWriteFile(t, dst, []byte("first"))
	trees := []string{"first", "second"}
	var wg sync.WaitGroup
	for _, tree := range trees {
		src := filepath.Join(root, tree, "engine.zip")
		mustWriteFile(t, src, []byte(tree))
		wg.Go(func() {
			for range 16 {
				if err := linkOrCopyFile(src, dst); err != nil {
					t.Error(err)
					return
				}
				if data, err := os.ReadFile(dst); err != nil || (string(data) != "first" && string(data) != "second") {
					t.Errorf("incomplete template = %q, %v", data, err)
					return
				}
			}
		})
	}
	wg.Wait()
	for _, tree := range trees {
		assertFileContent(t, filepath.Join(root, tree, "engine.zip"), tree)
	}
}

func TestLinkOrCopyFileFallsBackToCopy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("cross-device fixture requires Linux shared memory")
	}
	dstDir, err := os.MkdirTemp("/dev/shm", "spx-link-copy-*")
	if err != nil {
		t.Skipf("shared memory unavailable: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dstDir) })
	src := filepath.Join(t.TempDir(), "source")
	mustWriteFile(t, src, []byte("preserved"))
	if err := os.Link(src, filepath.Join(dstDir, "probe")); err == nil {
		t.Skip("temporary directory and shared memory allow hard links")
	}
	dst := filepath.Join(dstDir, "destination")
	if err := linkOrCopyFile(src, dst); err != nil {
		t.Fatalf("copy fallback failed: %v", err)
	}
	assertFileContent(t, dst, "preserved")
	if err := os.WriteFile(dst, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	assertFileContent(t, src, "preserved")
}

func TestShouldRefreshPreparedAssetsDefaultsToGitHubActions(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "true")
	previous, ok := os.LookupEnv("SPX_PREPARE_FORCE_REFRESH")
	t.Cleanup(func() {
		if !ok {
			_ = os.Unsetenv("SPX_PREPARE_FORCE_REFRESH")
			return
		}
		_ = os.Setenv("SPX_PREPARE_FORCE_REFRESH", previous)
	})
	if err := os.Unsetenv("SPX_PREPARE_FORCE_REFRESH"); err != nil {
		t.Fatalf("Unsetenv returned error: %v", err)
	}

	if !ShouldRefreshPreparedAssets() {
		t.Fatal("expected GitHub Actions runs to refresh prepared assets by default")
	}
}

func TestShouldRefreshPreparedAssetsAllowsExplicitDisableInCI(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("SPX_PREPARE_FORCE_REFRESH", "0")

	if ShouldRefreshPreparedAssets() {
		t.Fatal("expected SPX_PREPARE_FORCE_REFRESH=0 to disable forced refresh in CI")
	}
}

func TestShouldRefreshPreparedAssetsAllowsExplicitEnableLocally(t *testing.T) {
	t.Setenv("GITHUB_ACTIONS", "")
	t.Setenv("SPX_PREPARE_FORCE_REFRESH", "1")

	if !ShouldRefreshPreparedAssets() {
		t.Fatal("expected SPX_PREPARE_FORCE_REFRESH=1 to force refresh locally")
	}
}

func TestPrepareWebAssetsRejectsInvalidInputs(t *testing.T) {
	if err := PrepareWebAssets(t.TempDir(), "unknown", ""); err == nil || !strings.Contains(err.Error(), "unsupported web-mode") {
		t.Fatalf("invalid mode: %v", err)
	}
	t.Setenv("SPX_BIN", "relative")
	if err := PrepareWebAssets(t.TempDir(), "normal", ""); err == nil || !strings.Contains(err.Error(), "SPX_BIN") {
		t.Fatalf("invalid installation: %v", err)
	}
}

func TestWebTemplateReuseRequiresReadableArchive(t *testing.T) {
	t.Setenv("SPX_PREPARE_FORCE_REFRESH", "0")
	env := newEngineDownloadFixture(t, "web")
	env.assetDir = ""
	path := filepath.Join(env.binDir, "gdspxtest_webpack.zip")
	mustWriteFile(t, path, []byte("truncated"))
	if !shouldDownloadWebTemplate(path, "") {
		t.Fatal("truncated Web template reused")
	}
	if err := writeZipFixture(path, map[string]string{"godot.js": "built"}); err != nil {
		t.Fatal(err)
	}
	if err := downloadWebAssets(env, "normal"); err != nil {
		t.Fatalf("offline reuse of local Web template: %v", err)
	}
}

func TestDownloadWebModeAssetNames(t *testing.T) {
	for _, tt := range []struct{ mode, release, cached string }{
		{"", "web.zip", "gdspxtest_webpack.zip"},
		{"normal", "web.zip", "gdspxtest_webpack.zip"},
		{"minigame", "web-minigame.zip", "gdspxtest_webminigame.zip"},
		{"miniprogram", "web-miniprogram.zip", "gdspxtest_webminiprogram.zip"},
	} {
		name := tt.mode
		if name == "" {
			name = "default"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			env := engineDownloadEnv{
				version: "test", platform: "web", assetDir: root,
				binDir: filepath.Join(root, "bin"), templateDir: filepath.Join(root, "templates"),
			}
			if err := os.WriteFile(filepath.Join(root, tt.release), []byte("template"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := downloadPlatformAssets(env, tt.mode, false); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(env.binDir, tt.cached))
			if err != nil || string(data) != "template" {
				t.Fatalf("cached template = %q, %v", data, err)
			}
			if _, err := os.Stat(env.templateDir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected Godot template directory: %v", err)
			}
			if entries, err := os.ReadDir(env.binDir); err != nil || len(entries) != 1 {
				t.Fatalf("unexpected web installation: %v, %v", entries, err)
			}
		})
	}
	for _, mode := range []string{"", "unknown"} {
		if err := downloadWebAssets(engineDownloadEnv{}, mode); err == nil || err.Error() != "unsupported web-mode: "+mode {
			t.Fatalf("mode %q error = %v", mode, err)
		}
	}
}

func TestDownloadHostRuntimeAssetsDesktopLifecycle(t *testing.T) {
	for _, tt := range []struct {
		platform, binaryPlatform, suffix string
		templates                        map[string]string
	}{
		{"linux", "linuxbsd", "", map[string]string{
			"linux_debug.x86_64": "debug", "linux_release.x86_64": "release",
		}},
		{"windows", "windows", ".exe", map[string]string{
			"windows_debug_x86_64.exe": "debug", "windows_debug_x86_64_console.exe": "debug",
			"windows_release_x86_64.exe": "release", "windows_release_x86_64_console.exe": "release",
		}},
		{"macos", "macos", "", map[string]string{"macos.zip": "templates"}},
	} {
		t.Run(tt.platform, func(t *testing.T) {
			t.Setenv("SPX_PREPARE_FORCE_REFRESH", "0")
			env := newEngineDownloadFixture(t, tt.platform)
			templateArchive := tt.platform + "-x86_64.zip"
			binaries := map[string]string{
				"godot." + tt.binaryPlatform + ".template_release.x86_64" + tt.suffix: "release",
			}
			want := map[string]string{
				filepath.Join(env.binDir, "gdspxrttest"+tt.suffix): "release",
				filepath.Join(env.binDir, "gdspxtest"+tt.suffix):   "editor",
			}
			if tt.platform != "macos" {
				binaries["godot."+tt.binaryPlatform+".template_debug.x86_64"+tt.suffix] = "debug"
				want[filepath.Join(env.binDir, "gdspxrtdbgtest"+tt.suffix)] = "debug"
			}
			for name, content := range tt.templates {
				want[filepath.Join(env.templateDir, name)] = content
			}
			writeAssets := func(revision string) {
				t.Helper()
				for name, files := range map[string]map[string]string{
					templateArchive:             binaries,
					"editor-" + templateArchive: {"godot." + tt.binaryPlatform + ".editor.x86_64" + tt.suffix: "editor"},
				} {
					contents := make(map[string]string, len(files))
					for name, content := range files {
						contents[name] = revision + " " + content
					}
					if err := writeZipFixture(filepath.Join(env.assetDir, name), contents); err != nil {
						t.Fatal(err)
					}
				}
				if tt.platform == "macos" {
					mustWriteFile(t, filepath.Join(env.assetDir, "macos.zip"), []byte(revision+" templates"))
				}
			}
			checkInstalled := func(revision string) {
				t.Helper()
				if err := downloadHostRuntimeAssets(env); err != nil {
					t.Fatalf("downloadHostRuntimeAssets(%s): %v", revision, err)
				}
				contents := make(map[string]string, len(want))
				for path, content := range want {
					contents[path] = revision + " " + content
				}
				assertEngineDownloadFiles(t, env, contents)
			}

			// A template failure must stop the host download before installing the editor.
			writeAssets("initial")
			if err := os.Remove(filepath.Join(env.assetDir, templateArchive)); err != nil {
				t.Fatal(err)
			}
			if err := downloadHostRuntimeAssets(env); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing template error = %v, want ErrNotExist", err)
			}
			assertEngineDownloadFiles(t, env, nil)

			writeAssets("initial")
			checkInstalled("initial")
			missing := filepath.Join(env.binDir, "gdspxrtdbgtest"+tt.suffix)
			if tt.platform == "macos" {
				missing = filepath.Join(env.templateDir, "macos.zip")
				if err := os.Remove(filepath.Join(env.assetDir, templateArchive)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Remove(missing); err != nil {
				t.Fatal(err)
			}
			checkInstalled("initial")
			if err := os.RemoveAll(env.assetDir); err != nil {
				t.Fatal(err)
			}
			if tt.platform != "macos" {
				// Recreate aliases from installed binaries without reading an archive.
				if err := os.RemoveAll(env.templateDir); err != nil {
					t.Fatal(err)
				}
			}
			checkInstalled("initial")

			writeAssets("refreshed")
			t.Setenv("SPX_PREPARE_FORCE_REFRESH", "1")
			checkInstalled("refreshed")
		})
	}
}

func TestWindowsTemplateInstallStopsAtBlockedAlias(t *testing.T) {
	t.Setenv("SPX_PREPARE_FORCE_REFRESH", "0")
	env := newEngineDownloadFixture(t, "windows")
	mustWriteFile(t, filepath.Join(env.binDir, "gdspxrtdbgtest.exe"), []byte("debug"))
	mustWriteFile(t, filepath.Join(env.binDir, "gdspxrttest.exe"), []byte("release"))
	blocked := filepath.Join(env.templateDir, "windows_debug_x86_64.exe")
	mustWriteFile(t, filepath.Join(blocked, "keep"), nil)

	err := downloadHostRuntimeAssets(env)
	var pathErr *os.PathError
	if !errors.As(err, &pathErr) || pathErr.Path != blocked {
		t.Fatalf("install error = %v, want filesystem error for %s", err, blocked)
	}
	entries, err := os.ReadDir(env.templateDir)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(blocked) {
		t.Fatalf("template directory after failure = %v, %v; want only the blocked alias", entries, err)
	}
}

func TestTemplateDownloadFailurePreservesInstalledAssets(t *testing.T) {
	for _, platform := range []string{"macos", "web"} {
		t.Run(platform, func(t *testing.T) {
			env := newEngineDownloadFixture(t, platform)
			t.Setenv("SPX_PREPARE_FORCE_REFRESH", "1")
			want := make(map[string]string)
			if platform == "macos" {
				if err := writeZipFixture(filepath.Join(env.assetDir, "macos-x86_64.zip"), map[string]string{
					"godot.macos.template_release.x86_64": "runtime",
				}); err != nil {
					t.Fatal(err)
				}
				want[filepath.Join(env.binDir, "gdspxrttest")] = "runtime"
				want[filepath.Join(env.templateDir, "macos.zip")] = "installed template"
			} else {
				want[filepath.Join(env.binDir, "gdspxtest_webpack.zip")] = "installed template"
				want[filepath.Join(env.templateDir, "web_debug.zip")] = "user template"
			}
			for path, content := range want {
				mustWriteFile(t, path, []byte(content))
			}
			if err := downloadPlatformAssets(env, "normal", false); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("missing template error = %v, want ErrNotExist", err)
			}
			assertEngineDownloadFiles(t, env, want)
		})
	}
}

func TestDownloadPlatformAssetsInstallsMobileTemplates(t *testing.T) {
	for _, platform := range []string{"android", "ios"} {
		t.Run(platform, func(t *testing.T) {
			env := newEngineDownloadFixture(t, platform)
			files := map[string]string{"template": "ios template"}
			if platform == "android" {
				files = map[string]string{
					"android_debug.apk": "debug", "android_release.apk": "release", "android_source.zip": "source",
				}
			}
			archive := filepath.Join(env.assetDir, platform+".zip")
			if err := writeZipFixture(archive, files); err != nil {
				t.Fatal(err)
			}
			want := make(map[string]string)
			if platform == "ios" {
				data, err := os.ReadFile(archive)
				if err != nil {
					t.Fatal(err)
				}
				want[filepath.Join(env.templateDir, "ios.zip")] = string(data)
			} else {
				for name, content := range files {
					want[filepath.Join(env.templateDir, name)] = content
				}
			}
			if err := downloadPlatformAssets(env, "", false); err != nil {
				t.Fatal(err)
			}
			assertEngineDownloadFiles(t, env, want)
			if _, err := os.Stat(archive); err != nil {
				t.Fatalf("source archive was removed: %v", err)
			}
		})
	}

	t.Run("unsupported platform", func(t *testing.T) {
		env := newEngineDownloadFixture(t, "unsupported")
		if err := downloadPlatformAssets(env, "", false); err == nil || err.Error() != "unsupported platform for engine download: unsupported" {
			t.Fatalf("unsupported platform error = %v", err)
		}
		assertEngineDownloadFiles(t, env, nil)
	})
}

func TestDownloadRuntimePackValidatesBeforeInstalling(t *testing.T) {
	for _, tt := range []struct {
		name, message string
		files         map[string]string
		wantErr       error
	}{
		{name: "complete bundle", files: map[string]string{"gdspxrt.pck": "new pack", "runtime.gdextension": "new extension"}},
		{name: "missing pack", files: map[string]string{"runtime.gdextension": "new extension"}, message: "missing gdspxrt.pck"},
		{name: "missing extension", files: map[string]string{"gdspxrt.pck": "new pack"}, message: "missing runtime.gdextension"},
		{name: "unsupported entry", files: map[string]string{"gdspxrt.pck": "new pack", "runtime.gdextension": "new extension", "extra.txt": "unexpected"}, message: "unsupported entry"},
		{name: "pack is a directory", files: map[string]string{"gdspxrt.pck/": "", "runtime.gdextension": "new extension"}, message: "unsupported entry"},
		{name: "invalid ZIP", wantErr: runtimebundle.ErrUnsafeArchive},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := newEngineDownloadFixture(t, "")
			archive := filepath.Join(env.assetDir, release.RuntimeAssetZipName)
			if tt.files == nil {
				mustWriteFile(t, archive, []byte("not a ZIP"))
			} else if err := writeZipFixture(archive, tt.files); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{
				filepath.Join(env.binDir, "gdspxrttest.pck"):     "old pack",
				filepath.Join(env.binDir, "runtime.gdextension"): "old extension",
			}
			for path, content := range want {
				mustWriteFile(t, path, []byte(content))
			}
			err := downloadRuntimePack(env)
			wantFailure := tt.message != "" || tt.wantErr != nil
			if (err != nil) != wantFailure {
				t.Fatalf("downloadRuntimePack error = %v, want failure = %v", err, wantFailure)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Errorf("downloadRuntimePack error = %v, want %v", err, tt.wantErr)
			}
			if tt.message != "" && !strings.Contains(err.Error(), tt.message) {
				t.Errorf("downloadRuntimePack error = %v, want %q", err, tt.message)
			}
			if !wantFailure {
				want[filepath.Join(env.binDir, "gdspxrttest.pck")] = "new pack"
				want[filepath.Join(env.binDir, "runtime.gdextension")] = "new extension"
			}
			assertEngineDownloadFiles(t, env, want)
			if _, err := os.Stat(archive); err != nil {
				t.Fatalf("source archive was removed: %v", err)
			}
		})
	}
}

func TestDownloadRuntimePackKeepsLocalArchiveInCache(t *testing.T) {
	env := newEngineDownloadFixture(t, "")
	env.assetDir = env.workDir
	archive := filepath.Join(env.assetDir, release.RuntimeAssetZipName)
	if err := writeZipFixture(archive, map[string]string{"gdspxrt.pck": "pack", "runtime.gdextension": "extension"}); err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := downloadRuntimePack(env); err != nil {
		t.Fatal(err)
	}
	assertEngineDownloadFiles(t, env, map[string]string{
		archive: string(input),
		filepath.Join(env.binDir, "gdspxrttest.pck"):     "pack",
		filepath.Join(env.binDir, "runtime.gdextension"): "extension",
	})
}

func TestDownloadRuntimePackPreservesInstalledFilesOnIOFailure(t *testing.T) {
	for _, failure := range []string{"unreadable archive", "read-only cache", "read-only install directory", "occupied extension destination", "occupied pack destination"} {
		t.Run(failure, func(t *testing.T) {
			env := newEngineDownloadFixture(t, "")
			archive := filepath.Join(env.assetDir, release.RuntimeAssetZipName)
			if err := writeZipFixture(archive, map[string]string{"gdspxrt.pck": "new pack", "runtime.gdextension": "new extension"}); err != nil {
				t.Fatal(err)
			}
			pack := filepath.Join(env.binDir, "gdspxrttest.pck")
			extension := filepath.Join(env.binDir, "runtime.gdextension")
			blockedDestination := false
			switch failure {
			case "occupied extension destination":
				extension = filepath.Join(extension, "keep")
				blockedDestination = true
			case "occupied pack destination":
				pack = filepath.Join(pack, "keep")
				blockedDestination = true
			}
			mustWriteFile(t, pack, []byte("old pack"))
			mustWriteFile(t, extension, []byte("old extension"))

			if !blockedDestination {
				if runtime.GOOS == "windows" || os.Geteuid() == 0 {
					t.Skip("requires POSIX permissions enforced for an unprivileged user")
				}
				path, mode := archive, os.FileMode(0)
				switch failure {
				case "read-only cache":
					path, mode = env.workDir, 0o500
				case "read-only install directory":
					path, mode = env.binDir, 0o500
				}
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, mode); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(path, info.Mode().Perm()) })
			}
			err := downloadRuntimePack(env)
			if err == nil || !blockedDestination && !errors.Is(err, os.ErrPermission) {
				t.Fatalf("installation error = %v, want %s", err, failure)
			}
			for path, want := range map[string]string{pack: "old pack", extension: "old extension"} {
				if data, err := os.ReadFile(path); err != nil || string(data) != want {
					t.Errorf("installed asset %s = %q, %v; want %q", path, data, err, want)
				}
			}
			if entries, err := os.ReadDir(env.workDir); err != nil || len(entries) != 0 {
				t.Errorf("failed installation left cache files: %v, %v", entries, err)
			}
			if entries, err := os.ReadDir(env.binDir); err != nil || len(entries) != 2 {
				t.Errorf("failed installation left destination files: %v, %v", entries, err)
			}
			if _, err := os.Stat(archive); err != nil {
				t.Errorf("local source archive was removed: %v", err)
			}
		})
	}
}

func TestEngineAssetEntryPointsUseLocalReleaseArtifacts(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("release preparation fixture requires Linux or macOS")
	}
	for _, operation := range []string{"runtime", "skip runtime pack", "editor", "linux pack", "ios command"} {
		t.Run(operation, func(t *testing.T) {
			if operation == "linux pack" && (runtime.GOOS != "linux" || runtime.GOARCH != "amd64") {
				t.Skip("Linux runtime pack requires linux/amd64")
			}
			root := isolateEngineEnvironment(t)
			// Asset installation supports an explicit target regardless of the host.
			t.Setenv("PLATFORM", "linux")
			t.Chdir(root)
			assets := filepath.Join(root, "assets")
			mustMkdirAll(t, assets)
			env, err := prepareEngineDownloadEnv(root, "linux", assets, true)
			if err != nil {
				t.Fatal(err)
			}
			archives := map[string]map[string]string{
				"linux-" + env.arch + ".zip": {
					"godot.linuxbsd.template_release." + env.arch: "runtime",
					"godot.linuxbsd.template_debug." + env.arch:   "debug",
				},
				"editor-linux-" + env.arch + ".zip": {"godot.linuxbsd.editor." + env.arch: "editor"},
				release.RuntimeAssetZipName:         {"gdspxrt.pck": "pack", "runtime.gdextension": "extension"},
			}
			for archive, files := range archives {
				if operation == "linux pack" && !strings.HasPrefix(archive, "editor-") {
					continue
				}
				if err := writeZipFixture(filepath.Join(assets, archive), files); err != nil {
					t.Fatal(err)
				}
			}
			mustWriteFile(t, filepath.Join(assets, "ios.zip"), []byte("ios"))
			want := map[string]string{}
			cfg := DownloadConfig{Runtime: true, AssetDir: "assets", SameRunArtifacts: true}
			switch operation {
			case "editor":
				err = PrepareHostEditorAsset(root, "assets")
			case "linux pack":
				t.Setenv("PLATFORM", "web") // Release packs always use the Linux host editor.
				err = PrepareLinuxRuntimePackAssets(root, "assets")
			case "ios command":
				err = Run([]string{"download", "--platform", "ios", "--asset-dir", "assets", "--same-run-artifacts"})
				want[filepath.Join(env.templateDir, "ios.zip")] = "ios"
			default:
				cfg.SkipRuntimePack = operation == "skip runtime pack"
				err = DownloadEngineAssets(cfg, root)
			}
			if err != nil {
				t.Fatal(err)
			}
			if operation != "ios command" {
				want[filepath.Join(env.binDir, "gdspx"+env.version)] = "editor"
				if operation != "editor" && operation != "linux pack" {
					want[filepath.Join(env.binDir, "gdspxrt"+env.version)] = "runtime"
					want[filepath.Join(env.binDir, "gdspxrtdbg"+env.version)] = "debug"
					want[filepath.Join(env.templateDir, "linux_release."+env.arch)] = "runtime"
					want[filepath.Join(env.templateDir, "linux_debug."+env.arch)] = "debug"
				}
			}
			if operation == "runtime" {
				want[filepath.Join(env.binDir, "gdspxrt"+env.version+".pck")] = "pack"
				want[filepath.Join(env.binDir, "runtime.gdextension")] = "extension"
			}
			assertEngineDownloadFiles(t, env, want)
			if operation != "runtime" {
				return
			}

			// A partial artifact download must fail even with a complete prior installation.
			t.Setenv("SPX_PREPARE_FORCE_REFRESH", "true")
			for archive, files := range archives {
				path := filepath.Join(assets, archive)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				err := DownloadEngineAssets(cfg, root)
				if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), archive) {
					t.Fatalf("missing %s: got %v, want local file not found", archive, err)
				}
				if err := writeZipFixture(path, files); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestPrepareLinuxRuntimePackAssetsRejectsInvalidInputs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		want := fmt.Sprintf("preparing Linux runtime packs requires linux/amd64, got %s/%s", runtime.GOOS, runtime.GOARCH)
		if err := PrepareLinuxRuntimePackAssets(root, "assets"); err == nil || err.Error() != want {
			t.Fatalf("unsupported host error = %v, want %q", err, want)
		}
		return
	}
	for _, assets := range []string{"", " \t\n"} {
		want := "preparing Linux runtime packs requires an engine asset directory"
		if err := PrepareLinuxRuntimePackAssets(root, assets); err == nil || err.Error() != want {
			t.Errorf("asset directory %q: error = %v, want %q", assets, err, want)
		}
	}
}

func TestEngineAssetEntryPointsFailBeforeInstalling(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("release preparation fixture requires Linux or macOS")
	}
	for _, entry := range []struct {
		name string
		run  func(root, assets string) error
	}{
		{"download", func(root, assets string) error {
			return DownloadEngineAssets(DownloadConfig{Runtime: true, AssetDir: assets, SameRunArtifacts: true}, root)
		}},
		{"editor", PrepareHostEditorAsset},
		{"linux pack", PrepareLinuxRuntimePackAssets},
	} {
		for _, failure := range []string{"environment", "asset directory", "manifest", "missing binary"} {
			t.Run(entry.name+"/"+failure, func(t *testing.T) {
				if entry.name == "linux pack" && (runtime.GOOS != "linux" || runtime.GOARCH != "amd64") {
					t.Skip("Linux runtime pack requires linux/amd64")
				}
				root := isolateEngineEnvironment(t)
				assets := filepath.Join(root, "assets")
				mustMkdirAll(t, assets)
				want := "not found"
				switch failure {
				case "environment":
					mustWriteFile(t, filepath.Join(root, ".spx"), []byte("blocked"))
					want = "not a directory"
				case "asset directory":
					assets = filepath.Join(root, "missing")
					want = "open engine asset directory"
				case "manifest":
					mustWriteFile(t, filepath.Join(assets, release.DefaultRuntimeLock().Manifest), []byte("malformed"))
					want = "invalid character"
				}
				if err := entry.run(root, assets); err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("entry-point error = %v, want %q", err, want)
				}
			})
		}
	}
	for _, sameRun := range []bool{false, true} {
		t.Run(fmt.Sprint("missing manifest and pack/same-run=", sameRun), func(t *testing.T) {
			root := isolateEngineEnvironment(t)
			t.Setenv("PLATFORM", "linux")
			assets := filepath.Join(root, "assets")
			mustMkdirAll(t, assets)
			env, err := prepareEngineDownloadEnv(root, "linux", assets, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"gdspx", "gdspxrt", "gdspxrtdbg"} {
				mustWriteFile(t, filepath.Join(env.binDir, name+env.version), []byte("cached"))
			}
			preserved := map[string]string{
				filepath.Join(env.binDir, "gdspxrt"+env.version+".pck"): "installed pack",
				filepath.Join(env.binDir, "runtime.gdextension"):        "installed extension",
			}
			for path, data := range preserved {
				mustWriteFile(t, path, []byte(data))
			}
			err = DownloadEngineAssets(DownloadConfig{Runtime: true, AssetDir: assets, SameRunArtifacts: sameRun}, root)
			want := release.DefaultRuntimeLock().Manifest
			if sameRun {
				want = "download runtime asset bundle"
			}
			if err == nil || !strings.Contains(err.Error(), want) || !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("download error = %v, want missing %s", err, want)
			}
			for path, want := range preserved {
				if data, err := os.ReadFile(path); err != nil || string(data) != want {
					t.Errorf("installed asset changed: %q, %v; want %q", data, err, want)
				}
			}
		})
	}
	t.Run("invalid environment", func(t *testing.T) {
		root := isolateEngineEnvironment(t)
		t.Setenv("PLATFORM", "invalid")
		if _, err := prepareEngineDownloadEnv(root, "", "", false); err == nil || !strings.Contains(err.Error(), "unsupported platform") {
			t.Fatalf("environment error = %v", err)
		}
		if err := DownloadEngineAssets(DownloadConfig{}, root); err == nil {
			t.Fatal("download ignored environment resolution error")
		}
	})
}

func TestDownloadSizeFormatting(t *testing.T) {
	for _, tt := range []struct {
		size int64
		want string
	}{{0, "0B"}, {1023, "1023B"}, {1024, "1.0KB"}, {1536, "1.5KB"}, {1 << 20, "1.0MB"}, {1 << 30, "1.0GB"}} {
		if got := formatDownloadSize(tt.size); got != tt.want {
			t.Fatalf("formatDownloadSize(%d)=%q,want %q", tt.size, got, tt.want)
		}
	}
	if err := streamDownload(t.Context(), "unused", io.Discard, 0); err == nil || !strings.Contains(err.Error(), "invalid download size limit") {
		t.Fatalf("zero limit=%v", err)
	}
}

func TestTemplateReplacementReadOnlyParent(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires unprivileged Unix permissions")
	}
	src := filepath.Join(t.TempDir(), "new")
	dst := filepath.Join(t.TempDir(), "installed")
	mustWriteFile(t, src, []byte("new"))
	mustWriteFile(t, dst, []byte("previous"))
	if err := os.Chmod(filepath.Dir(dst), 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Dir(dst), 0o755) })
	if err := linkOrCopyFile(src, dst); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("replace read-only template: %v", err)
	}
	assertFileContent(t, dst, "previous")
}

func TestLocalAssetLinkFailures(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source")
	mustWriteFile(t, src, []byte("preserved"))
	if err := linkOrCopyFile(src, src); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(root, "blocker")
	mustWriteFile(t, blocker, nil)
	if err := linkOrCopyFile(src, filepath.Join(blocker, "target")); err == nil {
		t.Fatal("invalid destination parent accepted")
	}
	occupied := filepath.Join(root, "occupied")
	mustWriteFile(t, filepath.Join(occupied, "keep"), []byte("preserved"))
	if err := linkOrCopyFile(src, occupied); err == nil {
		t.Fatal("nonempty destination directory accepted")
	}
	dst := filepath.Join(root, "output")
	mustWriteFile(t, dst, []byte("previous"))
	if err := linkOrCopyFile(filepath.Join(root, "missing"), dst); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing link source=%v", err)
	}
	assertFileContent(t, dst, "previous")
	if runtime.GOOS != "windows" {
		if err := linkOrCopyFile(occupied, filepath.Join(root, "directory-copy")); err == nil {
			t.Fatal("directory source accepted")
		}
	}
	assertFileContent(t, src, "preserved")
	env := newEngineDownloadFixture(t, "")
	env.version = "unknown"
	if err := loadEngineAssetManifest(&env); err == nil || !strings.Contains(err.Error(), "resolve runtime lock") {
		t.Fatalf("unknown lock=%v", err)
	}
	if err := fetchEngineAsset(env, "asset.zip", filepath.Join(blocker, "asset")); err == nil {
		t.Fatal("blocked fetch destination accepted")
	}
}

func writeRawZipFixture(t *testing.T, declaredSize uint64) string {
	t.Helper()
	dataSize := declaredSize/runtimebundle.MaxCompressionRatio + 1
	data := make([]byte, int(dataSize))
	zipPath := filepath.Join(t.TempDir(), "archive.zip")
	output, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(output)
	entry, err := writer.CreateRaw(&zip.FileHeader{
		Name:               "editor",
		Method:             zip.Store,
		CRC32:              crc32.ChecksumIEEE(data),
		CompressedSize64:   uint64(len(data)),
		UncompressedSize64: declaredSize,
	})
	if err != nil {
		_ = output.Close()
		t.Fatal(err)
	}
	if _, err := entry.Write(data); err != nil {
		_ = output.Close()
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		_ = output.Close()
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
	return zipPath
}

func newEngineDownloadFixture(t *testing.T, platform string) engineDownloadEnv {
	t.Helper()
	root := t.TempDir()
	env := engineDownloadEnv{
		version: "test", platform: platform, arch: "x86_64",
		assetDir: filepath.Join(root, "assets"), workDir: filepath.Join(root, "cache"),
		binDir: filepath.Join(root, "bin"), templateDir: filepath.Join(root, "templates"),
	}
	for _, dir := range []string{env.assetDir, env.workDir, env.binDir, env.templateDir} {
		mustMkdirAll(t, dir)
	}
	return env
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	if data, err := os.ReadFile(path); err != nil || string(data) != want {
		t.Errorf("%s = %q, %v, want %q", path, data, err, want)
	}
}

func assertEngineDownloadFiles(t *testing.T, env engineDownloadEnv, want map[string]string) {
	t.Helper()
	counts := make(map[string]int)
	for path, content := range want {
		counts[filepath.Dir(path)]++
		assertFileContent(t, path, content)
	}
	for _, dir := range []string{env.workDir, env.binDir, env.templateDir} {
		entries, err := os.ReadDir(dir)
		if dir == env.workDir && errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || len(entries) != counts[dir] {
			t.Errorf("directory %s = %v, err = %v; want %d files and no temporary artifacts", dir, entries, err, counts[dir])
		}
	}
}
