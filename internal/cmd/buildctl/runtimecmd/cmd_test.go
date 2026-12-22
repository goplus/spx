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

package runtimecmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

type recordedCommand struct {
	dir  string
	name string
	args []string
}

type recordingRunner struct {
	commands    []recordedCommand
	repoRoot    string
	commandHook func(workdir string, name string, args ...string) error
}

func TestRuntimeDispatchAndArgumentErrors(t *testing.T) {
	for _, test := range []struct {
		name     string
		args     []string
		wantErr  error
		contains string
	}{
		{name: "missing command", wantErr: shared.ErrUsage},
		{name: "help", args: []string{"help"}},
		{name: "unknown", args: []string{"unknown"}, contains: `unknown runtime command "unknown"`},
		{name: "export-pack help", args: []string{"export-pack", "--help"}},
		{name: "build-wasm help", args: []string{"build-wasm", "--help"}},
		{name: "compress-wasm help", args: []string{"compress-wasm", "--help"}},
		{name: "export-web help", args: []string{"export-web", "--help"}},
		{name: "export-web-template help", args: []string{"export-web-template", "--help"}},
		{name: "build-wasm unknown flag", args: []string{"build-wasm", "--not-a-runtime-option"}, contains: "flag provided but not defined"},
		{name: "compress-wasm unknown flag", args: []string{"compress-wasm", "--not-a-runtime-option"}, contains: "flag provided but not defined"},
		{name: "export-pack unknown flag", args: []string{"export-pack", "--not-a-runtime-option"}, contains: "flag provided but not defined"},
		{name: "export-web unknown flag", args: []string{"export-web", "--not-a-runtime-option"}, contains: "flag provided but not defined"},
		{name: "export-web-template unknown flag", args: []string{"export-web-template", "--not-a-runtime-option"}, contains: "flag provided but not defined"},
		{name: "build-wasm positional", args: []string{"build-wasm", "extra"}, wantErr: shared.ErrUsage},
		{name: "export-pack positional", args: []string{"export-pack", "extra"}, wantErr: shared.ErrUsage},
		{name: "export-web invalid mode", args: []string{"export-web", "--mode", "invalid"}, contains: "unsupported web-mode"},
		{name: "compress-wasm positional", args: []string{"compress-wasm", "extra"}, wantErr: shared.ErrUsage},
		{name: "export-web positional", args: []string{"export-web", "extra"}, wantErr: shared.ErrUsage},
		{name: "export-web-template invalid mode", args: []string{"export-web-template", "--mode", "invalid"}, contains: "unsupported web-mode"},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := Run(test.args)
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("Run(%q) error = %v, want %v", test.args, err, test.wantErr)
				}
				return
			}
			if test.contains == "" {
				if err != nil {
					t.Fatalf("Run(%q) returned error: %v", test.args, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.contains) {
				t.Fatalf("Run(%q) error = %v, want substring %q", test.args, err, test.contains)
			}
		})
	}

}

func runRuntimeCommand(runner *recordingRunner, args ...string) error {
	run, err := parseCommand(args)
	if err != nil {
		return err
	}
	return run(runner)
}

func newWebBuildRunner(t *testing.T) *recordingRunner {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake Go tool uses /bin/sh")
	}
	runner := newRuntimeFixtureRunner(t)
	root := runner.repoRoot
	for _, name := range webmode.InterpreterFiles(webmode.Normal) {
		if name != "go.wasm.exec.js" {
			mustWriteFile(t, filepath.Join(root, "cmd/ispx/web", name), []byte(name))
		}
	}
	mustWriteFile(t, filepath.Join(root, "lib/wasm/wasm_exec.js"), []byte("loader"))
	mustWriteExecutable(t, filepath.Join(root, "go"), `#!/bin/sh
set -eu
if [ "$*" = "env GOROOT" ]; then pwd; exit 0; fi
[ "$1" = build ] || exit 23
while [ "$1" != -o ]; do shift; done
printf wasm > "$2"
`)
	t.Setenv("PATH", shared.PrependToPath(os.Getenv("PATH"), root))
	return runner
}

func TestRuntimeBuildWasm(t *testing.T) {
	for _, args := range [][]string{{"build-wasm"}, {"build-wasm", "--opt"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			runner := newWebBuildRunner(t)
			bin := runner.binDir()
			wasm := filepath.Join(bin, "ispx.wasm")
			engine := filepath.Join(bin, "gdspxrt"+release.DefaultRuntimeLock().RuntimeVersion+"_webnormal", "engine.wasm")
			compress := slices.Contains(args, "--opt")
			if compress {
				installFakeBrotli(t, runner.repoRoot)
				mustWriteFile(t, engine, []byte("engine"))
			}
			if err := runRuntimeCommand(runner, args...); err != nil {
				t.Fatal(err)
			}
			if !shared.FileExists(wasm) || len(runner.commands) != 0 {
				t.Fatalf("expected only a WASM build, got commands %v", runner.commands)
			}
			for _, path := range []string{wasm + ".br", engine + ".br"} {
				if shared.FileExists(path) != compress {
					t.Errorf("compressed output %s: want present=%v", path, compress)
				}
			}
		})
	}
}

