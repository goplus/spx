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
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/release"
)

func TestIncrementalDev(t *testing.T) {
	r := newWorkflowBuildFixture(t)
	root := r.repoRoot
	bin := spxpath.WorktreeBin(root)
	cfg := BuildConfig{Target: "dev"}
	run := func(want ...string) {
		t.Helper()
		r.calls, r.commands = nil, nil
		scons := filepath.Join(root, "scons-commands")
		mustWriteFile(t, scons, nil)
		if err := Build(cfg, r); err != nil {
			t.Fatal(err)
		}
		var got []string
		for line := range strings.Lines(readBuildFile(t, scons)) {
			switch {
			case strings.Contains(line, "target=editor"):
				got = append(got, "editor")
			case strings.Contains(line, "platform=web"):
				got = append(got, "web")
			case strings.Contains(line, "target=template_release"):
				got = append(got, "desktop")
			}
		}
		for _, cmd := range r.commands {
			got = append(got, cmd.args[2])
		}
		for _, call := range r.calls {
			got = append(got, "install")
			got = append(got, call.args...)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("dev steps %v, want %v", got, want)
		}
	}
	all := []string{"editor", "desktop", "web", "exportpack", "exporttemplateweb", "install", "--web"}
	run(all...)
	checkInstall(t, r, InstallConfig{Mode: webmode.Normal}, false)
	// Forcing a native install must preserve engine and Web build records.
	checkInstall(t, r, InstallConfig{}, true, "install")
	run()

	// Godot ignores custom.py in Git. The fixture's git status stays empty.
	mustWriteFile(t, filepath.Join(root, "godot", "custom.py"), []byte("debug_symbols = True"))
	run("editor", "desktop", "web", "exportpack", "exporttemplateweb", "install", "--reuse-bridge")

	lock := release.DefaultRuntimeLock()
	manifest, err := release.LocalRuntimeManifestPath(bin, lock, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	run("exportpack", "install", "--reuse-bridge")

	web := spxpath.WebRuntimeDir(bin, lock.RuntimeVersion, webmode.Normal)
	if err := os.Remove(filepath.Join(web, "engine.audio.worklet.js")); err != nil {
		t.Fatal(err)
	}
	run("exporttemplateweb")

	// Script edits use the same lightweight sync path as make install WEB=1.
	mustWriteFile(t, filepath.Join(root, "cmd/ispx/web/game.js"), []byte("changed"))
	run()
	if readBuildFile(t, filepath.Join(bin, "ispx/game.js")) != "changed" {
		t.Fatal("browser update missed script")
	}
	wasm := filepath.Join(bin, "ispx.wasm")
	mustWriteFile(t, wasm, []byte("stale"))
	run()
	if readBuildFile(t, wasm) != "built" {
		t.Fatal("corrupted interpreter not repaired")
	}
	if err := os.Remove(filepath.Join(bin, "spx")); err != nil {
		t.Fatal(err)
	}
	run("install", "--reuse-bridge")

	mustWriteFile(t, filepath.Join(root, "cmd/spx/main.go"), []byte("cli"))
	state := r.state.path()
	old := readBuildFile(t, state)
	r.scriptErr = errors.New("install failed")
	if err := Build(cfg, r); !errors.Is(err, r.scriptErr) || readBuildFile(t, state) != old {
		t.Fatalf("failed install changed build state: %v", err)
	}
	r.scriptErr = nil
	run("install", "--reuse-bridge")
	mustWriteFile(t, filepath.Join(root, "cmd/spx/main.go"), []byte("installed cli"))
	checkInstall(t, r, InstallConfig{}, false, "install", "--reuse-bridge")
	run()
	mustWriteFile(t, filepath.Join(root, "cmd/ispxnative/main.go"), []byte("bridge"))
	run("install")
	// Both exports depend on the template and on how the CLI prepares it.
	for _, input := range []string{defaultTemplateProjectDir + "/main.tscn", "cmd/spx/internal/command/env.go"} {
		mustWriteFile(t, filepath.Join(root, input), []byte("changed"))
		run("exportpack", "exporttemplateweb", "install", "--reuse-bridge")
	}
	run()
	cfg.Mode = webmode.Minigame
	run("web", "exporttemplateweb")
	cfg.Mode = webmode.Normal
	run() // Each mode keeps its own template ZIP.
	cfg.WebLinkOptimize = new(true)
	run("web", "exporttemplateweb")
	run()
	cfg.Force = true
	run(all...)
}

func TestEngineSourceChanges(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "spx.cpp")
	if runtime.GOOS != "windows" {
		// An external SPX_MODULE_SRC can be a symlink shared by worktrees.
		link := filepath.Join(t.TempDir(), "module")
		if err := os.Symlink(root, link); err != nil {
			t.Fatal(err)
		}
		root = link
	}
	digest := func() string {
		t.Helper()
		sig, err := hashModuleTree("engine", root, nil)
		if err != nil {
			t.Fatal(err)
		}
		return sig
	}
	mustWriteFile(t, source, []byte("first"))
	before := digest()
	mustWriteFile(t, source+".o", []byte("object"))
	mustWriteFile(t, filepath.Join(root, "__pycache__", "config.pyc"), []byte("generated"))
	if digest() != before {
		t.Fatal("generated files invalidated the engine build")
	}
	mustWriteFile(t, source, []byte("other"))
	if digest() == before {
		t.Fatal("same-size change did not invalidate the engine build")
	}
	if _, err := hashModuleTree("", filepath.Join(root, "missing"), nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing module: %v", err)
	}
}

