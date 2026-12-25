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
	"embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestClearBuildRemovesArtifactsOnly(t *testing.T) {
	projectDir := t.TempDir()
	buildDir := filepath.Join(projectDir, ".builds")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s) returned error: %v", buildDir, err)
	}
	if err := os.WriteFile(filepath.Join(buildDir, "artifact"), []byte("build"), 0o644); err != nil {
		t.Fatalf("WriteFile(build artifact) returned error: %v", err)
	}
	projectFile := filepath.Join(projectDir, "project.gd")
	if err := os.WriteFile(projectFile, []byte("project"), 0o644); err != nil {
		t.Fatalf("WriteFile(project file) returned error: %v", err)
	}

	cmd := CmdTool{ProjectDir: projectDir}
	if err := cmd.ClearBuild(); err != nil {
		t.Fatalf("ClearBuild() returned error: %v", err)
	}
	if _, err := os.Stat(buildDir); !os.IsNotExist(err) {
		t.Fatalf("build directory still exists or returned unexpected error: %v", err)
	}
	if _, err := os.Stat(projectFile); err != nil {
		t.Fatalf("project file was removed: %v", err)
	}
}

func TestEnsureGoModPreservesExistingModule(t *testing.T) {
	for _, module := range []struct{ name, content string }{
		{"single-line replacement", "module example.com/game\n\n// Keep the selected dependency.\nreplace github.com/goplus/spx/v4 => ../../.. // stale local path\n"},
		{"CRLF replacement block", "module example.com/game\r\n\r\nreplace (\r\n\tgithub.com/goplus/spx/v4 => ../../.. // keep this comment\r\n)\r\n\r\n"},
		{"no replacement", "// User-owned module without a replacement.\nmodule example.com/game\n"},
	} {
		t.Run(module.name, func(t *testing.T) {
			cmd := CmdTool{TargetDir: t.TempDir(), GoModTemplate: "must not replace existing content"}
			goModPath := filepath.Join(cmd.TargetDir, "go.mod")
			writeCommandTestFile(t, goModPath, module.content)
			if err := cmd.ensureGoMod(); err != nil {
				t.Fatal(err)
			}
			if got := readTestFile(t, goModPath); got != module.content {
				t.Fatalf("go.mod changed: got %q, want %q", got, module.content)
			}
		})
	}
}

func TestEnsureGoModCreatesExternalScaffoldOnce(t *testing.T) {
	targetDir := t.TempDir()
	const template = "module example.com/game\r\n\r\n// Exact scaffold bytes.\r\n"
	cmd := CmdTool{TargetDir: targetDir, GoModTemplate: template}
	for range 2 {
		if err := cmd.ensureGoMod(); err != nil {
			t.Fatal(err)
		}
		if got := readTestFile(t, filepath.Join(targetDir, "go.mod")); got != template {
			t.Fatalf("go.mod = %q, want %q", got, template)
		}
		cmd.GoModTemplate = "must not replace the existing scaffold"
	}
}

func TestEnsureGoModReportsScaffoldErrors(t *testing.T) {
	targetDir := filepath.Join(t.TempDir(), "missing parent", "project")
	cmd := CmdTool{TargetDir: targetDir, GoModTemplate: "module example.com/game\n"}
	if err := cmd.ensureGoMod(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing target error = %v", err)
	}
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("failed scaffold unexpectedly created the target: %v", err)
	}

	targetDir = t.TempDir()
	goModPath := filepath.Join(targetDir, "go.mod")
	if err := os.Mkdir(goModPath, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd.TargetDir = targetDir
	if err := cmd.ensureGoMod(); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("non-file module error = %v", err)
	}
	if info, err := os.Stat(goModPath); err != nil || !info.IsDir() {
		t.Fatalf("non-file go.mod was changed: %v", err)
	}

	t.Run("inaccessible module", func(t *testing.T) {
		targetDir := t.TempDir()
		goModPath := filepath.Join(targetDir, "go.mod")
		writeCommandTestFile(t, goModPath, "module example.com/keep\n")
		restrictCommandTestPath(t, targetDir, 0o600)
		cmd := CmdTool{TargetDir: targetDir, GoModTemplate: "must not replace existing module"}
		if err := cmd.ensureGoMod(); !errors.Is(err, os.ErrPermission) {
			t.Fatalf("inaccessible module error = %v, want permission error", err)
		}
		if err := os.Chmod(targetDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if got := readTestFile(t, goModPath); got != "module example.com/keep\n" {
			t.Fatalf("failed module inspection changed go.mod: %q", got)
		}
	})
}

