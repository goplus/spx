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

package workflow

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/release"
)

type installFixture struct {
	recordingRunner
	t             *testing.T
	state         *buildState
	supplyRuntime bool
}

func newInstallFixture(t *testing.T) *installFixture {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("fixture executables require Linux or macOS")
	}
	root := newWorkflowFixture(t)
	t.Setenv("SPX_PREPARE_FORCE_REFRESH", "0")
	mustWriteFile(t, filepath.Join(root, defaultTemplateProjectDir, "main.tscn"), []byte("scene"))
	bin := filepath.Join(root, "tools")
	t.Setenv("SPX_EMBED_RUNTIME", "")
	t.Setenv("WORKFLOW_ROOT", root)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAIL_GO", "")
	writeWorkflowTool(t, filepath.Join(bin, "go"), `case " $* " in *" ${FAIL_GO:-none} "*) exit 23 ;; esac
case "$1" in
    env) if [ "$2" = GOROOT ]; then echo "$WORKFLOW_ROOT"; else echo '{}'; fi ;;
    list) printf '{"Dir":"%s/%s","Module":{"Main":true},"GoFiles":["main.go"]}' "$WORKFLOW_ROOT" "$4" ;;
    build) while [ "$1" != -o ]; do shift; done; printf built > "$2" ;;
esac
`)
	for _, path := range spxpath.BrowserFiles(filepath.Join(root, "cmd", "ispx", "web"), webmode.Normal) {
		mustWriteFile(t, path, []byte("script"))
	}
	mustWriteFile(t, filepath.Join(root, "lib", "wasm", "wasm_exec.js"), []byte("loader"))
	state, err := loadBuildState(root, "install", false)
	if err != nil {
		t.Fatal(err)
	}
	return &installFixture{recordingRunner: recordingRunner{repoRoot: root}, t: t, state: state}
}

func (r *installFixture) RunScript(path string, args ...string) error {
	if err := r.recordingRunner.RunScript(path, args...); err != nil {
		return err
	}
	bin, names := r.state.bin, r.state.names
	mustWriteFile(r.t, filepath.Join(bin, "spx"), []byte("cli"))
	if r.supplyRuntime {
		mustWriteFile(r.t, filepath.Join(bin, names.Engine), []byte("engine"))
		mustWriteFile(r.t, filepath.Join(bin, names.Pack), []byte("pack"))
	}
	if !slices.Contains(args, "--reuse-bridge") {
		mustWriteFile(r.t, filepath.Join(bin, names.Bridge), []byte("bridge"))
	}
	if slices.Contains(args, "--web") {
		mustWriteFile(r.t, filepath.Join(bin, "ispx.wasm"), []byte("wasm"))
		for _, path := range spxpath.BrowserFiles(filepath.Join(bin, "ispx"), webmode.Normal) {
			mustWriteFile(r.t, path, []byte("installed"))
		}
	}
	return nil
}

func readBuildFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (r *installFixture) installSteps() []string {
	var steps []string
	for _, call := range r.calls {
		steps = append(steps, "install")
		steps = append(steps, call.args...)
	}
	return steps
}

func checkInstall(t *testing.T, r *installFixture, cfg InstallConfig, force bool, want ...string) {
	t.Helper()
	r.commands, r.calls = nil, nil
	cfg.Force = force
	if err := Install(cfg, r); err != nil {
		t.Fatal(err)
	}
	if got := r.installSteps(); !slices.Equal(got, want) || len(r.commands) != 0 {
		t.Fatalf("install steps %v, want %v, other commands %v", got, want, r.commands)
	}
}

func TestInstallToolsTracksEmbeddedRuntime(t *testing.T) {
	r := newInstallFixture(t)
	state := r.state
	engine := filepath.Join(state.bin, state.names.Engine)
	pack := filepath.Join(state.bin, state.names.Pack)
	bridge := filepath.Join(state.bin, state.names.Bridge)
	cfg := InstallConfig{}

	// The installer supplies missing runtime files during the first install.
	r.supplyRuntime = true
	checkInstall(t, r, cfg, false, "install")
	r.supplyRuntime = false
	checkInstall(t, r, cfg, false)

	mustWriteFile(t, engine, []byte("custom"))
	checkInstall(t, r, cfg, false, "install", "--reuse-bridge")
	mustWriteFile(t, pack, []byte("edit"))
	checkInstall(t, r, cfg, false, "install", "--reuse-bridge")
	checkInstall(t, r, cfg, false)
	if readBuildFile(t, engine) != "custom" || readBuildFile(t, pack) != "edit" {
		t.Fatal("install replaced a locally built runtime")
	}

	old := readBuildFile(t, state.path())
	if err := os.Remove(pack); err != nil {
		t.Fatal(err)
	}
	if err := Install(cfg, r); !errors.Is(err, os.ErrNotExist) || readBuildFile(t, state.path()) != old {
		t.Fatalf("missing runtime should fail without updating state: %v", err)
	}
	mustWriteFile(t, pack, []byte("repaired"))
	checkInstall(t, r, cfg, false, "install", "--reuse-bridge")

	mustWriteFile(t, bridge, []byte("broken"))
	checkInstall(t, r, cfg, false, "install")
	if err := os.Remove(engine); err != nil {
		t.Fatal(err)
	}
	checkInstall(t, r, InstallConfig{WebOnly: true}, false, "install", "--reuse-bridge", "--no-embed-runtime")
	t.Setenv("SPX_EMBED_RUNTIME", "0")
	checkInstall(t, r, cfg, false)
}