func TestRuntimeExportWebSequence(t *testing.T) {
	for _, tt := range []struct{ mode, command, output string }{
		{"normal", "exportweb", "spx_web.zip"},
		{"minigame", "exportminigame", "spx_web_minigame.zip"},
		{"miniprogram", "exportminiprogram", "spx_web_miniprogram.zip"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			runner := newWebBuildRunner(t)
			runner.commandHook = func(dir, name string, args ...string) error {
				if !shared.FileExists(filepath.Join(runner.binDir(), "ispx.wasm")) {
					t.Fatal("export started before WASM was installed")
				}
				return simulateRuntimeCommandOutputs(dir, name, args...)
			}
			args := []string{"export-web"}
			if tt.mode != "normal" {
				args = append(args, "--mode="+tt.mode)
			}
			if err := runRuntimeCommand(runner, args...); err != nil {
				t.Fatal(err)
			}
			assertExportCommand(t, runner, tt.command)
			if !shared.FileExists(filepath.Join(runner.repoRoot, tt.output)) {
				t.Fatalf("expected export zip %s to exist", tt.output)
			}
		})
	}
}

func TestRuntimeExportWebRejectsInvalidModeBeforeInstallation(t *testing.T) {
	for _, mode := range []string{"", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			runner := newRuntimeFixtureRunner(t)
			err := runRuntimeCommand(runner, "export-web", "--mode="+mode)
			if err == nil || err.Error() != "unsupported web-mode: "+mode {
				t.Fatalf("error = %v", err)
			}
			if _, err := os.Stat(runner.binDir()); !errors.Is(err, os.ErrNotExist) || len(runner.commands) != 0 {
				t.Fatalf("invalid mode started work: bin=%v, commands=%v", err, runner.commands)
			}
		})
	}
}

func TestRuntimeExportPackSequence(t *testing.T) {
	runner := newRuntimeFixtureRunner(t)
	version := release.DefaultRuntimeLock().RuntimeVersion
	spec, err := release.HostRuntimeSpecFor(release.DefaultRuntimeLock(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	bin := runner.binDir()
	mustWriteFile(t, filepath.Join(bin, spec.RuntimeName), []byte("runtime-engine"))

	if err := runRuntimeCommand(runner, "export-pack"); err != nil {
		t.Fatalf("exportPack returned error: %v", err)
	}

	assertExportCommand(t, runner, "exportpack")

	if !shared.FileExists(filepath.Join(bin, "gdspxrt"+version+".pck")) {
		t.Fatalf("expected exported pck to exist")
	}
	if !shared.FileExists(filepath.Join(bin, release.RuntimeAssetZipName)) {
		t.Fatalf("expected exported zip to exist")
	}
	manifestPath, err := release.LocalRuntimeManifestPath(bin, release.DefaultRuntimeLock(), spec.GOOS, spec.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read local runtime manifest: %v", err)
	}
	manifest, err := release.ParseLocalRuntimeManifest(manifestData)
	if err != nil {
		t.Fatalf("parse local runtime manifest: %v", err)
	}
	if err := manifest.ValidateForLock(release.DefaultRuntimeLock(), spec.GOOS, spec.GOARCH); err != nil {
		t.Fatal(err)
	}
	manifestDir := filepath.Dir(manifestPath)
	if err := manifest.VerifyFiles(manifestDir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{manifest.Engine.Name, manifest.Pack.Name} {
		if !shared.FileExists(filepath.Join(manifestDir, name)) {
			t.Fatalf("expected published local runtime file %s beside manifest", name)
		}
	}
}

func TestRuntimeExportsStayInSelectedInstallation(t *testing.T) {
	first, second := newRuntimeFixtureRunner(t), newRuntimeFixtureRunner(t)
	global := t.TempDir()
	t.Setenv("GOPATH", global)
	public := filepath.Join(global, "bin", "runtime.gdextension")
	mustWriteFile(t, public, []byte("global"))
	if err := ExportPack(first); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(first.binDir(), "runtime.gdextension")
	mustWriteFile(t, local, []byte("first"))
	if err := ExportPack(second); err != nil {
		t.Fatal(err)
	}
	custom := t.TempDir()
	t.Setenv("SPX_BIN", custom)
	if err := ExportPack(first); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(custom, "runtime.gdextension"), []byte("desktop"))
	if err := os.Remove(filepath.Join(first.repoRoot, "cmd", "spx", "template", "project", "runtime.gdextension.txt")); err != nil {
		t.Fatal(err)
	}
	if err := ExportWebTemplate("normal", first); err != nil {
		t.Fatal(err)
	}
	webPack := filepath.Join("gdspxrt"+release.DefaultRuntimeLock().RuntimeVersion+"_webnormal", "engine.zip")
	for path, want := range map[string]string{
		filepath.Join(custom, webPack): "engine-pack",
		public:                         "global",
		local:                          "first",
		filepath.Join(second.binDir(), "runtime.gdextension"): "runtime extension",
		filepath.Join(custom, "runtime.gdextension"):          "desktop",
	} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v, want %q", path, got, err, want)
		}
	}
	for _, bin := range []string{first.binDir(), second.binDir(), filepath.Join(global, "bin")} {
		if shared.FileExists(filepath.Join(bin, webPack)) {
			t.Fatalf("template escaped custom SPX_BIN into %s", bin)
		}
	}
}