func TestPrepareModulePreservesLocalProjectFiles(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	target := setupLocalSPXProject(t)
	cmd := CmdTool{TargetDir: target}
	module := filepath.Join(target, "go.mod")
	source := filepath.Join(target, "xgo_autogen.go")
	writeCommandTestFile(t, source, "existing source")
	if err := cmd.prepareModule(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(module); !os.IsNotExist(err) {
		t.Fatalf("unexpected local go.mod: %v", err)
	}

	writeCommandTestFile(t, module, "module example.com/game\n")
	if err := cmd.prepareModule(); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, module); got != "module example.com/game\n" {
		t.Fatalf("local module changed: %q", got)
	}
	if got := readTestFile(t, source); got != "existing source" {
		t.Fatalf("local source changed: %q", got)
	}
}

func TestPrepareModuleTidy(t *testing.T) {
	for _, code := range []string{"0", "23"} {
		t.Run("exit "+code, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Chdir(root)
			target := filepath.Join(root, "source project")
			project := filepath.Join(target, "project")
			if err := os.MkdirAll(project, 0o755); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(target, "xgo_autogen.go")
			writeCommandTestFile(t, source, "existing source")
			t.Setenv("SPX_TIDY_TEST_EXIT", code)
			t.Setenv("SPX_TIDY_TARGET", target)
			installCommandTestTools(t, map[string]string{"go": `test "$PWD" = "$SPX_TIDY_TARGET"
test "$*" = "mod tidy"
test -f project/spx_tidy_*.go
exit "$SPX_TIDY_TEST_EXIT"`})
			cmd := CmdTool{TargetDir: target, ProjectDir: project}
			err = cmd.prepareModule()
			if code == "0" {
				if err != nil {
					t.Fatal(err)
				}
			} else if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 23 {
				t.Fatalf("tidy error = %v, want wrapped exit status 23", err)
			}
			assertWorkingDirectory(t, root)
			if got := readTestFile(t, source); got != "existing source" {
				t.Fatalf("tidy changed existing source: %q", got)
			}
			if matches, err := filepath.Glob(filepath.Join(project, "spx_tidy_*.go")); err != nil || len(matches) != 0 {
				t.Fatalf("temporary sources after tidy = %v, %v", matches, err)
			}
		})
	}
}

