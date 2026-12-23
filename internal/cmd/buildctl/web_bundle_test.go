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

package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

func TestSetupWebBundleInstallsOnce(t *testing.T) {
	for _, source := range []string{"same-run", "published"} {
		for _, mode := range []string{"normal", "minigame", "miniprogram"} {
			t.Run(source+"/"+mode, func(t *testing.T) {
				root, assets := newWebBundleFixture(t)
				takeRequests := serveWebBundleAssets(t, assets)
				assetDir := assets
				if source == "published" {
					writeWebBundleManifest(t, assets)
					assetDir = ""
				} else {
					t.Setenv("SPX_RUNTIME_CACHE", "ignored-for-local-inputs")
				}
				runner := &setupTestRunner{t: t, root: root}
				if err := setupAssets(setupConfig{target: "web", mode: mode, assetDir: assetDir, exportBundle: true}, runner); err != nil {
					t.Fatal(err)
				}
				wantScripts := [][]string{{"cmd/spx/install.sh", "--web", "--no-embed-runtime"}}
				if !reflect.DeepEqual(runner.scripts, wantScripts) {
					t.Fatalf("installations = %v, want exactly %v", runner.scripts, wantScripts)
				}
				spec, err := webmode.Lookup(mode)
				if err != nil {
					t.Fatal(err)
				}
				if want := []string{"exporttemplateweb", spec.ExportCommand}; !reflect.DeepEqual(runner.commands, want) {
					t.Fatalf("exports = %v, want %v", runner.commands, want)
				}
				bundle, err := zip.OpenReader(filepath.Join(root, spec.ExportZip))
				if err != nil {
					t.Fatal(err)
				}
				defer bundle.Close()
				if len(bundle.File) != 1 || bundle.File[0].Name != "index.html" {
					t.Fatalf("unexpected bundle contents: %v", bundle.File)
				}
				lock := release.DefaultRuntimeLock()
				cached := spec.TemplatePath(spxpath.WorktreeBin(root), lock.RuntimeVersion)
				if content, err := os.ReadFile(cached); err != nil || string(content) != spec.ReleaseTemplate {
					t.Fatalf("selected Web template = %q, %v", content, err)
				}
				requests := takeRequests()
				if source == "same-run" && len(requests) != 0 {
					t.Fatalf("same-run assets made published requests: %v", requests)
				}
				if source == "published" && (!slices.Contains(requests, lock.Manifest) || !slices.Contains(requests, spec.ReleaseTemplate)) {
					t.Fatalf("published asset requests = %v", requests)
				}
			})
		}
	}
}

func TestSetupWebSharesDownloadsAcrossWorktrees(t *testing.T) {
	_, assets := newWebBundleFixture(t)
	writeWebBundleManifest(t, assets)
	takeRequests := serveWebBundleAssets(t, assets)
	cache := t.TempDir()
	lock := release.DefaultRuntimeLock()
	spec, err := webmode.Lookup("normal")
	if err != nil {
		t.Fatal(err)
	}
	setup := func(cache, refresh string) []string {
		t.Helper()
		worktree := newBuildctlFixture(t)
		t.Setenv("SPX_RUNTIME_CACHE", cache)
		t.Setenv("SPX_PREPARE_FORCE_REFRESH", refresh)
		runner := &setupTestRunner{t: t, root: worktree}
		if err := setupAssets(setupConfig{target: "web", mode: webmode.Normal, exportBundle: true}, runner); err != nil {
			t.Fatal(err)
		}
		requests := takeRequests()
		if len(requests) == 0 || requests[0] != lock.Manifest || slices.Contains(requests[1:], lock.Manifest) {
			t.Fatalf("expected one manifest before all assets, got %v", requests)
		}
		want, err := os.ReadFile(filepath.Join(assets, spec.ReleaseTemplate))
		if err != nil {
			t.Fatal(err)
		}
		dst := spec.TemplatePath(spxpath.WorktreeBin(worktree), lock.RuntimeVersion)
		if data, err := os.ReadFile(dst); err != nil || !bytes.Equal(data, want) {
			t.Fatalf("installed template = %q, %v, want %q", data, err, want)
		}
		return requests[1:]
	}

	cold := setup(cache, "0")
	if len(cold) < 2 || !slices.Contains(cold, spec.ReleaseTemplate) {
		t.Fatalf("expected editor and template downloads, got %v", cold)
	}
	if got := setup(cache, "0"); len(got) != 0 {
		t.Fatalf("second worktree downloaded %v", got)
	}
	if got := setup(cache, "1"); !slices.Equal(got, cold) {
		t.Fatalf("forced refresh downloaded %v, want %v", got, cold)
	}
	if got := setup(t.TempDir(), "0"); !slices.Equal(got, cold) {
		t.Fatalf("isolated cache downloaded %v, want %v", got, cold)
	}

	mustWriteFile(t, filepath.Join(assets, spec.ReleaseTemplate), []byte("updated"))
	writeWebBundleManifest(t, assets)
	if got := setup(cache, "0"); !slices.Equal(got, []string{spec.ReleaseTemplate}) {
		t.Fatalf("changed manifest downloaded %v, want only %s", got, spec.ReleaseTemplate)
	}
}