func TestRuntimeInstallationFailureStopsBeforeExport(t *testing.T) {
	for _, args := range [][]string{{"build-wasm"}, {"build-wasm", "--opt"}, {"export-web"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			runner := newRuntimeFixtureRunner(t)
			// A file where the browser directory belongs blocks installation on every OS.
			mustWriteFile(t, filepath.Join(runner.binDir(), "ispx"), []byte("user data"))
			err := runRuntimeCommand(runner, args...)
			if err == nil || !strings.Contains(err.Error(), "ispx") || len(runner.commands) != 0 {
				t.Fatalf("expected installation failure before export, got %v, commands=%v", err, runner.commands)
			}
			if _, err := os.Stat(filepath.Join(runner.repoRoot, ".tmp")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("installation failure created a workspace: %v", err)
			}
		})
	}
}

func TestRuntimeExportCommandFailureCleansWorkspace(t *testing.T) {
	wantErr := errors.New("export command failed")
	version := release.DefaultRuntimeLock().RuntimeVersion
	for _, tc := range []struct {
		name, command, output string
		run                   func(*recordingRunner) error
	}{
		{"pack", "exportpack", filepath.Join(".spx", "bin", "gdspxrt"+version+".pck"), func(r *recordingRunner) error { return ExportPack(r) }},
		{"web", "exportweb", "spx_web.zip", func(r *recordingRunner) error { return ExportWebBundle(webmode.Normal, r) }},
		{"web template", "exporttemplateweb", filepath.Join(".spx", "bin", "gdspxrt"+version+"_webnormal", "engine.zip"), func(r *recordingRunner) error { return ExportWebTemplate("normal", r) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := newRuntimeFixtureRunner(t)
			runner.commandHook = func(string, string, ...string) error { return wantErr }
			output := filepath.Join(runner.repoRoot, tc.output)
			mustWriteFile(t, output, []byte("previous export"))
			extension := filepath.Join(runner.binDir(), "runtime.gdextension")
			mustWriteFile(t, extension, []byte("previous extension"))
			if err := tc.run(runner); !errors.Is(err, wantErr) {
				t.Fatalf("error = %v, want original export error", err)
			}
			assertExportCommand(t, runner, tc.command)
			assertRuntimeWorkspacesCleaned(t, runner.repoRoot)
			if got, err := os.ReadFile(extension); err != nil || string(got) != "previous extension" {
				t.Fatalf("previous extension changed: %q, %v", got, err)
			}
			if got, err := os.ReadFile(output); err != nil || string(got) != "previous export" {
				t.Fatalf("previous export changed: %q, %v", got, err)
			}
		})
	}
}

func TestRuntimeWebTemplateRejectsIncompleteOutputs(t *testing.T) {
	for _, tc := range []struct{ name, file string }{
		{"missing pack", "engine.pck"}, {"missing script", "engine.js"},
		{"missing HTML", "engine.html"}, {"missing wasm", "engine.wasm"},
		{"empty wasm", "engine.wasm"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := newRuntimeFixtureRunner(t)
			previous := filepath.Join(runner.binDir(), "gdspxrt"+release.DefaultRuntimeLock().RuntimeVersion+"_webnormal", "engine.js")
			mustWriteFile(t, previous, []byte("previous template"))
			runner.commandHook = func(dir, name string, args ...string) error {
				if err := simulateRuntimeCommandOutputs(dir, name, args...); err != nil {
					return err
				}
				workspace, _, ok := exportInvocation(name, args)
				if !ok {
					return errors.New("unrecognized SPX invocation")
				}
				path := filepath.Join(workspace, "project", ".builds", "webi", tc.file)
				if tc.name == "empty wasm" {
					return os.Truncate(path, 0)
				}
				return os.Remove(path)
			}
			err := ExportWebTemplate("normal", runner)
			if err == nil || !strings.Contains(err.Error(), tc.file) {
				t.Fatalf("expected error for %s, got %v", tc.file, err)
			}
			if tc.name != "empty wasm" && !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expected missing file error, got %v", err)
			}
			if got, err := os.ReadFile(previous); err != nil || string(got) != "previous template" {
				t.Fatalf("previous template changed: %q, %v", got, err)
			}
			if paths, err := filepath.Glob(filepath.Join(runner.binDir(), ".spx-stage-*")); err != nil || len(paths) != 0 {
				t.Fatalf("template staging cleanup: %v, %v", paths, err)
			}
			assertExportCommand(t, runner, "exporttemplateweb")
			assertRuntimeWorkspacesCleaned(t, runner.repoRoot)
		})
	}
}

func TestRuntimeCommandsOutsideRepository(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, command := range []string{"build-wasm", "compress-wasm", "export-pack", "export-web", "export-web-template"} {
		t.Run(command, func(t *testing.T) {
			if err := Run([]string{command}); err == nil || !strings.Contains(err.Error(), "could not locate repository root") {
				t.Fatalf("Run(%q) = %v, want repository lookup failure", command, err)
			}
		})
	}
}

func TestRuntimeProjectBlockedPaths(t *testing.T) {
	for _, name := range []string{"assets", "assets/index.json", "main.spx"} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			path := filepath.Join(project, name)
			if name == "assets" {
				mustWriteFile(t, path, []byte("keep"))
			} else if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			var failure *os.PathError
			if err := writeRuntimeProject(project); !errors.As(err, &failure) || failure.Path != path {
				t.Fatalf("write project with blocked %s: %v", name, err)
			}
		})
	}
}