func TestPrepareModuleRejectsBlockedFiles(t *testing.T) {
	for _, stage := range []string{"project module", "temporary Go source"} {
		t.Run(stage, func(t *testing.T) {
			cmd := CmdTool{TargetDir: t.TempDir(), ProjectDir: t.TempDir()}
			module := filepath.Join(cmd.TargetDir, "go.mod")
			if stage == "project module" {
				if err := os.Mkdir(module, 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				writeCommandTestFile(t, module, "module example.com/test\n")
				writeCommandTestFile(t, filepath.Join(cmd.ProjectDir, "blocked"), "file")
				cmd.ProjectDir = filepath.Join(cmd.ProjectDir, "blocked")
			}
			if err := cmd.prepareModule(); err == nil || !strings.Contains(err.Error(), "prepare "+stage) {
				t.Fatalf("prepareModule = %v, want failure in %s", err, stage)
			}
		})
	}
}

func TestPrepareModulePreservesTidyAndCleanupFailures(t *testing.T) {
	for _, exitCode := range []string{"0", "23"} {
		t.Run("tidy exit "+exitCode, func(t *testing.T) {
			root := t.TempDir()
			project := filepath.Join(root, "project")
			if err := os.Mkdir(project, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("SPX_TIDY_TEST_EXIT", exitCode)
			installCommandTestTools(t, map[string]string{"go": `set -- project/spx_tidy_*.go
/bin/rm "$1"
/bin/mkdir "$1"
printf keep > "$1/keep"
exit "$SPX_TIDY_TEST_EXIT"
`})
			cmd := CmdTool{TargetDir: root, ProjectDir: project}
			err := cmd.prepareModule()
			if err == nil || !strings.Contains(err.Error(), "remove temporary Go source") {
				t.Fatalf("cleanup error = %v", err)
			}
			cleanupErr, ok := errors.AsType[*os.PathError](err)
			if !ok || filepath.Dir(cleanupErr.Path) != project {
				t.Fatalf("cleanup error lost its path: %v", err)
			}
			exitErr, failed := errors.AsType[*exec.ExitError](err)
			if exitCode == "23" {
				if !strings.Contains(err.Error(), "prepare module dependencies") || !failed || exitErr.ExitCode() != 23 {
					t.Fatalf("cleanup masked the tidy failure: %v", err)
				}
			} else if failed {
				t.Fatalf("successful tidy reported an exit failure: %v", err)
			}
			if got := readTestFile(t, filepath.Join(cleanupErr.Path, "keep")); got != "keep" {
				t.Fatalf("cleanup removed replacement contents: %q", got)
			}
		})
	}
}

func TestCommandsImportingAssets(t *testing.T) {
	var got []string
	for _, spec := range commandSpecs {
		if spec.importAssets {
			got = append(got, spec.name)
		}
	}
	slices.Sort(got)
	want := []string{"build", "editor", "export", "exportapk", "exportios", "exportpack", "exporttemplateweb", "rune"}
	if !slices.Equal(got, want) {
		t.Fatalf("commands importing assets = %v, want %v", got, want)
	}
}

func TestProjectImportTimeout(t *testing.T) {
	tests := []struct {
		name     string
		envValue string
		want     time.Duration
	}{
		{name: "uses default", envValue: "", want: defaultProjectImportTimeout},
		{name: "supports override", envValue: "90s", want: 90 * time.Second},
		{name: "trims whitespace", envValue: " 90s ", want: 90 * time.Second},
		{name: "supports disable", envValue: "0", want: 0},
		{name: "falls back for invalid value", envValue: "abc", want: defaultProjectImportTimeout},
		{name: "falls back for negative value", envValue: "-1s", want: defaultProjectImportTimeout},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(projectImportTimeoutEnvVar, tt.envValue)
			if got := projectImportTimeout(); got != tt.want {
				t.Fatalf("projectImportTimeout() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestRunCmdRejectsInvalidTargetBeforeClearing(t *testing.T) {
	for _, command := range []string{"clear", "clearbuild"} {
		for _, targetKind := range []string{"missing", "file", "positional", "empty"} {
			t.Run(command+"/"+targetKind, func(t *testing.T) {
				root := t.TempDir()
				t.Chdir(root)
				protected := []string{
					filepath.Join("project", ".builds", "artifact"),
					filepath.Join(".temp", "artifact"),
					"go.sum", "xgo_autogen.go",
				}
				for _, name := range protected {
					writeCommandTestFile(t, name, "keep")
				}
				target := filepath.Join(root, "invalid-target")
				args := []string{"--path", target}
				switch targetKind {
				case "file":
					writeCommandTestFile(t, target, "file")
				case "positional":
					args = []string{target}
				case "empty":
					args = []string{"--path="}
				}
				setTestCommandLine(t, append([]string{"spx", command}, args...)...)

				err := (&CmdTool{}).RunCmd("spx", ".spx", "test", embed.FS{}, "", "project")
				if err == nil {
					t.Error("RunCmd accepted an invalid target directory")
				}
				for _, name := range protected {
					if got, err := os.ReadFile(name); err != nil || string(got) != "keep" {
						t.Errorf("original directory file %s = %q, %v; want untouched", name, got, err)
					}
				}
			})
		}
	}
}

func TestProjectImportTimeoutStopsTool(t *testing.T) {
	binDir := installCommandTestTools(t, map[string]string{"godot": "exec /bin/sleep 30"})
	t.Setenv(projectImportTimeoutEnvVar, "10ms")
	cmd := &CmdTool{ProjectDir: t.TempDir(), EditorPath: filepath.Join(binDir, "godot")}
	start := time.Now()
	err := cmd.importAssets()
	if err == nil || !strings.Contains(err.Error(), "godot import timed out after 10ms") || !strings.Contains(err.Error(), projectImportTimeoutEnvVar) {
		t.Fatalf("timeout error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timed-out import took %s", elapsed)
	}
}

func TestSetupPaths(t *testing.T) {
	for _, test := range []struct {
		name, address, wantError string
		port                     int
	}{
		{"server address", "localhost:8060", "", 8060},
		{"IPv6", "[::1]:8060", "", 8060},
		{"extra port", "localhost:8060:80", "invalid server address format", 0},
		{"port overflow", ":65536", "invalid port number", 0},
		{"zero port", ":0", "invalid port number", 0},
		{"missing port", "localhost", "invalid server address format", 0},
		{"invalid port", "localhost:not-a-port", "invalid port number", 0},
		{"missing directory", "", "failed to resolve target directory", 0},
		{"file as directory", "", "not a directory", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := workingDirectory(t)
			target := t.TempDir()
			switch test.name {
			case "missing directory":
				target = filepath.Join(target, "missing")
			case "file as directory":
				target = filepath.Join(target, "file")
				writeCommandTestFile(t, target, "not a directory")
			}
			cmd := &CmdTool{Args: ExtraArgs{Path: target, ServerAddr: test.address}}
			err := cmd.setupPaths("project")
			assertWorkingDirectory(t, before)
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("setupPaths error = %v, want %q", err, test.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := filepath.EvalSymlinks(target)
			if err != nil {
				t.Fatal(err)
			}
			if cmd.ServerPort != test.port || cmd.TargetDir != resolved || cmd.Args.Path != resolved || cmd.ProjectDir != filepath.Join(resolved, "project") {
				t.Fatalf("resolved command paths/port = %+v", cmd)
			}
		})
	}
}

func TestPrepareEditorIgnoresOtherInstallations(t *testing.T) {
	name := "gdspxtest" + executableSuffix(runtime.GOOS)
	installCommandTestTools(t, map[string]string{name: "exit 0"})
	bin := t.TempDir()
	want := filepath.Join(bin, name)
	cmd := CmdTool{BinDir: bin, Version: "test"}
	if err := cmd.prepareEditor(); err != nil || cmd.EditorPath != want {
		t.Fatalf("missing local engine resolved to %q, %v, want %q", cmd.EditorPath, err, want)
	}

	writeCommandTestFile(t, want, "local engine")
	if err := cmd.prepareEditor(); err != nil || cmd.EditorPath != want {
		t.Fatalf("engine = %q, %v, want %q", cmd.EditorPath, err, want)
	}
	if info, err := os.Stat(want); err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("local engine was not made executable: %v", err)
	}
}

func TestPrepareEditorRejectsDirectory(t *testing.T) {
	cmd := CmdTool{BinDir: t.TempDir(), Version: "test"}
	path := filepath.Join(cmd.BinDir, "gdspxtest"+executableSuffix(runtime.GOOS))
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmd.prepareEditor(); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("expected editor path error for %q, got %v", path, err)
	}
}

func TestPrepareEditorReportsPermissionRepairFailure(t *testing.T) {
	bin := t.TempDir()
	binary := filepath.Join(bin, "gdspxtest")
	writeCommandTestFile(t, binary, "engine")
	var command, enable, disable string
	switch runtime.GOOS {
	case "linux":
		command, enable, disable = "chattr", "+i", "-i"
	case "darwin":
		command, enable, disable = "chflags", "uchg", "nouchg"
	default:
		t.Skip("requires a file with immutable permissions")
	}
	flagTool, err := exec.LookPath(command)
	if err != nil {
		t.Skipf("immutable fixture requires %s: %v", command, err)
	}
	if output, err := exec.Command(flagTool, enable, binary).CombinedOutput(); err != nil {
		// Linux requires filesystem support and CAP_LINUX_IMMUTABLE. Ordinary
		// read-only modes still allow the owner to chmod their own file.
		t.Skipf("cannot make the temporary fixture immutable: %v: %s", err, output)
	}
	t.Cleanup(func() {
		if output, err := exec.Command(flagTool, disable, binary).CombinedOutput(); err != nil {
			t.Errorf("restore engine fixture: %v: %s", err, output)
		}
	})
	if info, err := os.Stat(binary); err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 != 0 {
		t.Fatalf("fixture must be a nonexecutable regular file: %v, %v", info, err)
	}
	t.Setenv("PATH", t.TempDir())
	cmd := CmdTool{BinDir: bin, Version: "test"}
	err = cmd.prepareEditor()
	got := cmd.EditorPath
	pathErr, ok := errors.AsType[*os.PathError](err)
	if got != binary || !ok || pathErr.Op != "chmod" || pathErr.Path != binary {
		t.Fatalf("app path = %q, %v; want %q and its chmod error", got, err, binary)
	}
	if info, err := os.Stat(binary); err != nil || info.Mode()&0o111 != 0 {
		t.Fatalf("failed permission repair changed engine mode: %v, %v", info, err)
	}
}

func TestSPXRoot(t *testing.T) {
	for _, scenario := range []string{"current directory", "parent directory", "missing repository", "quoted module", "SPX dependency only", "unconfigured"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			start, want := root, root
			if scenario == "missing repository" || scenario == "unconfigured" {
				want = ""
			} else {
				writeSPXRepoMarker(t, root)
			}
			switch scenario {
			case "unconfigured":
				start = ""
			case "parent directory":
				start = filepath.Join(root, "tutorial", "00-Hello")
				if err := os.MkdirAll(start, 0o755); err != nil {
					t.Fatal(err)
				}
			case "quoted module":
				writeCommandTestFile(t, filepath.Join(root, "go.mod"), "// checkout\nmodule\t\""+spxModulePath+"\" // local\n")
			case "SPX dependency only":
				writeCommandTestFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\nrequire "+spxModulePath+" v4.0.0\n")
				writeCommandTestFile(t, filepath.Join(root, "gox.mod"), "project main.spx Game github.com/goplus/spx/v4 math\n")
				want = ""
			}
			cmd := CmdTool{TargetDir: start}
			if got := cmd.spxRoot(); got != want {
				t.Fatalf("spxRoot = %q, want %q", got, want)
			}
		})
	}
}

func TestPrepareCommandRejectsInvalidPlatformEngineAndSession(t *testing.T) {
	for _, scenario := range []string{
		"unsupported architecture", "invalid engine path", "missing target directory",
		"blocked session directory", "missing project template", "blocked module",
	} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("GOARCH", "amd64")
			t.Setenv("PATH", t.TempDir())
			root := t.TempDir()
			cmd := &CmdTool{
				Version: "test", FileSuffix: "spx", BinDir: filepath.Join(root, "bin"),
				Args: ExtraArgs{Path: root},
			}
			writeCommandTestFile(t, filepath.Join(root, "main.spx"), "")
			t.Setenv("GODEBUG", os.Getenv("GODEBUG"))
			want := ""
			switch scenario {
			case "unsupported architecture":
				t.Setenv("GOARCH", "386")
				want = "SPX requires amd64 or arm64"
			case "invalid engine path":
				cmd.BinDir = "invalid\x00path"
				want = "inspect SPX editor"
			case "missing target directory":
				cmd.Args.Path = filepath.Join(root, "missing")
				want = "failed to resolve target directory"
			case "blocked session directory":
				writeCommandTestFile(t, filepath.Join(root, ".temp"), "keep")
				want = "failed to create temp directory"
			case "missing project template":
				want = "prepare project files"
			case "blocked module":
				cmd.ProjectFS = webExportTestFS
				writeCommandTestFile(t, filepath.Join(root, "go.mod", "keep"), "existing directory")
				want = "prepare project module"
			}
			err := cmd.prepareCommand(commandSpec{setup: projectSetup}, "template/project", "project")
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("setup error = %v, want %q", err, want)
			}
			if scenario == "missing target directory" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("missing source error = %v, want ErrNotExist", err)
				}
				if _, err := os.Stat(cmd.Args.Path); !os.IsNotExist(err) {
					t.Fatalf("failed setup created the missing source directory: %v", err)
				}
			}
			if _, err := os.Stat(filepath.Join(root, "xgo_autogen.go")); !os.IsNotExist(err) {
				t.Fatalf("failed setup generated project files: %v", err)
			}
		})
	}
}