func TestGodotChanges(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, out)
		}
	}
	git("init", "-q")
	staged := filepath.Join(dir, "core", "staged file.cpp")
	untracked := filepath.Join(dir, "another file.cpp")
	custom := filepath.Join(dir, "custom.py")
	mustWriteFile(t, staged, []byte("edit"))
	git("add", "--", "core")
	mustWriteFile(t, untracked, []byte("new"))
	mustWriteFile(t, custom, []byte("debug_symbols = True"))
	// A second worktree can be compiling the same Godot checkout.
	mustWriteFile(t, filepath.Join(dir, ".spx_build_lock", "pid"), []byte("123"))
	mustWriteFile(t, filepath.Join(dir, "compile_commands.json"), []byte("[]"))
	want := []string{untracked, staged, custom}
	check := func() {
		t.Helper()
		if got, err := godotChanges(dir); err != nil || !slices.Equal(got, want) {
			t.Fatalf("Godot inputs = %v, %v, want %v", got, err, want)
		}
	}
	check()
	// Staging a file must not change the input order or count custom.py twice.
	git("add", "-f", "--", filepath.Base(untracked), filepath.Base(custom))
	check()
}

func TestDevRejectsInvalidInputsBeforeCompiling(t *testing.T) {
	r := newWorkflowBuildFixture(t)
	reject := func(err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("dev error = %v, want %q", err, want)
		}
		if _, err := os.Stat(filepath.Join(r.repoRoot, "scons-commands")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("invalid inputs reached SCons: %v", err)
		}
	}
	cfg := BuildConfig{Target: "dev", Mode: webmode.Normal}
	state := *r.state
	reject(state.buildDev(BuildConfig{Mode: "unknown"}, r), "unsupported web-mode")
	state.bin = "relative"
	reject(state.buildDev(cfg, r), "absolute and clean")

	t.Setenv("PLATFORM", "unknown")
	reject(Build(cfg, r), "unsupported platform")
	t.Setenv("PLATFORM", "")
	t.Setenv("SPX_BIN", "relative")
	reject(Build(cfg, r), "absolute path")
	t.Setenv("SPX_BIN", "")
	t.Setenv("FAIL_GO", "./cmd/ispx")
	reject(Build(cfg, r), "list ./cmd/ispx")
	t.Setenv("FAIL_GO", "")
	project := filepath.Join(r.repoRoot, defaultTemplateProjectDir)
	if err := os.Rename(project, project+".old"); err != nil {
		t.Fatal(err)
	}
	reject(Build(cfg, r), project)
	// Desktop-only installation remains independent of the export template.
	r.supplyRuntime = true
	checkInstall(t, r, InstallConfig{}, false, "install")
	if err := os.Rename(project+".old", project); err != nil {
		t.Fatal(err)
	}
	mustMkdirAll(t, filepath.Join(r.repoRoot, "godot", "custom.py"))
	reject(Build(cfg, r), "not a regular build input")
	t.Setenv("WORKFLOW_FAIL", "status")
	reject(Build(cfg, r), "inspect Godot changes")
	t.Setenv("GODOT_SRC", filepath.Join(r.repoRoot, "missing-checkout"))
	reject(Build(cfg, r), "exit status 23")
}