func TestRuntimeWorkspaceReadOnlyParent(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires unprivileged Unix permissions")
	}
	runner := newRuntimeFixtureRunner(t)
	parent := filepath.Join(runner.repoRoot, ".tmp")
	if err := os.Mkdir(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := ExportPack(runner); !errors.Is(err, os.ErrPermission) || len(runner.commands) != 0 {
		t.Fatalf("export with read-only workspace parent: %v, commands %v", err, runner.commands)
	}
}

func TestRuntimeWorkspacePreparationFailures(t *testing.T) {
	for _, command := range []string{"pack", "web", "template"} {
		for _, failure := range []string{"relative SPX_BIN", "blocked temp directory", "blocked bin directory", "missing extension"} {
			if command != "pack" && failure == "missing extension" {
				continue
			}
			t.Run(command+"/"+failure, func(t *testing.T) {
				runner := newRuntimeFixtureRunner(t)
				switch failure {
				case "relative SPX_BIN":
					t.Setenv("SPX_BIN", "relative")
				case "blocked temp directory":
					mustWriteFile(t, filepath.Join(runner.repoRoot, ".tmp"), []byte("keep"))
				case "blocked bin directory":
					mustWriteFile(t, runner.binDir(), []byte("keep"))
				case "missing extension":
					if err := os.Remove(filepath.Join(runner.repoRoot, "cmd", "spx", "template", "project", "runtime.gdextension.txt")); err != nil {
						t.Fatal(err)
					}
				}
				var err error
				switch command {
				case "pack":
					err = ExportPack(runner)
				case "web":
					err = ExportWebBundle(webmode.Normal, runner)
				case "template":
					err = ExportWebTemplate("normal", runner)
				}
				if err == nil || len(runner.commands) != 0 {
					t.Fatalf("error = %v, commands = %#v; want preparation failure before export", err, runner.commands)
				}
				if failure == "blocked bin directory" || failure == "missing extension" {
					assertRuntimeWorkspacesCleaned(t, runner.repoRoot)
				}
			})
		}
	}
}

func TestCompressWasmArtifactsFailures(t *testing.T) {
	for _, failure := range []string{"relative SPX_BIN", "missing engine", "missing interpreter", "brotli failure"} {
		t.Run(failure, func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "custom bin")
			t.Setenv("SPX_BIN", bin)
			engine := filepath.Join(bin, "gdspxrt"+release.DefaultRuntimeLock().RuntimeVersion+"_webnormal", "engine.wasm")
			want := ""
			switch failure {
			case "relative SPX_BIN":
				t.Setenv("SPX_BIN", "relative")
				want = "SPX_BIN"
			case "missing engine":
				mustWriteFile(t, filepath.Join(bin, "gdspxrt"+release.DefaultRuntimeLock().RuntimeVersion+"_web", "engine.wasm"), []byte("stale"))
				want = "engine.wasm"
			case "missing interpreter", "brotli failure":
				installFakeBrotli(t, root)
				mustWriteFile(t, engine, []byte("engine"))
				want = "ispx.wasm"
				if failure == "brotli failure" {
					mustWriteFile(t, filepath.Join(root, "fake-bin", "brotli"), []byte("#!/bin/sh\nexit 23\n"))
					mustWriteFile(t, filepath.Join(bin, "ispx.wasm"), []byte("interpreter"))
					want = "exit status 23"
				}
			}
			err := Run([]string{"compress-wasm"})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("error = %v, want %q", err, want)
			}
			if shared.FileExists(filepath.Join(bin, "ispx.wasm.br")) {
				t.Fatal("interpreter compressed despite earlier failure")
			}
			if shared.FileExists(engine + ".br") {
				t.Fatal("compressed engine published despite failure")
			}
		})
	}
}

func TestCompressWithBrotliRejectsInvalidPaths(t *testing.T) {
	input := filepath.Join(t.TempDir(), "engine.wasm")
	for _, path := range []string{"", input} {
		if err := compressWithBrotli(path); err == nil || !strings.Contains(err.Error(), "does not exist") {
			t.Errorf("compressWithBrotli(%q) = %v, want missing input", path, err)
		}
	}
	mustWriteFile(t, input, []byte("engine"))
	marker := filepath.Join(input+".br", "keep")
	mustWriteFile(t, marker, nil)
	if err := compressWithBrotli(input); err == nil || !shared.FileExists(marker) {
		t.Fatalf("expected existing directory to remain intact, got %v", err)
	}
}

func TestRuntimeExportRejectsInvalidOutputs(t *testing.T) {
	for _, failure := range []string{"missing pack", "blocked pack destination", "blocked archive", "directory extension", "missing extension", "missing template directory", "blocked template rename"} {
		t.Run(failure, func(t *testing.T) {
			runner := newRuntimeFixtureRunner(t)
			bin := runner.binDir()
			runner.commandHook = func(dir, name string, args ...string) error {
				if err := simulateRuntimeCommandOutputs(dir, name, args...); err != nil {
					return err
				}
				workspace, _, ok := exportInvocation(name, args)
				if !ok {
					return errors.New("unrecognized SPX command")
				}
				switch failure {
				case "missing pack":
					return os.Remove(filepath.Join(workspace, "project", ".builds", "pc", "gdexport.pck"))
				case "blocked pack destination":
					return os.Mkdir(filepath.Join(bin, "gdspxrt"+release.DefaultRuntimeLock().RuntimeVersion+".pck"), 0o755)
				case "blocked archive":
					return os.Mkdir(filepath.Join(bin, release.RuntimeAssetZipName), 0o755)
				case "directory extension":
					return os.Mkdir(filepath.Join(bin, "runtime.gdextension"), 0o755)
				case "missing extension":
					return os.Remove(filepath.Join(dir, "cmd", "spx", "template", "project", "runtime.gdextension.txt"))
				case "missing template directory":
					return os.RemoveAll(filepath.Join(workspace, "project", ".builds", "webi"))
				case "blocked template rename":
					return os.Mkdir(filepath.Join(workspace, "project", ".builds", "webi", "engine.zip"), 0o755)
				}
				return nil
			}
			var err error
			if strings.Contains(failure, "template") {
				err = ExportWebTemplate("normal", runner)
			} else {
				err = ExportPack(runner)
			}
			if err == nil {
				t.Fatal("export accepted invalid output")
			}
			assertRuntimeWorkspacesCleaned(t, runner.repoRoot)
		})
	}
}