func TestPrepareCommandAcceptsRelativeTargetDirectory(t *testing.T) {
	for _, linked := range []bool{false, true} {
		name := "directory"
		if linked {
			name = "symlink"
		}
		t.Run(name, func(t *testing.T) {
			target, err := filepath.EvalSymlinks(setupLocalSPXProject(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Chdir(filepath.Dir(target))
			before := workingDirectory(t)
			t.Setenv("GOOS", "linux")
			t.Setenv("GOARCH", "amd64")
			binDir := t.TempDir()
			t.Setenv("PATH", t.TempDir())
			writeCommandTestFile(t, filepath.Join(binDir, "gdspxtest"+executableSuffix(runtime.GOOS)), "engine fixture")
			source := filepath.Base(target)
			if linked {
				source = "linked-game"
				if err := os.Symlink(target, source); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			cmd := CmdTool{
				Version: "test", FileSuffix: "spx", ProjectFS: webExportTestFS, BinDir: binDir,
				Args: ExtraArgs{Path: source},
			}
			writeCommandTestFile(t, filepath.Join(target, "main.spx"), "")
			t.Setenv("GODEBUG", os.Getenv("GODEBUG"))
			if err := cmd.prepareCommand(commandSpec{setup: projectSetup}, "template/project", "project"); err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(target, "project")
			for name, paths := range map[string][2]string{
				"engine":   {cmd.EditorPath, filepath.Join(binDir, "gdspxtest"+executableSuffix(runtime.GOOS))},
				"runtime":  {cmd.RuntimePath, filepath.Join(binDir, "gdspxrttest"+executableSuffix(runtime.GOOS))},
				"source":   {cmd.TargetDir, target},
				"argument": {cmd.Args.Path, target},
				"project":  {cmd.ProjectDir, project},
				"go":       {cmd.GoDir, filepath.Join(project, "go")},
			} {
				if paths[0] != paths[1] {
					t.Errorf("%s path = %q, want %q", name, paths[0], paths[1])
				}
			}
			if _, err := os.Stat(filepath.Join(project, "project.godot")); err != nil {
				t.Fatal(err)
			}
			assertWorkingDirectory(t, before)
			// Root consumers must not depend on the caller's cwd or generated directory.
			t.Chdir(t.TempDir())
			if got, want := cmd.spxRoot(), filepath.Dir(filepath.Dir(target)); got != want {
				t.Fatalf("source repository = %q, want %q", got, want)
			}
			if _, err := os.Stat(filepath.Join(target, "go.mod")); !os.IsNotExist(err) {
				t.Fatalf("local source project was scaffolded: %v", err)
			}
			roots := cmd.interpretedRoots()
			if roots.ProjectDir != target || roots.SessionDir != filepath.Join(target, ".temp") {
				t.Fatalf("interpreted roots after cwd change = %+v", roots)
			}
			if got, want := cmd.webServerPIDPath(), filepath.Join(target, ".gdspx_web_server.pid"); got != want {
				t.Fatalf("PID path = %q, want %q", got, want)
			}
		})
	}
}

func TestCommandsReportDeletedWorkingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot remove the current working directory")
	}
	root := t.TempDir()
	cwd := filepath.Join(root, "removed")
	if err := os.Mkdir(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	if err := os.Remove(cwd); err != nil {
		t.Fatal(err)
	}
	// macOS can still resolve an unlinked cwd; these cases require Getwd to fail.
	if cwd, err := os.Getwd(); err == nil {
		t.Skipf("Getwd still resolves the removed directory as %q", cwd)
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Getwd in removed working directory = %v", err)
	}
	cmd := CmdTool{Args: ExtraArgs{Path: "."}}
	if err := cmd.Init(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("init from deleted working directory: got %v, want not found", err)
	}
	if err := cmd.setupPaths("project"); err == nil || !strings.Contains(err.Error(), "failed to resolve target directory") {
		t.Fatalf("deleted working directory error = %v", err)
	}
}

func TestClearStopsAtProtectedArtifact(t *testing.T) {
	artifacts := []string{"project", ".temp", "go.sum", "xgo_autogen.go"}
	for blockedIndex, artifact := range artifacts {
		t.Run(artifact, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range artifacts {
				writeCommandTestFile(t, filepath.Join(root, name, "keep"), "protected contents")
			}
			protected := filepath.Join(root, artifact)
			restrictCommandTestPath(t, protected, 0o500)
			cmd := &CmdTool{TargetDir: root, ProjectDir: filepath.Join(root, "project")}
			if err := cmd.Clear(); err == nil || !strings.Contains(err.Error(), "failed to remove project directory") {
				t.Fatalf("clear error = %v", err)
			}
			for index, name := range artifacts {
				artifactPath := filepath.Join(root, name)
				if index < blockedIndex {
					if _, err := os.Stat(artifactPath); !os.IsNotExist(err) {
						t.Fatalf("earlier artifact %q remains: %v", name, err)
					}
				} else if got := readTestFile(t, filepath.Join(artifactPath, "keep")); got != "protected contents" {
					t.Fatalf("clear changed protected or later artifact %q: %q", name, got)
				}
			}
		})
	}
}

func TestUpdateProjectNameReportsReadAndWriteFailures(t *testing.T) {
	for _, scenario := range []string{"missing project file", "read-only project file"} {
		t.Run(scenario, func(t *testing.T) {
			cmd := &CmdTool{TargetDir: t.TempDir(), ProjectDir: t.TempDir()}
			file := filepath.Join(cmd.ProjectDir, "project.godot")
			want := "failed to read project file"
			if scenario == "read-only project file" {
				writeCommandTestFile(t, file, `config/name="spx"`)
				restrictCommandTestPath(t, file, 0o400)
				want = "failed to write project file"
			}
			if err := cmd.updateProjectName(); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("project name error = %v, want %q", err, want)
			}
			if scenario == "read-only project file" && readTestFile(t, file) != `config/name="spx"` {
				t.Fatal("failed update changed project file")
			}
		})
	}
}

