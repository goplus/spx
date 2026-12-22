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

package command

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/goplus/spx/v4/internal/interpsession"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/scaffold"
)

type webServerProcessStub struct {
	stop      func(int) (bool, error)
	listeners func(int) ([]int, error)
}

func TestWebCommandSetup(t *testing.T) {
	for _, tt := range []struct {
		name  string
		setup commandSetup
		build bool
	}{
		{"buildweb", projectSetup, true},
		{"exportweb", webExportSetup, false},
		{"runweb", webExportSetup, false},
		{"exportminigame", webExportSetup, false},
		{"exportminiprogram", webExportSetup, false},
		{"exporttemplateweb", resourceSetup, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			spec, ok := findCommand(tt.name)
			if !ok {
				t.Fatalf("command %q not found", tt.name)
			}
			if build := spec.build != nil; spec.setup != tt.setup || build != tt.build {
				t.Fatalf("setup/build = %v/%v, want %v/%v", spec.setup, build, tt.setup, tt.build)
			}
		})
	}
}

func TestBrowserCommands(t *testing.T) {
	const url = "http://127.0.0.1:8060"
	for _, tt := range []struct {
		goos string
		want [][]string
	}{
		{"darwin", [][]string{{"open", "-a", "Google Chrome", url}, {"open", url}}},
		{"linux", [][]string{{"xdg-open", url}}},
		{"windows", [][]string{{"rundll32", "url.dll,FileProtocolHandler", url}}},
	} {
		t.Run(tt.goos, func(t *testing.T) {
			if got := browserCommands(tt.goos, url); !slices.EqualFunc(got, tt.want, slices.Equal[[]string]) {
				t.Fatalf("browser commands = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrepareInterpretedCommandOnlyResolvesPaths(t *testing.T) {
	before := workingDirectory(t)
	projectDir := t.TempDir()
	resolved, err := filepath.EvalSymlinks(projectDir)
	if err != nil {
		t.Fatal(err)
	}
	cmd := CmdTool{Args: ExtraArgs{Path: projectDir}}

	spec, ok := findCommand("run")
	if !ok {
		t.Fatal("run command is not registered")
	}
	if err := cmd.prepareCommand(spec, "unused", "project"); err != nil {
		t.Fatal(err)
	}
	assertWorkingDirectory(t, before)
	if cmd.TargetDir != resolved {
		t.Fatalf("project root = %q, want %q", cmd.TargetDir, resolved)
	}
	if cmd.ProjectDir != filepath.Join(resolved, "project") {
		t.Fatalf("Engine project dir = %q", cmd.ProjectDir)
	}
	if entries, err := os.ReadDir(projectDir); err != nil || len(entries) != 0 {
		t.Fatalf("interpreted setup created project files: %v, %v", entries, err)
	}
}

func TestRunPackModeUsesSessionEnvironment(t *testing.T) {
	projectDir := t.TempDir()
	mustWriteAssetIndex(t, projectDir)
	sessionDir := filepath.Join(projectDir, ".temp")
	generatedDir := filepath.Join(projectDir, "project")
	for _, dir := range []string{sessionDir, generatedDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	logPath := filepath.Join(t.TempDir(), "runtime.log")
	runtimePath := filepath.Join(t.TempDir(), "runtime"+executableSuffix(runtime.GOOS))
	writeTestRuntimeExecutable(t, runtimePath, logPath)
	libPath := filepath.Join(generatedDir, libraryFileName(envName, runtime.GOOS, runtime.GOARCH))
	if err := os.WriteFile(libPath, []byte("bridge"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{interpsession.ProjectDirEnv, interpsession.AssetDirEnv, interpsession.SessionDirEnv} {
		t.Setenv(key, "/stale")
	}

	cmd := CmdTool{
		TargetDir: projectDir, ProjectDir: generatedDir,
		RuntimeCmdPath: runtimePath, LibPath: libPath,
	}
	before := workingDirectory(t)
	if err := cmd.RunPackMode("--path", "ignored"); err != nil {
		t.Fatalf("RunPackMode returned error: %v", err)
	}
	assertWorkingDirectory(t, before)

	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	assertSameDirectory(t, strings.SplitN(string(log), "\n", 2)[0], sessionDir)
	for _, want := range []string{
		"--path\n" + sessionDir,
		"SPX_PROJECT_DIR=" + projectDir,
		"SPX_ASSET_DIR=" + filepath.Join(projectDir, "assets"),
		"SPX_SESSION_DIR=" + sessionDir,
	} {
		if !strings.Contains(string(log), want+"\n") {
			t.Fatalf("runtime log = %q, want %q", log, want)
		}
	}

	for file, want := range map[string]string{
		filepath.Join(sessionDir, "runtime.gdextension"):          scaffold.SessionRuntimeGDExtension(),
		filepath.Join(sessionDir, "gdspx.gdextension"):            scaffold.ProjectGDExtension(),
		filepath.Join(sessionDir, ".godot", "extension_list.cfg"): scaffold.SessionExtensionList(),
		filepath.Join(sessionDir, "lib", filepath.Base(libPath)):  "bridge",
	} {
		got, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		if string(got) != want {
			t.Fatalf("%s = %q, want %q", file, got, want)
		}
	}
}

func TestRunInterpretedCreatesIsolatedSessionAndCopiesSharedLibrary(t *testing.T) {
	goBinPath := t.TempDir()
	projectDir := t.TempDir()
	mustWriteAssetIndex(t, projectDir)
	runtimeTempDir := filepath.Join(projectDir, ".temp")
	logPath := filepath.Join(t.TempDir(), "runtime.log")
	version := "9.9.9-test"

	runtimeName := "gdspxrt" + version + executableSuffix(runtime.GOOS)
	writeTestRuntimeExecutable(t, filepath.Join(goBinPath, runtimeName), logPath)
	if err := os.WriteFile(filepath.Join(goBinPath, "gdspxrt"+version+".pck"), []byte("runtime pack"), 0o644); err != nil {
		t.Fatalf("write runtime pack: %v", err)
	}

	libName := libraryFileName(envName, runtime.GOOS, runtime.GOARCH)
	if err := os.WriteFile(filepath.Join(goBinPath, libName), []byte("shared library"), 0o755); err != nil {
		t.Fatalf("write shared library: %v", err)
	}

	cmd := CmdTool{
		GoBinPath: goBinPath,
		TargetDir: projectDir,
		Version:   version,
	}

	before := workingDirectory(t)
	if err := cmd.RunInterpreted("--path", "ignored"); err != nil {
		t.Fatalf("RunInterpreted returned error: %v", err)
	}
	assertWorkingDirectory(t, before)
	wantRuntimePath := filepath.Join(goBinPath, runtimeName)
	if cmd.RuntimeCmdPath != wantRuntimePath {
		t.Fatalf("runtime path = %q, want %q", cmd.RuntimeCmdPath, wantRuntimePath)
	}

	extensionPath := filepath.Join(runtimeTempDir, "runtime.gdextension")
	if !fileExists(extensionPath) {
		t.Fatalf("runtime.gdextension not created at %s", extensionPath)
	}
	gotExtension, err := os.ReadFile(extensionPath)
	if err != nil {
		t.Fatalf("read runtime.gdextension: %v", err)
	}
	if string(gotExtension) != scaffold.SessionRuntimeGDExtension() {
		t.Fatalf("runtime.gdextension contents mismatch")
	}
	projectExtensionPath := filepath.Join(runtimeTempDir, "gdspx.gdextension")
	gotProjectExtension, err := os.ReadFile(projectExtensionPath)
	if err != nil {
		t.Fatalf("read gdspx.gdextension: %v", err)
	}
	if string(gotProjectExtension) != scaffold.ProjectGDExtension() {
		t.Fatalf("gdspx.gdextension contents mismatch")
	}
	extensionListPath := filepath.Join(runtimeTempDir, ".godot", "extension_list.cfg")
	gotExtensionList, err := os.ReadFile(extensionListPath)
	if err != nil {
		t.Fatalf("read extension_list.cfg: %v", err)
	}
	if string(gotExtensionList) != scaffold.SessionExtensionList() {
		t.Fatalf("extension_list.cfg contents mismatch")
	}

	copiedLibPath := filepath.Join(runtimeTempDir, "lib", libName)
	if !fileExists(copiedLibPath) {
		t.Fatalf("shared library not copied to %s", copiedLibPath)
	}

	gotLog, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read runtime log: %v", err)
	}
	logContent := string(gotLog)
	assertSameDirectory(t, strings.SplitN(logContent, "\n", 2)[0], runtimeTempDir)
	if !strings.Contains(logContent, "--path\n"+runtimeTempDir+"\n") {
		t.Fatalf("runtime log = %q, want --path followed by %s", logContent, runtimeTempDir)
	}
	if strings.Contains(logContent, "--gdextpath") {
		t.Fatalf("runtime log = %q, custom --gdextpath should not be used", logContent)
	}
	for _, want := range []string{
		"SPX_PROJECT_DIR=" + projectDir,
		"SPX_ASSET_DIR=" + filepath.Join(projectDir, "assets"),
		"SPX_SESSION_DIR=" + runtimeTempDir,
	} {
		if !strings.Contains(logContent, want+"\n") {
			t.Fatalf("runtime log = %q, want %q", logContent, want)
		}
	}
}

func TestRunModesKeepDistinctEngineFailureContext(t *testing.T) {
	projectDir := t.TempDir()
	mustWriteAssetIndex(t, projectDir)
	goBinPath := t.TempDir()
	version := "9.9.9-failure-test"
	runtimeName := "gdspxrt" + version + executableSuffix(runtime.GOOS)
	runtimePath := filepath.Join(goBinPath, runtimeName)
	writeCommandTestFile(t, runtimePath, "not an executable")
	writeCommandTestFile(t, filepath.Join(goBinPath, "gdspxrt"+version+".pck"), "runtime pack")
	libPath := filepath.Join(goBinPath, libraryFileName(envName, runtime.GOOS, runtime.GOARCH))
	if err := os.WriteFile(libPath, []byte("bridge"), 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		wantErr string
		run     func() error
	}{
		{
			name:    "pack mode",
			wantErr: "native Engine failed",
			run: func() error {
				cmd := CmdTool{
					TargetDir:      projectDir,
					RuntimeCmdPath: runtimePath, LibPath: libPath,
				}
				return cmd.RunPackMode()
			},
		},
		{
			name:    "interpreted mode",
			wantErr: "interpreted Engine failed",
			run: func() error {
				cmd := CmdTool{
					TargetDir: projectDir,
					GoBinPath: goBinPath, Version: version,
				}
				return cmd.RunInterpreted()
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := workingDirectory(t)
			err := tt.run()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("run error = %v, want context %q", err, tt.wantErr)
			}
			assertWorkingDirectory(t, before)
		})
	}
}

func TestResolveInterpretedRuntimeAssetsFallsBackToExternalWhenEmbeddedUnavailable(t *testing.T) {
	// Export targets must not select a foreign Engine or bridge for a local run.
	targetOS, targetArch := "windows", "arm64"
	if runtime.GOOS == targetOS {
		targetOS = "linux"
	}
	if runtime.GOARCH == targetArch {
		targetArch = "amd64"
	}
	t.Setenv("GOOS", targetOS)
	t.Setenv("GOARCH", targetArch)
	goBinPath := t.TempDir()
	version := "9.9.9-test"
	runtimeName := "gdspxrt" + version
	if runtime.GOOS == "windows" {
		runtimeName += ".exe"
	}
	runtimePathWant := filepath.Join(goBinPath, runtimeName)
	if err := os.WriteFile(runtimePathWant, []byte("external runtime"), 0o755); err != nil {
		t.Fatalf("write external runtime: %v", err)
	}
	packPathWant := filepath.Join(goBinPath, "gdspxrt"+version+".pck")
	if err := os.WriteFile(packPathWant, []byte("external pack"), 0o644); err != nil {
		t.Fatalf("write external runtime pack: %v", err)
	}
	libName := libraryFileName(envName, runtime.GOOS, runtime.GOARCH)
	libPathWant := filepath.Join(goBinPath, libName)
	if err := os.WriteFile(libPathWant, []byte("external library"), 0o755); err != nil {
		t.Fatalf("write external shared library: %v", err)
	}

	cmd := CmdTool{
		GoBinPath: goBinPath,
		Version:   version,
	}

	assets, err := cmd.resolveInterpretedRuntimeAssets()
	if err != nil {
		t.Fatalf("resolveInterpretedRuntimeAssets returned error: %v", err)
	}
	if assets.EnginePath != runtimePathWant {
		t.Fatalf("runtime path = %s, want %s", assets.EnginePath, runtimePathWant)
	}
	if assets.PackPath != packPathWant {
		t.Fatalf("runtime pack path = %s, want %s", assets.PackPath, packPathWant)
	}
	if assets.BridgePath != libPathWant {
		t.Fatalf("shared library path = %s, want %s", assets.BridgePath, libPathWant)
	}
}

func TestRuntimeSearchDirectoriesPreserveOrderAndDeduplicate(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		t.Fatal(err)
	}
	executableDir := filepath.Dir(executable)
	t.Chdir(t.TempDir())
	root := workingDirectory(t)
	for _, test := range []struct {
		name, bin string
		want      []string
	}{
		{"unconfigured bin", "", []string{executableDir}},
		{"duplicate executable directory", executableDir + string(filepath.Separator) + ".", []string{executableDir}},
		{"relative bin first", "runtime", []string{filepath.Join(root, "runtime"), executableDir}},
	} {
		t.Run(test.name, func(t *testing.T) {
			cmd := CmdTool{GoBinPath: test.bin}
			if got := cmd.runtimeSearchDirs(); !slices.Equal(got, test.want) {
				t.Fatalf("runtime search directories = %v, want %v", got, test.want)
			}
		})
	}
}

func TestStopWebIgnoresInvalidPIDFile(t *testing.T) {
	targetDir := t.TempDir()
	cmd := CmdTool{TargetDir: targetDir}
	pidFile := filepath.Join(targetDir, ".gdspx_web_server.pid")
	if err := os.WriteFile(pidFile, []byte("invalid"), 0644); err != nil {
		t.Fatalf("write pid file: %v", err)
	}

	if err := cmd.StopWeb(); err != nil {
		t.Fatalf("StopWeb returned error for invalid pid file: %v", err)
	}
	if _, err := os.Stat(pidFile); !os.IsNotExist(err) {
		t.Fatalf("pid file should be removed, stat err = %v", err)
	}
}

func TestWebServerPIDPathUsesAbsoluteTargetDir(t *testing.T) {
	targetDir := t.TempDir()
	otherDir := t.TempDir()
	t.Chdir(otherDir)

	cmd := CmdTool{TargetDir: targetDir}
	got := cmd.webServerPIDPath()
	want := filepath.Join(targetDir, ".gdspx_web_server.pid")
	if got != want {
		t.Fatalf("webServerPIDPath = %s, want %s", got, want)
	}
}

func TestRunWebServerLifecycle(t *testing.T) {
	for _, scenario := range []string{"running", "browser failure", "python3 preferred", "early failure", "missing python", "start failure", "pid write failure"} {
		t.Run(scenario, func(t *testing.T) {
			logPath := filepath.Join(t.TempDir(), "commands.log")
			t.Setenv("SPX_SERVER_LOG", logPath)
			// Removing this directory lets the owned fixture exit without a signal.
			t.Setenv("SPX_SERVER_LIFETIME", t.TempDir())
			const python = `printf '%s\n' "$*" >> "$SPX_SERVER_LOG"
while [ -d "$SPX_SERVER_LIFETIME" ]; do /bin/sleep 0.01; done
`
			tools := map[string]string{
				"python":   python,
				"xdg-open": `printf 'browser %s\n' "$*" >> "$SPX_SERVER_LOG"`,
				"open":     `printf 'browser %s\n' "$*" >> "$SPX_SERVER_LOG"`,
			}
			wantError := ""
			switch scenario {
			case "browser failure":
				tools["xdg-open"], tools["open"] = "exit 2", "exit 2"
			case "python3 preferred":
				tools["python"] = "exit 9"
				tools["python3"] = "exit 0"
				wantError = "exited unexpectedly without an error"
			case "early failure":
				tools["python"] = "exit 9"
				wantError = "exited early"
			case "missing python":
				delete(tools, "python")
				wantError = "neither python nor python3"
			case "start failure":
				tools["python"] = "exit 0"
				wantError = "error starting server"
			case "pid write failure":
				wantError = "failed to record web server pid"
			}
			binDir := installCommandTestTools(t, tools)
			if scenario == "start failure" {
				// LookPath succeeds, but the executable's interpreter is missing.
				if err := os.WriteFile(filepath.Join(binDir, "python"), []byte("#!/missing-spx-test-interpreter\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd := &CmdTool{TargetDir: t.TempDir(), ProjectDir: t.TempDir(), WebDir: t.TempDir(), ServerPort: 8060}
			if scenario == "pid write failure" {
				cmd.TargetDir = filepath.Join(cmd.TargetDir, "missing-parent")
			}
			t.Cleanup(func() {
				if err := cmd.stopWeb(webServerProcessStub{stop: func(int) (bool, error) { return true, nil }}); err != nil {
					t.Errorf("stop test server: %v", err)
				}
			})
			var err error
			if scenario == "python3 preferred" || scenario == "early failure" {
				// Keep the startup grace period frozen while Wait observes the
				// immediately exiting child, regardless of host process startup time.
				synctest.Test(t, func(t *testing.T) { err = cmd.startWebServer() })
			} else {
				err = cmd.startWebServer()
			}
			if wantError != "" {
				if err == nil || !strings.Contains(err.Error(), wantError) {
					t.Fatalf("server error = %v, want %q", err, wantError)
				}
				if _, err := os.Stat(cmd.webServerPIDPath()); !os.IsNotExist(err) {
					t.Fatalf("failed server left pid file: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if pid := strings.TrimSpace(readTestFile(t, cmd.webServerPIDPath())); pid == "" {
				t.Fatal("running server has no recorded PID")
			}
			calls := readTestFile(t, logPath)
			script := filepath.Join(cmd.ProjectDir, ".godot", "gdspx_web_server.py")
			wantArgs := fmt.Sprintf("%s -r %s -p %d", script, cmd.WebDir, cmd.ServerPort)
			if !strings.Contains(calls, wantArgs+"\n") {
				t.Fatalf("server invocation = %q, want %q", calls, wantArgs)
			}
			if scenario == "running" && (!strings.Contains(calls, "browser ") || !strings.Contains(calls, "http://127.0.0.1:8060")) {
				t.Fatalf("browser did not receive local URL: %s", calls)
			}
			if err := cmd.stopWeb(webServerProcessStub{stop: func(int) (bool, error) { return true, nil }}); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(cmd.webServerPIDPath()); !os.IsNotExist(err) {
				t.Fatalf("stopped server retained pid file: %v", err)
			}
		})
	}
}

func TestStopWebHandlesUnreadableAndStalePID(t *testing.T) {
	for _, scenario := range []string{"directory", "negative pid", "unrelated process", "missing pid", "invalid pid"} {
		t.Run(scenario, func(t *testing.T) {
			installCommandTestTools(t, map[string]string{"ps": "exit 1", "lsof": "exit 1"})
			cmd := &CmdTool{TargetDir: t.TempDir(), ServerPort: 8060}
			pidPath := cmd.webServerPIDPath()
			switch scenario {
			case "directory":
				if err := os.Mkdir(pidPath, 0o755); err != nil {
					t.Fatal(err)
				}
			case "negative pid":
				writeCommandTestFile(t, pidPath, "-1")
			case "unrelated process":
				writeCommandTestFile(t, pidPath, "37")
			case "invalid pid":
				writeCommandTestFile(t, pidPath, "invalid")
			}
			err := cmd.StopWeb()
			if scenario == "directory" {
				if err == nil || !strings.Contains(err.Error(), "failed to read web server pid") {
					t.Fatalf("PID read error = %v", err)
				}
				if err := cmd.startWebServer(); err == nil || !strings.Contains(err.Error(), "failed to read web server pid") {
					t.Fatalf("server start after failed stop = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(pidPath); !os.IsNotExist(err) {
				t.Fatalf("stale PID file retained: %v", err)
			}
		})
	}
}

func TestRunWebStopsAtFirstFailure(t *testing.T) {
	for _, tt := range []struct {
		step  string
		code  int
		calls string
	}{
		{"install", 11, "install"},
		{"export", 0, "install"},
		{"serve", 13, "install serve"},
	} {
		t.Run(tt.step, func(t *testing.T) {
			cmd := newWebExportFixture(t, webNormalMode)
			writeSPXRepoMarker(t, cmd.TargetDir)
			wasm := filepath.Join(cmd.GoBinPath, "ispx.wasm")
			if err := os.Remove(wasm); err != nil {
				t.Fatal(err)
			}
			if tt.step == "export" {
				if err := os.Remove(filepath.Join(cmd.TargetDir, "assets", "index.json")); err != nil {
					t.Fatal(err)
				}
			}
			log := filepath.Join(t.TempDir(), "steps")
			t.Setenv("SPX_STEPS", log)
			t.Setenv("SPX_WEB_PROJECT_DIR", cmd.TargetDir)
			t.Setenv("SPX_FAIL_AT", tt.step)
			t.Setenv("SPX_WASM", wasm)
			t.Setenv("SPX_ARCHIVE", filepath.Join(cmd.WebDir, "game.zip"))
			installCommandTestTools(t, map[string]string{
				"bash": `test "$#" = 2
test "$1" = "$SPX_WEB_PROJECT_DIR/cmd/spx/install.sh"
test "$2" = --web
echo install >> "$SPX_STEPS"
if [ "$SPX_FAIL_AT" = install ]; then exit 11; fi
echo wasm > "$SPX_WASM"`,
				"python": `test -f "$SPX_ARCHIVE"
echo serve >> "$SPX_STEPS"
exit 13`,
			})
			// Freeze the startup grace period while the child exits.
			synctest.Test(t, func(t *testing.T) {
				err := cmd.RunWeb()
				if tt.step == "export" {
					if err == nil || !strings.Contains(err.Error(), "contains neither") {
						t.Fatalf("expected missing assets before serving, got %v", err)
					}
					return
				}
				if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != tt.code {
					t.Fatalf("RunWeb = %v, want exit code %d", err, tt.code)
				}
			})
			if got := strings.Join(strings.Fields(readTestFile(t, log)), " "); got != tt.calls {
				t.Fatalf("steps = %q, want %q", got, tt.calls)
			}
		})
	}
}

func TestWebInterpreterSkipsUnnecessaryInstall(t *testing.T) {
	for _, scenario := range []string{"installed", "external project", "missing installer"} {
		t.Run(scenario, func(t *testing.T) {
			cmd := newWebExportFixture(t, webNormalMode)
			installCommandTestTools(t, map[string]string{"bash": "exit 19"})
			if scenario != "external project" {
				writeSPXRepoMarker(t, cmd.TargetDir)
			}
			if scenario == "missing installer" {
				if err := os.Remove(filepath.Join(cmd.TargetDir, "cmd", "spx", "install.sh")); err != nil {
					t.Fatal(err)
				}
			}
			if scenario != "installed" {
				if err := os.Remove(filepath.Join(cmd.GoBinPath, "ispx.wasm")); err != nil {
					t.Fatal(err)
				}
			}
			if err := cmd.installMissingWebInterpreter(); err != nil {
				t.Fatalf("unexpected installation: %v", err)
			}
		})
	}
}

func TestRunWebPreservesExportWhenEngineIsIncomplete(t *testing.T) {
	for _, name := range []string{"engine.html", "engine.js", "engine.wasm", "engine.zip"} {
		t.Run(name, func(t *testing.T) {
			cmd := newWebExportFixture(t, webNormalMode)
			writeSPXRepoMarker(t, cmd.TargetDir)
			assets := cmd.webRuntime(webNormalMode)
			previous := filepath.Join(cmd.WebDir, "index.html")
			writeCommandTestFile(t, previous, "previous export")
			for _, file := range []string{filepath.Join(assets.templateDir, name), assets.wasmPath} {
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
			}
			// An interpreter install cannot fix a missing engine file.
			installCommandTestTools(t, map[string]string{"bash": "exit 19"})
			err := cmd.RunWeb()
			if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "make setup-web MODE=normal") {
				t.Fatalf("incomplete engine: %v", err)
			}
			if got := readTestFile(t, previous); got != "previous export" {
				t.Fatalf("failed export changed published page: %q", got)
			}
		})
	}
}

func TestWebRuntimeRejectsIncompleteInterpreter(t *testing.T) {
	cmd := newWebExportFixture(t, webNormalMode)
	assets := cmd.webRuntime(webNormalMode)
	runner := filepath.Join(assets.interpreterDir, "runner.html")
	if err := os.Remove(runner); err != nil {
		t.Fatal(err)
	}
	if err := cmd.ExportWeb(); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), runner) {
		t.Fatalf("missing runner: %v", err)
	}
	if err := os.Mkdir(runner, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := assets.checkInterpreter(); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("non-file runner: %v", err)
	}
}

func TestInterpretedRuntimeReportsMissingAssetsAndUsesSessionDirectory(t *testing.T) {
	for _, version := range []string{"", "../runtime", `runtime\escape`} {
		t.Run("invalid version "+version, func(t *testing.T) {
			root := t.TempDir()
			cmd := CmdTool{TargetDir: root, GoBinPath: root, Version: version, RuntimeCmdPath: "previous runtime"}
			if err := cmd.RunInterpreted(); err == nil || !strings.Contains(err.Error(), "invalid runtime version") {
				t.Fatalf("invalid version error = %v", err)
			}
			if cmd.RuntimeCmdPath != "previous runtime" {
				t.Fatalf("failed selection replaced runtime path: %q", cmd.RuntimeCmdPath)
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatalf("invalid runtime selection created session files: %v, %v", entries, err)
			}
		})
	}
	for _, kind := range []string{"runtime and library", "runtime pack", "library"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			cmd := &CmdTool{GoBinPath: root, Version: "9.9.9-missing-test"}
			names, err := launchpack.RuntimeNamesFor(cmd.Version, runtime.GOOS, runtime.GOARCH)
			if err != nil {
				t.Fatal(err)
			}
			if kind != "runtime and library" {
				writeCommandTestFile(t, filepath.Join(root, names.Engine), "runtime")
			}
			if kind == "runtime pack" {
				writeCommandTestFile(t, filepath.Join(root, names.Bridge), "bridge")
			}
			if kind == "library" {
				writeCommandTestFile(t, filepath.Join(root, names.Pack), "pack")
			}
			assets, err := cmd.resolveInterpretedRuntimeAssets()
			if err == nil || !strings.Contains(err.Error(), "interpreted runtime assets not available") || assets.EnginePath != "" || assets.PackPath != "" || assets.BridgePath != "" {
				t.Fatalf("assets = %+v, %v", assets, err)
			}
			if kind == "runtime pack" && !strings.Contains(err.Error(), "runtime pack") {
				t.Fatalf("missing pack reason = %v", err)
			}
			if kind == "library" && !strings.Contains(err.Error(), names.Bridge) {
				t.Fatalf("missing library reason = %v", err)
			}
			if kind == "runtime and library" && !strings.Contains(err.Error(), names.Engine) {
				t.Fatalf("missing runtime reason = %v", err)
			}
		})
	}
	for _, goos := range []string{"", "windows"} {
		t.Run("command "+goos, func(t *testing.T) {
			t.Setenv("GOOS", goos)
			root := t.TempDir()
			setTestCommandLine(t, "spx", "run", "-movie")
			cmd := &CmdTool{TargetDir: root, GoBinPath: filepath.Join(root, "bin"), Version: "9.9.9-missing-test"}
			if err := cmd.parseCommandLineArgs(cmd.initializeFlags()); err != nil {
				t.Fatal(err)
			}
			if err := cmd.handleInterpretedRunCommand(); err == nil || !strings.Contains(err.Error(), "runtime assets not available") {
				t.Fatalf("run error = %v", err)
			}
			if cmd.RuntimeCmdPath != "" {
				t.Fatalf("initialized command = %+v", cmd)
			}
			if info, err := os.Stat(filepath.Join(root, ".temp", "output")); err != nil || !info.IsDir() {
				t.Fatalf("movie directory = %v, %v", info, err)
			}
		})
	}
}

func TestRunPackModeRejectsIncompleteSessionBeforeStartingEngine(t *testing.T) {
	for _, scenario := range []string{"missing project", "missing bridge", "missing engine"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			mustWriteAssetIndex(t, root)
			log := filepath.Join(root, "engine.log")
			bin := installCommandTestTools(t, map[string]string{"engine": `printf started > "$SPX_TEST_ENGINE_LOG"`})
			t.Setenv("SPX_TEST_ENGINE_LOG", log)
			cmd := &CmdTool{TargetDir: root, RuntimeCmdPath: filepath.Join(bin, "engine"), LibPath: filepath.Join(root, "bridge.so")}
			writeCommandTestFile(t, cmd.LibPath, "bridge")
			want := ""
			switch scenario {
			case "missing project":
				cmd.TargetDir, want = "", "ProjectDir is empty"
			case "missing bridge":
				if err := os.Remove(cmd.LibPath); err != nil {
					t.Fatal(err)
				}
				want = "BridgePath"
			case "missing engine":
				if err := os.Remove(cmd.RuntimeCmdPath); err != nil {
					t.Fatal(err)
				}
				want = "Executable"
			}
			before := workingDirectory(t)
			if err := cmd.RunPackMode(); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("session preparation error = %v, want %q", err, want)
			}
			assertWorkingDirectory(t, before)
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatalf("engine started after preparation failed: %v", err)
			}
		})
	}
}

func TestStopWebUsesScopedVerifiedCandidates(t *testing.T) {
	denied := errors.New("permission denied")
	for _, tt := range []struct {
		name, pid         string
		queryErr, killErr error
		wantStopped       []int
		keepPID           bool
	}{
		{name: "recorded server", pid: "37", wantStopped: []int{37}},
		{name: "unrelated recorded PID", pid: "99", wantStopped: []int{99, 99, 42}},
		{name: "missing PID", wantStopped: []int{99, 42}},
		{name: "invalid PID", pid: "invalid", wantStopped: []int{99, 42}},
		{name: "zero PID", pid: "0", wantStopped: []int{0, 99, 42}},
		{name: "negative PID", pid: "-1", wantStopped: []int{-1, 99, 42}},
		{name: "failed port query", queryErr: denied},
		{name: "recorded kill denied", pid: "37", killErr: denied, wantStopped: []int{37}, keepPID: true},
		{name: "orphan kill denied", killErr: denied, wantStopped: []int{99, 42}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var stopped []int
			processes := webServerProcessStub{
				stop: func(pid int) (bool, error) {
					stopped = append(stopped, pid)
					if pid <= 0 || pid == 99 {
						return false, nil
					}
					return tt.killErr == nil, tt.killErr
				},
				listeners: func(port int) ([]int, error) {
					if port != 8060 {
						t.Fatalf("looked up port %d, want 8060", port)
					}
					return []int{99, 42, 43}, tt.queryErr
				},
			}
			cmd := &CmdTool{TargetDir: t.TempDir(), ServerPort: 8060}
			if tt.pid != "" {
				writeCommandTestFile(t, cmd.webServerPIDPath(), tt.pid)
			}
			err := cmd.stopWeb(processes)
			if !errors.Is(err, tt.killErr) {
				t.Fatalf("StopWeb = %v, want %v", err, tt.killErr)
			}
			if !slices.Equal(stopped, tt.wantStopped) {
				t.Fatalf("stop calls = %v, want %v", stopped, tt.wantStopped)
			}
			_, statErr := os.Stat(cmd.webServerPIDPath())
			if tt.keepPID && statErr != nil || !tt.keepPID && !os.IsNotExist(statErr) {
				t.Fatalf("PID file error = %v, keep %v", statErr, tt.keepPID)
			}
		})
	}
}

func (s webServerProcessStub) Stop(pid int) (bool, error) {
	return s.stop(pid)
}

func (s webServerProcessStub) ListeningPIDs(port int) ([]int, error) {
	if s.listeners == nil {
		return nil, nil
	}
	return s.listeners(port)
}

func mustWriteAssetIndex(t *testing.T, projectDir string) {
	t.Helper()
	assetDir := filepath.Join(projectDir, "assets")
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assetDir, "index.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("write assets/index.json: %v", err)
	}
}

func writeTestRuntimeExecutable(t *testing.T, path string, logPath string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir runtime dir: %v", err)
	}

	var script string
	if runtime.GOOS == "windows" {
		script = fmt.Sprintf("@echo off\r\ncd > %q\r\nfor %%%%a in (%%*) do @echo %%%%a>>%q\r\necho SPX_PROJECT_DIR=%%SPX_PROJECT_DIR%%>>%q\r\necho SPX_ASSET_DIR=%%SPX_ASSET_DIR%%>>%q\r\necho SPX_SESSION_DIR=%%SPX_SESSION_DIR%%>>%q\r\n", logPath, logPath, logPath, logPath, logPath)
	} else {
		script = fmt.Sprintf("#!/bin/sh\npwd > %q\nprintf '%%s\\n' \"$@\" >> %q\nprintf 'SPX_PROJECT_DIR=%%s\\nSPX_ASSET_DIR=%%s\\nSPX_SESSION_DIR=%%s\\n' \"$SPX_PROJECT_DIR\" \"$SPX_ASSET_DIR\" \"$SPX_SESSION_DIR\" >> %q\n", logPath, logPath, logPath)
	}
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write runtime executable: %v", err)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func workingDirectory(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func assertWorkingDirectory(t *testing.T, want string) {
	t.Helper()
	if got := workingDirectory(t); got != want {
		t.Fatalf("working directory changed from %q to %q", want, got)
	}
}

func assertSameDirectory(t *testing.T, got, want string) {
	t.Helper()
	gotInfo, err := os.Stat(got)
	if err != nil {
		t.Fatalf("stat runtime working directory %q: %v", got, err)
	}
	wantInfo, err := os.Stat(want)
	if err != nil {
		t.Fatalf("stat expected runtime working directory %q: %v", want, err)
	}
	if !os.SameFile(gotInfo, wantInfo) {
		t.Fatalf("runtime working directory = %q, want %q", got, want)
	}
}