func TestLocalRuntimeManifestInvalidInstallation(t *testing.T) {
	t.Chdir(t.TempDir())
	spec, err := release.HostRuntimeSpecFor(release.DefaultRuntimeLock(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join("bin", spec.RuntimeName), []byte("engine"))
	mustWriteFile(t, filepath.Join("bin", spec.PackName), []byte("pack"))
	if err := writeLocalRuntimeManifestIfComplete("bin"); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative installation accepted: %v", err)
	}
	if runtime.GOOS != "windows" {
		mustWriteFile(t, "blocked", []byte("keep"))
		if err := writeLocalRuntimeManifestIfComplete("blocked"); err == nil || !strings.Contains(err.Error(), "inspect local runtime") {
			t.Fatalf("invalid installation treated as absent engine: %v", err)
		}
	}
}

func TestLocalRuntimeManifestFailures(t *testing.T) {
	spec, err := release.HostRuntimeSpecFor(release.DefaultRuntimeLock(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	for _, failure := range []string{"missing pack", "blocked manifest directory"} {
		t.Run(failure, func(t *testing.T) {
			root := t.TempDir()
			bin := filepath.Join(root, "bin")
			mustWriteFile(t, filepath.Join(bin, spec.RuntimeName), []byte("engine"))
			if failure == "blocked manifest directory" {
				mustWriteFile(t, filepath.Join(bin, spec.PackName), []byte("pack"))
				mustWriteFile(t, filepath.Join(bin, release.LocalRuntimeDirName), []byte("keep"))
			}
			if err := writeLocalRuntimeManifestIfComplete(bin); err == nil {
				t.Fatal("published incomplete or unwritable manifest")
			}
			got, err := os.ReadFile(filepath.Join(bin, spec.RuntimeName))
			if err != nil || string(got) != "engine" {
				t.Fatalf("source engine changed: %q, %v", got, err)
			}
		})
	}
}

func TestFindExportedPack(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		wantFound    bool
	}{
		{"direct pack", "gdexport.pck", true},
		{"legacy app output", filepath.Join("gdexport.app", "Contents", "Resources", "gdexport.pck"), false},
		{"missing output", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			packDir := filepath.Join(root, "pc")
			if tc.output != "" {
				mustWriteFile(t, filepath.Join(packDir, tc.output), []byte("pack"))
			}
			got, err := findExportedPack(root)
			want := filepath.Join(packDir, "gdexport.pck")
			if tc.wantFound {
				if err != nil || got != want {
					t.Fatalf("findExportedPack = %q, %v; want %q", got, err, want)
				}
			} else if got != "" || err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("findExportedPack = %q, %v; want missing expected pack %q", got, err, want)
			}
		})
	}
}

func TestRuntimeWebTemplateModes(t *testing.T) {
	for _, mode := range []string{"normal", "minigame", "miniprogram"} {
		t.Run(mode, func(t *testing.T) {
			runner := newRuntimeFixtureRunner(t)
			dst := filepath.Join(runner.binDir(), "gdspxrt"+release.DefaultRuntimeLock().RuntimeVersion+"_web"+mode)
			mustWriteFile(t, filepath.Join(dst, "stale.js"), []byte("previous export"))
			if err := ExportWebTemplate(mode, runner); err != nil {
				t.Fatal(err)
			}
			assertExportCommand(t, runner, "exporttemplateweb")
			if got := runner.commands[0].args[5]; got != "--mode="+mode {
				t.Fatalf("template mode = %q, want %q", got, mode)
			}
			for name, want := range map[string]string{
				"engine.js":   "var EnginePackMode = '" + mode + "';\nconsole.log('engine');\n",
				"engine.zip":  "engine-pack",
				"engine.html": "engine-html",
				"engine.wasm": "engine-wasm",
			} {
				if got, err := os.ReadFile(filepath.Join(dst, name)); err != nil || string(got) != want {
					t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
				}
			}
			for _, name := range []string{"engine.pck", "stale.js"} {
				if _, err := os.Lstat(filepath.Join(dst, name)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("obsolete %s remained: %v", name, err)
				}
			}
			assertRuntimeWorkspacesCleaned(t, runner.repoRoot)
		})
	}
	t.Run("invalid mode", func(t *testing.T) {
		runner := newRuntimeFixtureRunner(t)
		if err := ExportWebTemplate("unknown", runner); err == nil || !strings.Contains(err.Error(), "unsupported web-mode") {
			t.Fatalf("invalid mode error = %v", err)
		}
		if len(runner.commands) != 0 {
			t.Fatalf("invalid mode ran commands: %#v", runner.commands)
		}
		if _, err := os.Stat(filepath.Join(runner.repoRoot, ".tmp")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("invalid mode created workspace: %v", err)
		}
	})
}

func TestRuntimeCommandsPropagateRunnerFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX command fixtures")
	}
	for _, command := range []string{"build-wasm", "export-web", "export-pack", "export-web-template"} {
		t.Run(command, func(t *testing.T) {
			runner := newRuntimeFixtureRunner(t)
			t.Chdir(runner.repoRoot)
			mustWriteFile(t, filepath.Join(runner.repoRoot, "go.mod"), []byte("module fixture\n"))
			mustMkdirAll(t, filepath.Join(runner.repoRoot, "internal", "cmd", "buildctl"))
			log := filepath.Join(runner.repoRoot, "command.log")
			t.Setenv("RUNTIME_COMMAND_LOG", log)
			script := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$RUNTIME_COMMAND_LOG\"\nexit 23\n"
			mustWriteExecutable(t, filepath.Join(runner.repoRoot, "cmd", "spx", "install.sh"), script)
			goCommand := filepath.Join(runner.binDir(), "go")
			mustWriteExecutable(t, goCommand, script)
			t.Setenv("PATH", shared.PrependToPath(os.Getenv("PATH"), runner.binDir()))
			// Keep command environment setup independent of installed macOS SDKs.
			t.Setenv("SDKROOT", runner.repoRoot)
			t.Setenv("CC", goCommand)
			t.Setenv("CXX", goCommand)
			for _, name := range []string{"CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS"} {
				t.Setenv(name, "")
			}
			err := Run([]string{command})
			if err == nil || !strings.Contains(err.Error(), "exit status 23") {
				t.Fatalf("Run(%q) = %v, want command failure", command, err)
			}
			got, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			if command == "build-wasm" || command == "export-web" {
				if string(got) != "env GOROOT\n" {
					t.Fatalf("installation arguments = %q", got)
				}
			} else {
				export := "exportpack"
				if command == "export-web-template" {
					export = "exporttemplateweb"
				}
				wantPrefix := "run ./cmd/spx " + export + " --path " + filepath.Join(runner.repoRoot, ".tmp", "runtime-workspace-")
				if !strings.HasPrefix(string(got), wantPrefix) {
					t.Fatalf("export arguments = %q; want prefix %q", got, wantPrefix)
				}
				assertRuntimeWorkspacesCleaned(t, runner.repoRoot)
			}
		})
	}
}

func TestRuntimeExportPackRejectsInvalidLocalAssets(t *testing.T) {
	runner := newRuntimeFixtureRunner(t)
	assets := filepath.Join(runner.repoRoot, "missing-assets")
	if err := runRuntimeCommand(runner, "export-pack", "--engine-asset-dir", assets); err == nil {
		t.Fatal("missing local engine assets were accepted")
	}
	if len(runner.commands) != 0 {
		t.Fatalf("invalid local assets ran export: %#v", runner.commands)
	}
	if _, err := os.Stat(filepath.Join(runner.repoRoot, ".tmp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid local assets created workspace: %v", err)
	}
}

func TestLocalRuntimeManifestMissingEngineDoesNotPublish(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := writeLocalRuntimeManifestIfComplete(bin); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(bin, release.LocalRuntimeDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing engine published metadata: %v", err)
	}
}