func TestImportAssetsUsesRecoveryModeWithoutBuilding(t *testing.T) {
	for _, cached := range []bool{false, true} {
		for _, failure := range []string{"0", "23"} {
			t.Run(fmt.Sprintf("cached=%t/exit=%s", cached, failure), func(t *testing.T) {
				root, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				log := filepath.Join(root, "import.log")
				t.Setenv("SPX_IMPORT_LOG", log)
				t.Setenv("SPX_IMPORT_EXIT", failure)
				t.Setenv(projectImportTimeoutEnvVar, "0")
				// No Go or XGo tools: resource import must not build or hide sources.
				bin := installCommandTestTools(t, map[string]string{
					"godot": `printf '%s\n' "$PWD" "$@" > "$SPX_IMPORT_LOG"; exit "$SPX_IMPORT_EXIT"`,
				})
				cmd := &CmdTool{TargetDir: root, ProjectDir: filepath.Join(root, "project"), EditorPath: filepath.Join(bin, "godot"), Args: ExtraArgs{CmdName: "build"}}
				source := filepath.Join(cmd.ProjectDir, "go", "ios_fixture.go")
				writeCommandTestFile(t, source, "unchanged")
				if cached {
					writeProjectImportCache(t, cmd.ProjectDir)
				}
				err = cmd.importAssets()
				if failure == "0" && err != nil || failure != "0" && (err == nil || !strings.Contains(err.Error(), "godot import failed")) {
					t.Fatalf("importAssets = %v, want exit %s", err, failure)
				}
				want := strings.Join([]string{cmd.ProjectDir, "--headless", "--path", cmd.ProjectDir, "--import", "--recovery-mode", ""}, "\n")
				if got := readTestFile(t, log); got != want {
					t.Fatalf("import invocation = %q, want %q", got, want)
				}
				if got := readTestFile(t, source); got != "unchanged" {
					t.Fatalf("import changed iOS source: %q", got)
				}
				if _, err := os.Stat(source + ".txt"); !os.IsNotExist(err) {
					t.Fatalf("import hid iOS source: %v", err)
				}
			})
		}
	}
}