func TestPrepareWebAssetsRestoresOnlyMissingInputs(t *testing.T) {
	root, assets := newWebBundleFixture(t)
	lock := release.DefaultRuntimeLock()
	env, err := shared.ResolveBuildEnvironment(root, "")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := webmode.Lookup(webmode.Normal)
	if err != nil {
		t.Fatal(err)
	}
	editor := spxpath.Executable(env.BinDir, "gdspx"+env.Version)
	template := spec.TemplatePath(env.BinDir, env.Version)
	published := filepath.Join(assets, spec.ReleaseTemplate)
	index := filepath.Join(root, "index.html")
	mustWriteFile(t, index, []byte("<html></html>"))
	if err := fileutil.WriteNamedZip(published, map[string]string{"index.html": index}); err != nil {
		t.Fatal(err)
	}
	writeWebBundleManifest(t, assets)
	takeRequests := serveWebBundleAssets(t, assets)
	prepare := func(want ...string) {
		t.Helper()
		if err := engine.PrepareWebAssets(root, webmode.Normal, ""); err != nil {
			t.Fatal(err)
		}
		if requests := takeRequests(); !slices.Equal(requests, want) {
			t.Fatalf("asset requests = %v, want %v", requests, want)
		}
	}

	// A Web target still needs the host editor, never global Godot templates.
	t.Setenv("PLATFORM", "web")
	mustWriteFile(t, env.TemplateDir, []byte("unavailable"))

	// Independent worktrees check their own manifests but share both downloads.
	var group sync.WaitGroup
	for _, dir := range []string{root, t.TempDir()} {
		group.Go(func() {
			if err := engine.PrepareWebAssets(dir, webmode.Normal, ""); err != nil {
				t.Errorf("prepare %s: %v", dir, err)
			}
		})
	}
	group.Wait()
	want := []string{lock.Manifest, lock.Manifest, "editor-" + env.Platform + "-" + env.Arch + ".zip", spec.ReleaseTemplate}
	requests := takeRequests()
	slices.Sort(want)
	slices.Sort(requests)
	if !slices.Equal(requests, want) {
		t.Fatalf("parallel requests = %v, want %v", requests, want)
	}
	prepare() // Both inputs are usable offline.

	mustWriteFile(t, editor, []byte("local editor"))
	mustWriteFile(t, template, []byte("broken zip"))
	prepare(lock.Manifest)
	if data, err := os.ReadFile(editor); err != nil || string(data) != "local editor" {
		t.Fatalf("local editor replaced: %q, %v", data, err)
	}
	prepare()

	if err := fileutil.WriteNamedZip(template, map[string]string{"local": editor}); err != nil {
		t.Fatal(err)
	}
	local, err := os.ReadFile(template)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(editor); err != nil {
		t.Fatal(err)
	}
	prepare(lock.Manifest)
	if data, err := os.ReadFile(template); err != nil || !bytes.Equal(local, data) {
		t.Fatalf("local template replaced: %v", err)
	}
	prepare()

	// A cached archive is unusable if this invocation cannot verify its manifest.
	mustWriteFile(t, filepath.Join(assets, lock.Manifest), []byte("invalid"))
	prepare()
	if err := os.Remove(editor); err != nil {
		t.Fatal(err)
	}
	if err := engine.PrepareWebAssets(root, webmode.Normal, ""); err == nil {
		t.Fatal("reused a stale release manifest")
	}
	if _, err := os.Stat(editor); !os.IsNotExist(err) {
		t.Fatalf("editor installed with unverified manifest: %v", err)
	}
}

func TestPrepareWebAssetsStopsAtInvalidEditor(t *testing.T) {
	root, assets := newWebBundleFixture(t)
	env, err := shared.ResolveBuildEnvironment(root, "")
	if err != nil {
		t.Fatal(err)
	}
	archive := "editor-" + env.Platform + "-" + env.Arch + ".zip"
	mustWriteFile(t, filepath.Join(assets, archive), []byte("invalid editor archive"))
	writeWebBundleManifest(t, assets)
	requests := serveWebBundleAssets(t, assets)
	if err := engine.PrepareWebAssets(root, webmode.Normal, ""); err == nil {
		t.Fatal("installed invalid editor archive")
	}
	if got := requests(); !slices.Equal(got, []string{release.DefaultRuntimeLock().Manifest, archive}) {
		t.Fatalf("unexpected requests after editor failure: %v", got)
	}
	if entries, err := os.ReadDir(env.BinDir); err != nil || len(entries) != 0 {
		t.Fatalf("partial installation: %v, %v", entries, err)
	}
}

