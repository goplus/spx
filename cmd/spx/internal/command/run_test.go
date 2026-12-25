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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/interpsession"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/scaffold"
	"github.com/goplus/spx/v4/internal/webserver"
)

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
	libPath := filepath.Join(generatedDir, libraryFileName(engineName, runtime.GOOS, runtime.GOARCH))
	if err := os.WriteFile(libPath, []byte("bridge"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{interpsession.ProjectDirEnv, interpsession.AssetDirEnv, interpsession.SessionDirEnv} {
		t.Setenv(key, "/stale")
	}

	cmd := CmdTool{
		TargetDir: projectDir, ProjectDir: generatedDir,
		RuntimePath: runtimePath, LibPath: libPath,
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
	binDir := t.TempDir()
	projectDir := t.TempDir()
	mustWriteAssetIndex(t, projectDir)
	runtimeTempDir := filepath.Join(projectDir, ".temp")
	logPath := filepath.Join(t.TempDir(), "runtime.log")
	version := "9.9.9-test"

	runtimeName := "gdspxrt" + version + executableSuffix(runtime.GOOS)
	writeTestRuntimeExecutable(t, filepath.Join(binDir, runtimeName), logPath)
	if err := os.WriteFile(filepath.Join(binDir, "gdspxrt"+version+".pck"), []byte("runtime pack"), 0o644); err != nil {
		t.Fatalf("write runtime pack: %v", err)
	}

	libName := libraryFileName(engineName, runtime.GOOS, runtime.GOARCH)
	if err := os.WriteFile(filepath.Join(binDir, libName), []byte("shared library"), 0o755); err != nil {
		t.Fatalf("write shared library: %v", err)
	}

	cmd := CmdTool{
		BinDir:    binDir,
		TargetDir: projectDir,
		Version:   version,
	}

	before := workingDirectory(t)
	if err := cmd.RunInterpreted("--path", "ignored"); err != nil {
		t.Fatalf("RunInterpreted returned error: %v", err)
	}
	assertWorkingDirectory(t, before)
	wantRuntimePath := filepath.Join(binDir, runtimeName)
	if cmd.RuntimePath != wantRuntimePath {
		t.Fatalf("runtime path = %q, want %q", cmd.RuntimePath, wantRuntimePath)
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
	binDir := t.TempDir()
	version := "9.9.9-failure-test"
	runtimeName := "gdspxrt" + version + executableSuffix(runtime.GOOS)
	runtimePath := filepath.Join(binDir, runtimeName)
	writeCommandTestFile(t, runtimePath, "not an executable")
	writeCommandTestFile(t, filepath.Join(binDir, "gdspxrt"+version+".pck"), "runtime pack")
	libPath := filepath.Join(binDir, libraryFileName(engineName, runtime.GOOS, runtime.GOARCH))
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
					TargetDir:   projectDir,
					RuntimePath: runtimePath, LibPath: libPath,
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
					BinDir:    binDir, Version: version,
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
	binDir := t.TempDir()
	version := "9.9.9-test"
	runtimeName := "gdspxrt" + version
	if runtime.GOOS == "windows" {
		runtimeName += ".exe"
	}
	runtimePathWant := filepath.Join(binDir, runtimeName)
	if err := os.WriteFile(runtimePathWant, []byte("external runtime"), 0o755); err != nil {
		t.Fatalf("write external runtime: %v", err)
	}
	packPathWant := filepath.Join(binDir, "gdspxrt"+version+".pck")
	if err := os.WriteFile(packPathWant, []byte("external pack"), 0o644); err != nil {
		t.Fatalf("write external runtime pack: %v", err)
	}
	libName := libraryFileName(engineName, runtime.GOOS, runtime.GOARCH)
	libPathWant := filepath.Join(binDir, libName)
	if err := os.WriteFile(libPathWant, []byte("external library"), 0o755); err != nil {
		t.Fatalf("write external shared library: %v", err)
	}

	cmd := CmdTool{
		BinDir:  binDir,
		Version: version,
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

func TestPreviewRequiresProjectLock(t *testing.T) {
	cmd := newWebExportFixture(t, webmode.Normal)
	const state = "1234 8106 true"
	writeCommandTestFile(t, cmd.webServerPIDPath(), state)
	if err := os.Remove(setInitTestTemp(t)); err != nil {
		t.Fatal(err)
	}
	if err := cmd.RunWeb(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("start without project lock: %v", err)
	}
	if err := cmd.StopWeb(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stop without project lock: %v", err)
	}
	cmd.Args.CmdName = "exportweb"
	t.Setenv("SPX_WATCH_PID", "1234")
	if err := cmd.ExportWeb(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("watch export without project lock: %v", err)
	}
	if got := readTestFile(t, cmd.webServerPIDPath()); got != state {
		t.Fatalf("preview record changed without lock: %q", got)
	}
}

func TestPreviewRequiresDedicatedStdout(t *testing.T) {
	server := &exec.Cmd{Stdout: io.Discard}
	if _, err := startPreview(server); err == nil || !strings.Contains(err.Error(), "Stdout") {
		t.Fatalf("preview with redirected stdout: %v", err)
	}
}

func TestPreviewStartupTimeoutReapsServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires sleep")
	}
	server := exec.CommandContext(t.Context(), "sleep", "60")
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := waitForPreview(server, nil, time.Millisecond); err == nil || !strings.Contains(err.Error(), "did not report a listening port") {
		t.Fatalf("preview timeout: %v", err)
	}
	if server.ProcessState == nil || server.ProcessState.Success() {
		t.Fatalf("unresponsive preview was not terminated: %v", server.ProcessState)
	}
}

func TestRunWebServerLifecycle(t *testing.T) {
	for _, scenario := range []string{"running", "browser failure", "python3 preferred", "early failure", "invalid response", "missing python", "start failure", "no browser", "watch", "pid write failure"} {
		t.Run(scenario, func(t *testing.T) {
			logPath := filepath.Join(t.TempDir(), "commands.log")
			t.Setenv("SPX_SERVER_LOG", logPath)
			// Removing this directory lets the owned fixture exit without a signal.
			t.Setenv("SPX_SERVER_LIFETIME", t.TempDir())
			const python = `printf '%s\n' "$*" >> "$SPX_SERVER_LOG"
echo 8060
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
			case "invalid response":
				tools["python"] = "echo; " + python
				wantError = "exited early"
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
			cmd := newWebExportFixture(t, webmode.Normal)
			cmd.ServerPort = 8060
			binDir := installCommandTestTools(t, tools)
			if scenario == "start failure" {
				// LookPath succeeds, but the executable's interpreter is missing.
				if err := os.WriteFile(filepath.Join(binDir, "python"), []byte("#!/missing-spx-test-interpreter\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			cmd.Args.NoBrowser = scenario == "no browser"
			cmd.Args.Watch = scenario == "watch"
			if scenario == "pid write failure" {
				if err := os.Mkdir(cmd.ProjectDir, 0o755); err != nil {
					t.Fatal(err)
				}
				restrictCommandTestPath(t, cmd.TargetDir, 0o555)
			}
			err := cmd.RunWeb()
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
			if cmd.Args.Watch {
				wantArgs += " --watch"
			}
			if !strings.Contains(calls, wantArgs+" ") || !strings.Contains(calls, " --spx-project=") {
				t.Fatalf("server invocation = %q, want %q", calls, wantArgs)
			}
			if scenario == "running" && (!strings.Contains(calls, "browser ") || !strings.Contains(calls, "http://127.0.0.1:8060")) {
				t.Fatalf("browser did not receive local URL: %s", calls)
			}
			if cmd.Args.NoBrowser && strings.Contains(calls, "browser ") {
				t.Fatalf("unexpected browser: %s", calls)
			}
			if err := cmd.StopWeb(); err != nil {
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
			installCommandTestTools(t, map[string]string{"ps": "exit 1"})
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
				writeCommandTestFile(t, pidPath, "37 8060 false")
			case "invalid pid":
				writeCommandTestFile(t, pidPath, "invalid")
			}
			err := cmd.StopWeb()
			if scenario == "directory" {
				if err == nil || !strings.Contains(err.Error(), "failed to read web server pid") {
					t.Fatalf("PID read error = %v", err)
				}
				if _, err := cmd.ensureWebServer(0); err == nil || !strings.Contains(err.Error(), "failed to read web server pid") {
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

func TestPreviewRetainsStateOnStopFailure(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("requires a known PID limit")
	}
	cmd := CmdTool{TargetDir: t.TempDir(), BinDir: t.TempDir()}
	// Simulate the watcher exiting between ps and kill. Use a PID outside
	// the kernel's PID range so no running process can receive a signal.
	const pid = "2147483647"
	const state = pid + " 8060 true"
	writeCommandTestFile(t, cmd.webServerPIDPath(), state)
	started := filepath.Join(cmd.TargetDir, "started")
	t.Setenv("SPX_STARTED", started)
	installCommandTestTools(t, map[string]string{
		"ps":     "echo gdspx_web_server.py " + webserver.Project(cmd.TargetDir) + " " + webserver.Worktree(cmd.BinDir),
		"python": `echo started > "$SPX_STARTED"; echo 8061`,
	})
	check := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "stop web server "+pid) {
			t.Fatalf("expected stop failure, got %v", err)
		}
		if got := readTestFile(t, cmd.webServerPIDPath()); got != state {
			t.Fatalf("failed stop changed preview record to %q", got)
		}
	}
	check(cmd.StopWeb())
	for _, port := range []int{8060, 0} {
		cmd.ServerPort = port
		_, err := cmd.ensureWebServer(0)
		check(err)
		// Only an automatic port allows a replacement to start before stopping.
		if fileExists(started) != (port == 0) {
			t.Fatalf("unexpected preview startup order on port %d", port)
		}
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
			cmd := newWebExportFixture(t, webmode.Normal)
			writeSPXRepoMarker(t, cmd.TargetDir)
			t.Setenv("SPX_BIN", "")
			wasm := filepath.Join(cmd.BinDir, "ispx.wasm")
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
				"go": `test "$PWD" = "$SPX_WEB_PROJECT_DIR"
test "$*" = "run ./internal/cmd/buildctl setup preview"
test "$SPX_BIN/ispx.wasm" = "$SPX_WASM"
echo install >> "$SPX_STEPS"
if [ "$SPX_FAIL_AT" = install ]; then exit 11; fi
echo wasm > "$SPX_WASM"`,
				"python": `test -f "$SPX_ARCHIVE"
echo serve >> "$SPX_STEPS"
exit 13`,
			})
			err := cmd.RunWeb()
			if tt.step == "export" {
				if err == nil || !strings.Contains(err.Error(), "contains neither") {
					t.Fatalf("expected missing assets before serving, got %v", err)
				}
			} else if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != tt.code {
				t.Fatalf("RunWeb = %v, want exit code %d", err, tt.code)
			}
			if got := strings.Join(strings.Fields(readTestFile(t, log)), " "); got != tt.calls {
				t.Fatalf("steps = %q, want %q", got, tt.calls)
			}
		})
	}
}

func TestWebSetupRespectsInstallationOwnership(t *testing.T) {
	for _, scenario := range []string{"standalone", "custom bin", "other checkout", "redirected bin"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("SPX_BIN", "")
			cmd := newWebExportFixture(t, webmode.Normal)
			if scenario != "standalone" {
				writeSPXRepoMarker(t, cmd.TargetDir)
			}
			switch scenario {
			case "custom bin":
				cmd.BinDir = filepath.Join(cmd.TargetDir, "tools")
			case "other checkout":
				other := t.TempDir()
				writeSPXRepoMarker(t, other)
				cmd.BinDir = spxpath.WorktreeBin(other)
			case "redirected bin":
				t.Setenv("SPX_BIN", cmd.BinDir)
				cmd.TargetDir = t.TempDir()
			}
			installCommandTestTools(t, map[string]string{"go": "exit 19"})
			assets := cmd.webRuntime(webmode.Normal)
			writeWebEngine(t, assets.templateDir, "web entry")
			if err := os.Remove(assets.wasmPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			err := cmd.RunWeb()
			if _, ran := errors.AsType[*exec.ExitError](err); ran || !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "make build-wasm") {
				t.Fatalf("expected manual repair hint without setup, got %v", err)
			}
		})
	}
}

func TestWebSetupRepairsExternalGameRuntimeOnce(t *testing.T) {
	cmd := newWebExportFixture(t, webmode.Normal)
	writeSPXRepoMarker(t, cmd.TargetDir)
	t.Setenv("SPX_OWNER", cmd.TargetDir)
	t.Setenv("SPX_BIN", "")
	cmd.TargetDir = t.TempDir()
	t.Chdir(cmd.TargetDir)
	t.Setenv("GOWORK", filepath.Join(cmd.TargetDir, "go.work"))
	assets := cmd.webRuntime(webmode.Normal)
	engine := filepath.Join(assets.templateDir, "engine.wasm")
	runner := filepath.Join(assets.interpreterDir, "runner.html")
	t.Setenv("SPX_ENGINE", engine)
	t.Setenv("SPX_RUNNER", runner)
	installCommandTestTools(t, map[string]string{"go": `test "$PWD" = "$SPX_OWNER"
test "$SPX_BIN" = "$PWD/.spx/bin"
test "$GOWORK" = off
echo "$*" >> "$SPX_STEPS"
echo engine > "$SPX_ENGINE"
echo runner > "$SPX_RUNNER"
echo wasm > "$SPX_BIN/ispx.wasm"`})

	for _, tt := range []struct {
		name  string
		empty bool
		files []string
	}{
		{"missing engine", false, []string{engine}},
		{"empty engine", true, []string{engine}},
		{"missing script", false, []string{runner}},
		{"empty wasm", true, []string{assets.wasmPath}},
		{"both missing", false, []string{engine, assets.wasmPath}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, file := range tt.files {
				if tt.empty {
					writeCommandTestFile(t, file, "")
				} else if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
			}
			log := filepath.Join(t.TempDir(), "calls")
			t.Setenv("SPX_STEPS", log)
			for range 2 {
				if err := cmd.ensureWebRuntime(); err != nil {
					t.Fatal(err)
				}
			}
			if got := readTestFile(t, log); got != "run ./internal/cmd/buildctl setup preview\n" {
				t.Fatalf("setup calls = %q", got)
			}
		})
	}
}

func TestRunWebPreservesExportWhenEngineIsIncomplete(t *testing.T) {
	t.Setenv("SPX_BIN", "")
	for _, name := range []string{"engine.html", "engine.js", "engine.wasm", "engine.zip"} {
		t.Run(name, func(t *testing.T) {
			cmd := newWebExportFixture(t, webmode.Normal)
			writeSPXRepoMarker(t, cmd.TargetDir)
			assets := cmd.webRuntime(webmode.Normal)
			previous := filepath.Join(cmd.WebDir, "index.html")
			writeCommandTestFile(t, previous, "previous export")
			for _, file := range []string{filepath.Join(assets.templateDir, name), assets.wasmPath} {
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
			}
			installCommandTestTools(t, map[string]string{"go": "exit 19"})
			err := cmd.RunWeb()
			if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 19 {
				t.Fatalf("missing setup failure: %v", err)
			}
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
	cmd := newWebExportFixture(t, webmode.Normal)
	assets := cmd.webRuntime(webmode.Normal)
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
			cmd := CmdTool{TargetDir: root, BinDir: root, Version: version, RuntimePath: "previous runtime"}
			if err := cmd.RunInterpreted(); err == nil || !strings.Contains(err.Error(), "invalid runtime version") {
				t.Fatalf("invalid version error = %v", err)
			}
			if cmd.RuntimePath != "previous runtime" {
				t.Fatalf("failed selection replaced runtime path: %q", cmd.RuntimePath)
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Fatalf("invalid runtime selection created session files: %v, %v", entries, err)
			}
		})
	}
	for _, kind := range []string{"runtime and library", "runtime pack", "library"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			cmd := &CmdTool{BinDir: root, Version: "9.9.9-missing-test"}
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
			cmd := &CmdTool{TargetDir: root, BinDir: filepath.Join(root, "bin"), Version: "9.9.9-missing-test"}
			if err := cmd.parseCommandLineArgs(cmd.initializeFlags()); err != nil {
				t.Fatal(err)
			}
			if err := cmd.handleInterpretedRunCommand(); err == nil || !strings.Contains(err.Error(), "runtime assets not available") {
				t.Fatalf("run error = %v", err)
			}
			if cmd.RuntimePath != "" {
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
			cmd := &CmdTool{TargetDir: root, RuntimePath: filepath.Join(bin, "engine"), LibPath: filepath.Join(root, "bridge.so")}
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
				if err := os.Remove(cmd.RuntimePath); err != nil {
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

func newPreviewFixture(t *testing.T) *CmdTool {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires Unix process inspection")
	}
	for _, tool := range []string{"python3", "ps"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not available", tool)
		}
	}
	script, err := os.ReadFile("../../template/project/.godot/gdspx_web_server.py")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "space in path")
	project := filepath.Join(dir, "project")
	writeCommandTestFile(t, filepath.Join(project, ".godot", "gdspx_web_server.py"), string(script))
	cmd := &CmdTool{TargetDir: dir, ProjectDir: project, WebDir: filepath.Join(project, ".builds", "web"), BinDir: t.TempDir()}
	t.Cleanup(func() {
		if err := cmd.StopWeb(); err != nil {
			t.Error(err)
		}
	})
	return cmd
}

func TestPreviewPortsAndProjectIsolation(t *testing.T) {
	preview := func() (*CmdTool, int) {
		t.Helper()
		cmd := newPreviewFixture(t)
		port, err := cmd.ensureWebServer(0)
		if err != nil {
			t.Fatal(err)
		}
		return cmd, port
	}
	first, port := preview()
	second, other := preview()
	if port == other {
		t.Fatalf("two projects sharing port %d", port)
	}
	previous, err := first.previewState()
	if err != nil {
		t.Fatal(err)
	}
	// A preview started before --watch was introduced must still be reusable.
	writeCommandTestFile(t, first.webServerPIDPath(), fmt.Sprintf("%d %d\n", previous.pid, port))
	if again, err := first.ensureWebServer(0); err != nil || again != port {
		t.Fatalf("reuse preview = %d, %v, want %d", again, err, port)
	}
	// A failed mode change on an automatic port must keep the old server.
	broken := *first
	broken.ProjectDir = t.TempDir() // No server script.
	if _, err := broken.ensureWebServer(time.Now().UnixNano()); err == nil {
		t.Fatal("started a watcher without its script")
	}
	if !previous.belongsTo(webserver.Project(first.TargetDir), first.BinDir) {
		t.Fatal("lost previous preview on failed mode change")
	}
	first.ServerPort = other
	if _, err := first.ensureWebServer(0); err == nil || !strings.Contains(err.Error(), "is in use") {
		t.Fatalf("expected explicit port conflict, got %v", err)
	}
	first.ServerPort = 0
	if again, err := first.ensureWebServer(0); err != nil || again != port {
		t.Fatalf("lost previous preview on conflict: %d, %v", again, err)
	}
	for _, requested := range []int{port, 0} {
		previous := readTestFile(t, first.webServerPIDPath())
		first.BinDir, first.ServerPort = t.TempDir(), requested
		if got, err := first.ensureWebServer(0); err != nil || requested != 0 && got != requested {
			t.Fatalf("switch installation on port %d: %d, %v", requested, got, err)
		}
		if readTestFile(t, first.webServerPIDPath()) == previous {
			t.Fatal("reused preview from another installation")
		}
	}
	// Copying a PID file from another project must never grant ownership.
	foreign := &CmdTool{TargetDir: t.TempDir()}
	writeCommandTestFile(t, foreign.webServerPIDPath(), readTestFile(t, second.webServerPIDPath()))
	if err := foreign.StopWeb(); err != nil {
		t.Fatal(err)
	}
	if again, err := second.ensureWebServer(0); err != nil || again != other {
		t.Fatalf("foreign stop affected preview: %d, %v", again, err)
	}
}

func TestWatchExporterLifetime(t *testing.T) {
	cli, err := cliPath()
	if err != nil {
		t.Fatal(err)
	}
	cmd := CmdTool{BinDir: filepath.Dir(cli), WebDir: filepath.Join(t.TempDir(), "web")}
	if got, err := cmd.watchCLI(); err != nil || got != cli {
		t.Fatalf("installed exporter = %q, %v, want %q", got, err, cli)
	}

	// Simulate go run with a separate runtime installation. The watcher
	// must be able to execute its copy independently of the parent binary.
	cmd.BinDir = t.TempDir()
	exporter, err := cmd.watchCLI()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(exporter) != filepath.Dir(cmd.WebDir) {
		t.Fatalf("expected exporter alongside the served directory, got %q", exporter)
	}
	if err := exec.CommandContext(t.Context(), exporter, "-test.run=^$").Run(); err != nil {
		t.Fatalf("run retained exporter: %v", err)
	}
	cmd.BinDir = t.TempDir()
	if other, err := cmd.watchCLI(); err != nil || other == exporter {
		t.Fatalf("another worktree reused exporter %q: %v", other, err)
	}
}

func TestWatchRejectsBlockedProject(t *testing.T) {
	cmd := newWebExportFixture(t, webmode.Normal)
	cmd.Args.Watch = true
	writeCommandTestFile(t, cmd.ProjectDir, "keep")
	if err := cmd.RunWeb(); err == nil || !strings.Contains(err.Error(), "expected a directory") {
		t.Fatalf("watch with blocked output: %v", err)
	}
	installCommandTestTools(t, map[string]string{"python3": "exit 1"})
	_, err := cmd.previewCommand(webserver.Project(cmd.TargetDir), 1)
	if failure, ok := errors.AsType[*os.PathError](err); !ok || failure.Path != cmd.ProjectDir {
		t.Fatalf("expected exporter copy to fail at %q, got %v", cmd.ProjectDir, err)
	}
	if got := readTestFile(t, cmd.ProjectDir); got != "keep" {
		t.Fatal("overwrote the blocking file")
	}
}

func TestStoppedWatcherCannotPublish(t *testing.T) {
	cmd := newWebExportFixture(t, webmode.Normal)
	page := filepath.Join(cmd.WebDir, "index.html")
	writeCommandTestFile(t, page, "newer preview")
	writeCommandTestFile(t, cmd.webServerPIDPath(), "123 8106 true")
	cmd.Args.CmdName = "exportweb"
	t.Setenv("SPX_WATCH_PID", "456")
	if err := cmd.ExportWeb(); err == nil || !strings.Contains(err.Error(), "no longer active") {
		t.Fatalf("stale watcher: %v", err)
	}
	if err := os.Remove(cmd.webServerPIDPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cmd.webServerPIDPath(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmd.ExportWeb(); err == nil || !strings.Contains(err.Error(), "failed to read web server pid") {
		t.Fatalf("unreadable preview state: %v", err)
	}
	if got := readTestFile(t, page); got != "newer preview" {
		t.Fatalf("replaced newer preview: %s", got)
	}
}

func TestWebLiveReload(t *testing.T) {
	cmd := newPreviewFixture(t)
	index := filepath.Join(cmd.WebDir, "index.html")
	writeCommandTestFile(t, index, "<body>preview</body>")
	main := filepath.Join(cmd.TargetDir, "main.spx")
	// Simulate a save after the first pack but before the watcher starts.
	watchSince := time.Now().Add(-time.Second).UnixNano()
	writeCommandTestFile(t, main, "updated")
	writeCommandTestFile(t, filepath.Join(cmd.TargetDir, "assets", "project", "generated.spx"), "")
	server, err := cmd.previewCommand(webserver.Project(cmd.TargetDir), watchSince)
	if err != nil {
		t.Fatal(err)
	}
	// Replace only the exporter. Run the actual server and poll its HTTP API.
	exporter := filepath.Join(cmd.BinDir, "spx")
	if err := os.WriteFile(exporter, []byte(`#!/bin/sh
set -eu
test "$*" = exportweb && test "$0" = "$SPX_BIN/spx" && test "$SPX_WATCH_PID" = "$PPID" || exit 2
if [ -e assets/sprites/project/broken ]; then echo "bad asset"; exit 1; fi
/bin/cat main.spx > project/.builds/web/game.zip
echo generated > project/generated.spx
echo generated > assets/project/generated.spx
echo generated > assets/sprite.import
echo generated > xgo_autogen.go
`), 0o755); err != nil {
		t.Fatal(err)
	}
	i := slices.Index(server.Args, "--watch")
	if i < 0 {
		t.Fatal("missing --watch")
	}
	server.Args[i+1] = exporter
	port, err := startPreview(server)
	if err != nil {
		t.Fatal(err)
	}
	// A repeated runweb --watch must keep this watcher and its revision.
	writeCommandTestFile(t, cmd.webServerPIDPath(), fmt.Sprintf("%d %d true", server.Process.Pid, port))
	if again, err := cmd.ensureWebServer(time.Now().UnixNano()); err != nil || again != port {
		t.Fatalf("reuse watcher = %d, %v, want %d", again, err, port)
	}
	client := http.Client{Timeout: 3 * time.Second}
	get := func(path string) string {
		t.Helper()
		response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/%s", port, path))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil || response.StatusCode != 200 {
			t.Fatalf("GET %s: %s, %v", path, response.Status, err)
		}
		return string(body)
	}
	waitFor := func(revision int, message string) {
		t.Helper()
		var status struct {
			Revision int
			Error    string
		}
		for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if err := json.Unmarshal([]byte(get(".spx-reload")), &status); err != nil {
				t.Fatal(err)
			}
			if status.Revision == revision && status.Error == message {
				return
			}
		}
		t.Fatalf("live status = %+v, want revision %d, error %q", status, revision, message)
	}
	page := get("index.html?test")
	if !strings.Contains(page, "/.spx-reload") || strings.Contains(readTestFile(t, index), "/.spx-reload") {
		t.Fatal("reload script should only appear in served pages")
	}
	if !strings.Contains(page, fmt.Sprintf("status.pid !== %d", server.Process.Pid)) {
		t.Fatal("a restarted server must invalidate the previous page even with the same revision")
	}
	waitFor(1, "")
	// Unlike assets/project, deeper folders named project are packed.
	broken := filepath.Join(cmd.TargetDir, "assets", "sprites", "project", "broken")
	writeCommandTestFile(t, broken, "bad")
	waitFor(1, "bad asset")
	if got := get("game.zip"); got != "updated" {
		t.Fatalf("lost last valid game: %q", got)
	}
	if err := os.Remove(broken); err != nil {
		t.Fatal(err)
	}
	waitFor(2, "")

	// Simulate an editor replacing a file without changing its mtime or size.
	info, err := os.Stat(main)
	if err != nil {
		t.Fatal(err)
	}
	replacement := main + ".tmp"
	writeCommandTestFile(t, replacement, "changed")
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, main); err != nil {
		t.Fatal(err)
	}
	waitFor(3, "")
	if got := get("game.zip"); got != "changed" {
		t.Fatalf("missed atomic save: %q", got)
	}

	writeCommandTestFile(t, filepath.Join(cmd.TargetDir, "helper.xgo"), "func score() int { return 42 }\n")
	waitFor(4, "")
	writeCommandTestFile(t, filepath.Join(cmd.TargetDir, "gox.mod"), "project main.spx Game github.com/goplus/spx/v4 math\nclass -embed *.actor SpriteImpl\n")
	waitFor(5, "")
	writeCommandTestFile(t, filepath.Join(cmd.TargetDir, "Hero.actor"), "onStart => {}\n")
	waitFor(6, "")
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