func TestPrepareCommandWebProjectEntry(t *testing.T) {
	const (
		sprite = "class -embed *.spx SpriteImpl\n"
		world  = "project main.world Game github.com/goplus/spx/v4 math\n" + sprite
		tagged = "project *_game.gox Game github.com/goplus/spx/v4 math\n" + sprite
	)
	for _, tt := range []struct {
		name, command string
		files         map[string]string
		wantErr       string
	}{
		{"RunWeb", "runweb", map[string]string{"gox.mod": world, "main.world": ""}, ""},
		{"LegacyMetadata", "exportminigame", map[string]string{"gop.mod": world, "main.world": ""}, ""},
		{"TaggedEntry", "exportminiprogram", map[string]string{"gox.mod": tagged, "App_game.gox": ""}, ""},
		{"MetadataOnly", "exportweb", map[string]string{"gox.mod": world}, "no project file matching"},
		{"WrongEntry", "exportweb", map[string]string{"gox.mod": world, "Other.world": ""}, "main.world"},
		{"UnrelatedSource", "exportweb", map[string]string{"gox.mod": tagged, "helper.gox": ""}, "no project file matching"},
		{"InvalidPreferredMetadata", "exportweb", map[string]string{"gox.mod": "class\n", "gop.mod": world, "main.world": ""}, "gox.mod:1:"},
		{"NativeBuild", "build", map[string]string{"gox.mod": world, "main.world": ""}, "cannot find spx file"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for name, data := range tt.files {
				writeCommandTestFile(t, filepath.Join(root, name), data)
			}
			t.Setenv("GODEBUG", os.Getenv("GODEBUG"))
			cmd := &CmdTool{FileSuffix: "spx", Args: ExtraArgs{Path: root}}
			spec, ok := findCommand(tt.command)
			if !ok {
				t.Fatalf("command %q not found", tt.command)
			}
			err := cmd.prepareCommand(spec, "template/project", "project")
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("prepareCommand error = %v, want %q", err, tt.wantErr)
			}
		})
	}
}