func TestCompressWasmArtifactsInstallsBrotli(t *testing.T) {
	switch runtime.GOOS {
	case "linux":
		osRelease, err := os.ReadFile("/etc/os-release")
		if err != nil {
			t.Skipf("cannot identify Linux package manager: %v", err)
		}
		if lower := strings.ToLower(string(osRelease)); !strings.Contains(lower, "id=ubuntu") && !strings.Contains(lower, "id=debian") {
			t.Skip("APT installation fixture requires Ubuntu or Debian")
		}
	case "darwin":
	default:
		t.Skip("package manager fixture requires Linux or macOS")
	}
	copyCommand, err := exec.LookPath("cp")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, failure, wantErr, wantCalls string
	}{
		{"install and compress", "", "", "apt-get update\napt-get install -y brotli\n"},
		{"update fails", "update", "exit status 41", "apt-get update\n"},
		{"install fails", "install", "exit status 42", "apt-get update\napt-get install -y brotli\n"},
		{"install succeeds without binary", "missing binary", "brotli installation failed", "apt-get update\napt-get install -y brotli\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "darwin" {
				if tc.failure == "update" {
					t.Skip("Homebrew installation has no separate update command")
				}
				tc.wantCalls = "install brotli\n"
			}
			root := t.TempDir()
			bin := filepath.Join(root, "commands")
			log := filepath.Join(root, "install.log")
			brotliFixture := filepath.Join(root, "brotli-fixture")
			t.Setenv("SPX_BIN", "")
			t.Setenv("PATH", bin)
			t.Setenv("BROTLI_TEST_LOG", log)
			t.Setenv("BROTLI_TEST_FAILURE", tc.failure)
			t.Setenv("BROTLI_TEST_COPY", copyCommand)
			t.Setenv("BROTLI_TEST_SOURCE", brotliFixture)
			t.Setenv("BROTLI_TEST_DEST", filepath.Join(bin, "brotli"))
			// PATH contains only local fixtures, so no package manager or real sudo can run.
			mustWriteExecutable(t, filepath.Join(bin, "sudo"), `#!/bin/sh
printf '%s\n' "$*" >> "$BROTLI_TEST_LOG"
[ "$1" = apt-get ] || exit 90
case "$2" in
  update)
    [ "$BROTLI_TEST_FAILURE" != update ] || exit 41
    ;;
  install)
    [ "$*" = 'apt-get install -y brotli' ] || exit 91
    [ "$BROTLI_TEST_FAILURE" != install ] || exit 42
    [ "$BROTLI_TEST_FAILURE" != 'missing binary' ] || exit 0
    exec "$BROTLI_TEST_COPY" "$BROTLI_TEST_SOURCE" "$BROTLI_TEST_DEST"
    ;;
  *) exit 92 ;;
esac
`)
			mustWriteExecutable(t, filepath.Join(bin, "brew"), `#!/bin/sh
printf '%s\n' "$*" >> "$BROTLI_TEST_LOG"
[ "$*" = 'install brotli' ] || exit 90
[ "$BROTLI_TEST_FAILURE" != install ] || exit 42
[ "$BROTLI_TEST_FAILURE" != 'missing binary' ] || exit 0
exec "$BROTLI_TEST_COPY" "$BROTLI_TEST_SOURCE" "$BROTLI_TEST_DEST"
`)
			mustWriteExecutable(t, brotliFixture, `#!/bin/sh
[ "$1" = -q ] && [ "$2" = 11 ] && [ "$3" = -o ] || exit 93
exec "$BROTLI_TEST_COPY" "$5" "$4"
`)
			binDir := filepath.Join(root, ".spx", "bin")
			engine := filepath.Join(binDir, "gdspxrt"+release.DefaultRuntimeLock().RuntimeVersion+"_webnormal", "engine.wasm")
			interpreter := filepath.Join(binDir, "ispx.wasm")
			for _, path := range []string{engine, interpreter} {
				mustWriteFile(t, path, []byte(filepath.Base(path)))
				mustWriteFile(t, path+".br", []byte("previous compressed file"))
			}
			err := compressWasmArtifacts(root)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				// A second availability check must reuse the installed tool.
				if err := ensureBrotliAvailable(); err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("compression error = %v, want %q", err, tc.wantErr)
			}
			if got, err := os.ReadFile(log); err != nil || string(got) != tc.wantCalls {
				t.Fatalf("installer calls = %q, %v; want %q", got, err, tc.wantCalls)
			}
			for _, path := range []string{engine, interpreter} {
				want := "previous compressed file"
				if tc.wantErr == "" {
					want = filepath.Base(path)
				}
				if got, err := os.ReadFile(path + ".br"); err != nil || string(got) != want {
					t.Fatalf("compressed %s = %q, %v; want %q", path, got, err, want)
				}
			}
		})
	}
}

func TestBrotliLinuxInstallRejectsMissingReleaseAndTools(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("package manager fixtures use POSIX shell scripts")
	}
	if _, err := os.Stat("/etc/os-release"); !errors.Is(err, os.ErrNotExist) {
		t.Skip("fixture requires a host without /etc/os-release")
	}
	bin := t.TempDir()
	marker := filepath.Join(bin, "installer-ran")
	t.Setenv("PATH", bin)
	t.Setenv("BROTLI_TEST_LOG", marker)
	mustWriteExecutable(t, filepath.Join(bin, "sudo"), "#!/bin/sh\n: > \"$BROTLI_TEST_LOG\"\nexit 99\n")
	const want = "unable to install brotli automatically on linux: no supported package manager found"
	if err := installBrotliLinux(); err == nil || err.Error() != want {
		t.Fatalf("unsupported Linux installation = %v, want %q", err, want)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unsupported Linux installation ran an installer: %v", err)
	}
}