func TestSetupWebRejectsRelativeCacheBeforeDownloading(t *testing.T) {
	root, assets := newWebBundleFixture(t)
	takeRequests := serveWebBundleAssets(t, assets)
	t.Setenv("SPX_RUNTIME_CACHE", "relative")
	err := setupAssets(setupConfig{target: "web", mode: webmode.Normal, exportBundle: true}, &setupTestRunner{t: t, root: root})
	requests := takeRequests()
	if err == nil || !strings.Contains(err.Error(), "SPX_RUNTIME_CACHE") || len(requests) != 0 {
		t.Fatalf("cache error = %v, requests = %v", err, requests)
	}
}

func TestSetupWebBundleStopsOnFailure(t *testing.T) {
	for _, stage := range []string{"download", "install", "exporttemplateweb", "exportweb"} {
		t.Run(stage, func(t *testing.T) {
			root, assets := newWebBundleFixture(t)
			failure := errors.New("fixture failure")
			runner := &setupTestRunner{t: t, root: root}
			var wantCommands []string
			wantInstalls := 1
			switch stage {
			case "download":
				if err := os.Remove(filepath.Join(assets, "web.zip")); err != nil {
					t.Fatal(err)
				}
				wantInstalls = 0
			case "install":
				runner.scriptErr = failure
			case "exporttemplateweb":
				runner.commandErrors = map[string]error{stage: failure}
				wantCommands = []string{stage}
			case "exportweb":
				runner.commandErrors = map[string]error{stage: failure}
				wantCommands = []string{"exporttemplateweb", stage}
			}
			err := setupAssets(setupConfig{target: "web", mode: "normal", assetDir: assets, exportBundle: true}, runner)
			if err == nil || (stage != "download" && !errors.Is(err, failure)) {
				t.Fatalf("error = %v, want failure at %s", err, stage)
			}
			if len(runner.scripts) != wantInstalls || !reflect.DeepEqual(runner.commands, wantCommands) {
				t.Fatalf("installations = %v, exports = %v", runner.scripts, runner.commands)
			}
			if _, err := os.Stat(filepath.Join(root, "spx_web.zip")); !os.IsNotExist(err) {
				t.Fatalf("failed build produced a bundle: %v", err)
			}
		})
	}
}

func newWebBundleFixture(t *testing.T) (root, assets string) {
	t.Helper()
	root = newBuildctlFixture(t)
	t.Setenv("SPX_RUNTIME_CACHE", t.TempDir())
	assets = filepath.Join(root, "assets")
	lock := release.DefaultRuntimeLock()
	for _, name := range lock.RequiredAssets {
		mustWriteFile(t, filepath.Join(assets, name), []byte(name))
	}
	env, err := shared.ResolveBuildEnvironment(root, "")
	if err != nil {
		t.Fatal(err)
	}
	platform := env.Platform
	if platform == "linux" {
		platform = "linuxbsd"
	}
	binary := "godot." + platform + ".editor." + env.Arch
	if platform == "windows" {
		binary += ".exe"
	}
	binaryPath := filepath.Join(root, binary)
	mustWriteFile(t, binaryPath, []byte("editor"))
	archive := filepath.Join(assets, "editor-"+env.Platform+"-"+env.Arch+".zip")
	if err := fileutil.WriteNamedZip(archive, map[string]string{binary: binaryPath}); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(root, "cmd", "spx", "template", "project", "runtime.gdextension.txt"), []byte("extension"))
	return root, assets
}

func writeWebBundleManifest(t *testing.T, assets string) {
	t.Helper()
	lock := release.DefaultRuntimeLock()
	var inputs []release.RuntimeAssetInput
	for _, name := range lock.RequiredAssets {
		inputs = append(inputs, release.RuntimeAssetInput{Name: name, Path: filepath.Join(assets, name)})
	}
	manifest, err := release.GenerateRuntimeManifest(lock, release.RuntimeProvenance{
		SPXCommit: strings.Repeat("1", 40), GodotCommit: lock.Godot.Commit,
		ModuleTree: strings.Repeat("2", 40), RuntimePackSourceSHA256: strings.Repeat("3", 64),
		BuildRecipeSHA256: strings.Repeat("4", 64), Toolchain: lock.Toolchain,
	}, inputs)
	if err != nil {
		t.Fatal(err)
	}
	if err := release.WriteRuntimeManifest(filepath.Join(assets, lock.Manifest), manifest); err != nil {
		t.Fatal(err)
	}
}

type webBundleTransport func(*http.Request) (*http.Response, error)

func (f webBundleTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// serveWebBundleAssets returns a function that drains the recorded requests.
func serveWebBundleAssets(t *testing.T, assets string) func() []string {
	t.Helper()
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	var mu sync.Mutex
	var requests []string
	http.DefaultTransport = webBundleTransport(func(req *http.Request) (*http.Response, error) {
		lock := release.DefaultRuntimeLock()
		name := strings.TrimPrefix(req.URL.String(), lock.RuntimeAssetDownloadURL(""))
		if filepath.Base(name) != name {
			return nil, fmt.Errorf("unexpected asset request: %s", req.URL)
		}
		mu.Lock()
		requests = append(requests, name)
		mu.Unlock()
		data, err := os.ReadFile(filepath.Join(assets, name))
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data)), Request: req}, nil
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		batch := requests
		requests = nil
		return batch
	}
}