func TestPrepareCommandRejectsProjectWithoutSource(t *testing.T) {
	for _, name := range []string{"build", "exportweb"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			writeCommandTestFile(t, filepath.Join(root, "README.md"), "not a source project")
			cmd := &CmdTool{FileSuffix: ".spx", Args: ExtraArgs{Path: root}}
			spec, _ := findCommand(name)
			if err := cmd.prepareCommand(spec, "template/project", "project"); err == nil || !strings.Contains(err.Error(), "not a valid project directory") {
				t.Fatalf("project validation error = %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, "project")); !os.IsNotExist(err) {
				t.Fatalf("invalid project was prepared: %v", err)
			}
		})
	}
}

func setupLocalSPXProject(t *testing.T) string {
	t.Helper()

	repoRoot := t.TempDir()
	// Keep the fixture nested so root detection must search parent directories.
	targetDir := filepath.Join(repoRoot, "tutorial", "05-Animation")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s) returned error: %v", targetDir, err)
	}
	writeSPXRepoMarker(t, repoRoot)
	return targetDir
}

func writeProjectImportCache(t *testing.T, projectDir string) {
	t.Helper()

	writeCommandTestFile(t, filepath.Join(projectDir, ".godot", "uid_cache.bin"), "cache")
}

func writeSPXRepoMarker(t *testing.T, root string) {
	t.Helper()
	writeCommandTestFile(t, filepath.Join(root, "go.mod"), "module github.com/goplus/spx/v4\n")
	script := filepath.Join(root, "cmd", "spx", "install.sh")
	writeCommandTestFile(t, script, "#!/bin/bash\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
}
