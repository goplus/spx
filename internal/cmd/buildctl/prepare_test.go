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
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/release"
)

func TestPreviewSetupRepairsOnlyMissingComponents(t *testing.T) {
	cfg := setupConfig{target: "preview", mode: webmode.Normal}
	spec, err := webmode.Lookup(cfg.mode)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"ready", "browser file", "missing interpreter", "local template", "published template", "export failure"} {
		t.Run(scenario, func(t *testing.T) {
			root, assets := newWebBundleFixture(t)
			takeRequests := serveWebBundleAssets(t, assets)
			runner := &setupTestRunner{t: t, root: root}
			bin := spxpath.WorktreeBin(root)
			version := release.DefaultRuntimeLock().RuntimeVersion
			web := spxpath.WebRuntimeDir(bin, version, cfg.mode)
			wasm := filepath.Join(bin, "ispx.wasm")
			mustWriteFile(t, wasm, []byte("installed"))
			mustWriteFile(t, wasm+".br", []byte("compressed"))
			for _, name := range webmode.InterpreterFiles(cfg.mode) {
				mustWriteFile(t, filepath.Join(bin, "ispx", name), []byte("script"))
			}

			var exports []string
			var failure error
			switch scenario {
			case "ready", "browser file", "missing interpreter":
				// A complete export needs neither an editor nor its template ZIP.
				for _, name := range []string{"engine.html", "engine.js", "engine.wasm", "engine.zip"} {
					mustWriteFile(t, filepath.Join(web, name), []byte("engine"))
				}
				if scenario == "browser file" {
					omitPreviewRunner(t, root, bin)
				} else if scenario == "missing interpreter" {
					if err := os.Remove(wasm); err != nil {
						t.Fatal(err)
					}
					// No Go toolchain is available. Preserve the working Web export.
					failure = exec.ErrNotFound
				}
			case "local template", "export failure":
				editor := spxpath.Executable(bin, "gdspx"+version)
				mustWriteFile(t, editor, []byte("local editor"))
				if err := fileutil.WriteNamedZip(spec.TemplatePath(bin, version), map[string]string{"engine.wasm": editor}); err != nil {
					t.Fatal(err)
				}
				exports = []string{"exporttemplateweb"}
				if scenario == "export failure" {
					mustWriteFile(t, filepath.Join(web, "engine.html"), []byte("previous"))
					failure = errors.New("export failed")
					runner.commandErrors = map[string]error{"exporttemplateweb": failure}
				}
			case "published template":
				writeWebBundleManifest(t, assets)
				exports = []string{"exporttemplateweb"}
			}

			t.Setenv("PATH", bin)
			if err := setupAssets(cfg, runner); !errors.Is(err, failure) {
				t.Fatalf("setup preview = %v, want %v", err, failure)
			}
			if len(runner.scripts) != 0 || !slices.Equal(runner.commands, exports) {
				t.Fatalf("unexpected installs %v or exports %v", runner.scripts, runner.commands)
			}
			requests := takeRequests()
			if scenario == "published template" {
				if !slices.Contains(requests, spec.ReleaseTemplate) {
					t.Fatalf("missing Web template request: %v", requests)
				}
			} else if len(requests) != 0 {
				t.Fatalf("unexpected downloads: %v", requests)
			}
			if scenario == "export failure" {
				if got, err := os.ReadFile(filepath.Join(web, "engine.html")); err != nil || string(got) != "previous" {
					t.Fatalf("lost previous page: %q, %v", got, err)
				}
			} else if err := spxpath.CheckWebRuntime(web); err != nil {
				t.Fatal(err)
			}
			if err := spxpath.CheckRuntimeFiles(spxpath.BrowserFiles(filepath.Join(bin, "ispx"), cfg.mode)...); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(wasm + ".br"); err != nil || string(got) != "compressed" {
				t.Fatalf("replaced compressed interpreter: %q, %v", got, err)
			}
		})
	}
}

// Allow the loader lookup, but fail any attempt to recompile WASM.
func omitPreviewRunner(t *testing.T, root, bin string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell fixture for go env")
	}
	if err := os.Remove(filepath.Join(bin, "ispx", "runner.html")); err != nil {
		t.Fatal(err)
	}
	writeBuildctlTool(t, filepath.Join(bin, "go"), `test "$*" = "env GOROOT" || exit 19
echo "$PWD"`)
	mustWriteFile(t, filepath.Join(root, "lib/wasm/wasm_exec.js"), []byte("loader"))
	for _, name := range webmode.InterpreterFiles(webmode.Normal) {
		mustWriteFile(t, filepath.Join(root, "cmd/ispx/web", name), []byte("source"))
	}
}