func TestBrotliLinuxInstallCommands(t *testing.T) {
	apt := [][]string{{"apt-get", "update"}, {"apt-get", "install", "-y", "brotli"}}
	dnf := [][]string{{"dnf", "install", "-y", "brotli"}}
	yum := [][]string{{"yum", "install", "-y", "brotli"}}
	for _, tt := range []struct {
		name, release string
		available     []string
		want          [][]string
	}{
		{"Ubuntu uses apt even when not found on PATH", "ID=ubuntu\n", nil, apt},
		{"Debian prefers apt", "ID=debian\n", []string{"dnf", "yum"}, apt},
		{"distribution matching ignores case", "ID=UBUNTU\n", nil, apt},
		{"Fedora prefers dnf", "ID=fedora\n", []string{"apt-get", "dnf", "yum"}, dnf},
		{"RHEL falls back to yum", "ID=rhel\n", []string{"apt-get", "yum"}, yum},
		{"CentOS leaves missing yum to command execution", "ID=centos\n", nil, yum},
		{"unknown distribution prefers apt", "ID=custom\n", []string{"apt-get", "dnf", "yum"}, apt},
		{"unknown distribution prefers dnf over yum", "ID=custom\n", []string{"dnf", "yum"}, dnf},
		{"unknown distribution uses yum", "ID=custom\n", []string{"yum"}, yum},
		{"missing release uses available manager", "", []string{"dnf"}, dnf},
		{"missing release and tools", "", nil, nil},
		{"unsupported package manager", "ID=arch\n", []string{"pacman"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			available := make(map[string]bool)
			for _, name := range tt.available {
				available[name] = true
			}
			commands, err := brotliLinuxInstallCommands(tt.release, available)
			if tt.want == nil {
				const wantError = "unable to install brotli automatically on linux: no supported package manager found"
				if err == nil || err.Error() != wantError || len(commands) != 0 {
					t.Fatalf("unsupported installer = %v, %v; want no commands and %q", commands, err, wantError)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(commands, tt.want) {
				t.Fatalf("installation commands = %v, %v; want %v", commands, err, tt.want)
			}
		})
	}
}

func (*recordingRunner) RunScript(path string, _ ...string) error {
	return errors.New("unexpected script: " + path)
}

func (r *recordingRunner) RunCommand(workdir string, name string, args ...string) error {
	dir := workdir
	if r.repoRoot != "" && !filepath.IsAbs(dir) {
		dir = filepath.Join(r.repoRoot, dir)
	}
	r.commands = append(r.commands, recordedCommand{
		dir:  dir,
		name: name,
		args: slices.Clone(args),
	})
	if r.commandHook != nil {
		return r.commandHook(dir, name, args...)
	}
	return nil
}

func (r *recordingRunner) RepoRootDir() string {
	if r.repoRoot == "" {
		return "."
	}
	return r.repoRoot
}

func (r *recordingRunner) binDir() string {
	return filepath.Join(r.repoRoot, ".spx", "bin")
}

func newRuntimeFixtureRunner(t *testing.T) *recordingRunner {
	t.Helper()

	root := t.TempDir()
	t.Setenv("SPX_BIN", "")

	mustWriteFile(t, filepath.Join(root, "cmd", "spx", "template", "project", "runtime.gdextension.txt"), []byte("runtime extension"))

	return &recordingRunner{
		repoRoot:    root,
		commandHook: simulateRuntimeCommandOutputs,
	}
}

func simulateRuntimeCommandOutputs(_, name string, args ...string) error {
	projectDir, command, ok := exportInvocation(name, args)
	if !ok {
		return errors.New("unrecognized SPX invocation")
	}

	type outputFile struct{ name, content string }
	var files []outputFile
	switch command {
	case "exportpack":
		files = []outputFile{{"pc/gdexport.pck", "runtime-pack"}}
	case "exporttemplateweb":
		files = []outputFile{
			{"webi/engine.pck", "engine-pack"},
			{"webi/engine.js", "console.log('engine');\n"},
			{"webi/engine.html", "engine-html"},
			{"webi/engine.wasm", "engine-wasm"},
		}
	case "exportweb", "exportminigame", "exportminiprogram":
		files = []outputFile{
			{"web/index.html", "<html></html>"},
			{"web/subdir/game.js", "console.log('game');\n"},
		}
	}
	for _, file := range files {
		dst := filepath.Join(projectDir, "project", ".builds", filepath.FromSlash(file.name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, []byte(file.content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func exportInvocation(name string, args []string) (projectDir, command string, ok bool) {
	if name != "go" || len(args) < 5 || args[0] != "run" || args[1] != "./cmd/spx" || args[3] != "--path" {
		return "", "", false
	}
	if args[2] == "exporttemplateweb" {
		return args[4], args[2], len(args) == 6 && strings.HasPrefix(args[5], "--mode=")
	}
	return args[4], args[2], len(args) == 5
}

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}

func mustWriteFile(t *testing.T, path string, data []byte) {
	t.Helper()
	mustMkdirAll(t, filepath.Dir(path))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func installFakeBrotli(t *testing.T, root string) {
	t.Helper()

	binDir := filepath.Join(root, "fake-bin")
	scriptPath := filepath.Join(binDir, "brotli")
	script := "#!/bin/sh\nif [ \"$1\" = \"-q\" ]; then shift 2; fi\nif [ \"$1\" != \"-o\" ]; then exit 2; fi\nout=\"$2\"\nin=\"$3\"\ncp \"$in\" \"$out\"\n"
	mustWriteExecutable(t, scriptPath, script)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func assertExportCommand(t *testing.T, runner *recordingRunner, want string) {
	t.Helper()
	if len(runner.commands) != 1 {
		t.Fatalf("unexpected commands: %#v", runner.commands)
	}
	got := runner.commands[0]
	projectDir, command, ok := exportInvocation(got.name, got.args)
	if !ok || got.dir != runner.repoRoot || command != want {
		t.Fatalf("unexpected command: %#v", got)
	}
	prefix := filepath.Join(runner.repoRoot, ".tmp", "runtime-workspace-")
	if !strings.HasPrefix(projectDir, prefix) {
		t.Fatalf("unexpected runtime workspace dir: %s", projectDir)
	}
	if got := filepath.Base(projectDir); got != runtimeWorkspaceProjectName {
		t.Fatalf("runtime workspace project name = %q, want %q", got, runtimeWorkspaceProjectName)
	}
}

func mustWriteExecutable(t *testing.T, path, script string) {
	t.Helper()
	mustWriteFile(t, path, []byte(script))
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func assertRuntimeWorkspacesCleaned(t *testing.T, repoRoot string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(repoRoot, ".tmp"))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil || len(entries) != 0 {
		t.Fatalf("runtime workspaces remain: %v, %v", entries, err)
	}
}