func TestInstallToolsUpdatesWebIndependently(t *testing.T) {
	r := newInstallFixture(t)
	t.Setenv("SPX_EMBED_RUNTIME", "0")
	native := InstallConfig{}
	web := InstallConfig{Mode: "normal"}
	bin := spxpath.WorktreeBin(r.repoRoot)
	dir := spxpath.WebRuntimeDir(bin, release.DefaultRuntimeLock().RuntimeVersion, web.Mode)
	for _, ext := range []string{"wasm", "js", "html", "zip"} {
		mustWriteFile(t, filepath.Join(dir, "engine."+ext), []byte("engine"))
	}
	wasm := filepath.Join(bin, "ispx.wasm")
	script := filepath.Join(bin, "ispx", "game.js")
	checkInstall(t, r, native, false, "install")
	mustWriteFile(t, filepath.Join(r.repoRoot, "cmd/spx/main.go"), []byte("cli edit"))
	r.scriptErr = errors.New("build failed")
	if err := Install(native, r); !errors.Is(err, r.scriptErr) {
		t.Fatalf("expected installer failure, got %v", err)
	}
	r.scriptErr = nil
	checkInstall(t, r, native, false, "install", "--reuse-bridge")
	checkInstall(t, r, web, false)
	if readBuildFile(t, wasm) != "built" {
		t.Fatal("enabling Web did not build the interpreter")
	}
	mustWriteFile(t, wasm+".br", []byte("compressed"))
	mustWriteFile(t, filepath.Join(r.repoRoot, "cmd/ispx/web/game.js"), []byte("changed"))
	checkInstall(t, r, native, false)
	if readBuildFile(t, script) == "changed" {
		t.Fatal("native installation updated browser files")
	}
	// An unrelated file must block directory replacement without advancing the state.
	blocker := filepath.Join(bin, "ispx", "user.txt")
	mustWriteFile(t, blocker, []byte("user"))
	old := readBuildFile(t, r.state.path())
	if err := Install(web, r); err == nil || !strings.Contains(err.Error(), "user.txt") || readBuildFile(t, r.state.path()) != old {
		t.Fatalf("unsafe browser update: %v", err)
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	checkInstall(t, r, web, false)
	if readBuildFile(t, script) != "changed" || readBuildFile(t, wasm+".br") != "compressed" {
		t.Fatal("script-only update missed browser files or rebuilt WASM")
	}
	mustWriteFile(t, filepath.Join(r.repoRoot, "cmd/ispx/main.go"), []byte("wasm"))
	t.Setenv("FAIL_GO", "build")
	if err := Install(web, r); err == nil || readBuildFile(t, wasm+".br") != "compressed" {
		t.Fatalf("failed WASM build changed the installed interpreter: %v", err)
	}
	t.Setenv("FAIL_GO", "")
	checkInstall(t, r, web, false)
	if _, err := os.Stat(wasm + ".br"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("WASM source edit left a compressed interpreter behind")
	}
	checkInstall(t, r, native, true, "install")
	checkInstall(t, r, web, false)
}

func TestInstallRejectsInvalidInputs(t *testing.T) {
	r := newInstallFixture(t)
	cfg := InstallConfig{Mode: "invalid", WebOnly: true}
	// No export or tool installation should begin if an input cannot be resolved.
	reject := func(want string) {
		t.Helper()
		err := Install(cfg, r)
		if err == nil || !strings.Contains(err.Error(), want) || len(r.calls)+len(r.commands) != 0 {
			t.Fatalf("install error = %v, want %q before running commands", err, want)
		}
	}
	reject("unsupported web-mode")
	cfg.Mode = webmode.Normal
	r.prepareWebInputs(cfg.Mode)
	t.Setenv("SPX_BIN", "relative")
	reject("absolute path")
	t.Setenv("SPX_BIN", "")
	for _, pkg := range []string{"./cmd/ispxnative", "./cmd/spx", "./cmd/ispx"} {
		t.Setenv("FAIL_GO", pkg)
		reject("list " + pkg)
	}
	t.Setenv("FAIL_GO", "env")
	reject("read Go build settings")
	t.Setenv("FAIL_GO", "GOROOT")
	reject("locate Go WASM loader")
	t.Setenv("FAIL_GO", "")
	game := filepath.Join(r.repoRoot, "cmd/ispx/web/game.js")
	if os.Geteuid() != 0 {
		if err := os.Chmod(game, 0); err != nil {
			t.Fatal(err)
		}
		reject("game.js")
	}
	if err := os.Remove(game); err != nil {
		t.Fatal(err)
	}
	reject("game.js")
	goTool := filepath.Join(r.repoRoot, "tools", "go")
	writeWorkflowTool(t, goTool, `if [ "$1" = env ]; then printf '{'; fi`)
	reject("decode Go build settings")
	writeWorkflowTool(t, goTool, "printf '{'")
	reject("decode ./cmd/ispxnative dependencies")
}

func (r *installFixture) prepareWebInputs(mode string) string {
	t := r.t
	t.Helper()
	version, bin := release.DefaultRuntimeLock().RuntimeVersion, r.state.bin
	spec, err := webmode.Lookup(mode)
	if err != nil {
		t.Fatal(err)
	}
	editor := spxpath.Executable(bin, "gdspx"+version)
	mustWriteFile(t, editor, []byte("editor"))
	if err := fileutil.WriteNamedZip(spec.TemplatePath(bin, version), map[string]string{"engine.wasm": editor}); err != nil {
		t.Fatal(err)
	}
	return editor
}

func TestInstallTracksWebExport(t *testing.T) {
	r := newInstallFixture(t)
	cfg := InstallConfig{Mode: webmode.Normal, WebOnly: true}
	editor := r.prepareWebInputs(cfg.Mode)
	project := filepath.Join(r.repoRoot, defaultTemplateProjectDir)
	scene := filepath.Join(project, "main.tscn")
	editDuringExport := true
	r.commandHook = func(dir, name string, args ...string) error {
		if name != "go" || len(args) != 6 || args[2] != "exporttemplateweb" {
			t.Fatalf("unexpected command %q %q", name, args)
		}
		for _, ext := range []string{"pck", "html", "js", "wasm", "audio.worklet.js"} {
			mustWriteFile(t, filepath.Join(args[4], "project/.builds/webi", "engine."+ext), []byte(ext))
		}
		if editDuringExport {
			mustWriteFile(t, scene, []byte("changed after export"))
		}
		return nil
	}
	run := func(exports, installs int) {
		t.Helper()
		r.commands, r.calls = nil, nil
		if err := Install(cfg, r); err != nil {
			t.Fatal(err)
		}
		if len(r.commands) != exports || len(r.calls) != installs {
			t.Fatalf("got %d exports and %d installs, want %d and %d", len(r.commands), len(r.calls), exports, installs)
		}
	}
	run(1, 1)
	// An edit made after the export must still invalidate the next run.
	editDuringExport = false
	run(1, 0)
	web := spxpath.WebRuntimeDir(r.state.bin, release.DefaultRuntimeLock().RuntimeVersion, cfg.Mode)
	mustWriteFile(t, filepath.Join(web, "engine.wasm.br"), []byte("compressed"))
	run(0, 0)
	for _, helper := range []string{"command/env.go", "util/io.go"} {
		mustWriteFile(t, filepath.Join(r.repoRoot, "cmd/spx/internal", helper), []byte("resource helper"))
		run(1, 0)
	}
	run(0, 0)
	mustWriteFile(t, filepath.Join(web, "engine.wasm"), []byte("bad"))
	export := r.commandHook
	failure := errors.New("export failed")
	r.commandHook = func(string, string, ...string) error { return failure }
	if err := Install(cfg, r); !errors.Is(err, failure) {
		t.Fatalf("expected export failure, got %v", err)
	}
	r.commandHook = export
	run(1, 0)
	if err := os.Remove(filepath.Join(web, "engine.js")); err != nil {
		t.Fatal(err)
	}
	run(1, 0)
	if err := os.Remove(filepath.Join(web, "engine.audio.worklet.js")); err != nil {
		t.Fatal(err)
	}
	run(1, 0)
	mustWriteFile(t, editor, []byte("custom editor"))
	run(1, 0)
	mustWriteFile(t, scene, []byte("edit"))
	run(1, 0)
	cfg.Force = true
	// Missing template inputs must stop the build before exporting.
	old := readBuildFile(t, r.state.path())
	r.commands = nil
	if err := os.Rename(project, project+".old"); err != nil {
		t.Fatal(err)
	}
	if err := Install(cfg, r); !errors.Is(err, os.ErrNotExist) || len(r.commands) != 0 || readBuildFile(t, r.state.path()) != old {
		t.Fatalf("missing template inputs: %v", err)
	}
	if err := os.Rename(project+".old", project); err != nil {
		t.Fatal(err)
	}
	run(1, 1)
	cfg.Force = false
	if err := os.Remove(editor); err != nil {
		t.Fatal(err)
	}
	run(0, 0)
}
