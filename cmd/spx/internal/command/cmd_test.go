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
	"bytes"
	"embed"
	"errors"
	"flag"
	"go/build"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	spxlog "github.com/goplus/spx/v4/internal/base/log"
)

func TestRunCmdBinDir(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("GOPATH", "")
	saved := build.Default.GOPATH
	t.Cleanup(func() { build.Default.GOPATH = saved })
	build.Default.GOPATH = ""
	t.Setenv("GOBIN", t.TempDir())
	custom := filepath.Join(t.TempDir(), "custom bin")
	for _, tt := range []struct{ name, override, want string }{
		{"installed", "", filepath.Dir(executable)},
		{"explicit", custom, custom},
		{"relative", "bin", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SPX_BIN", tt.override)
			setTestCommandLine(t, "spx", "help")
			cmd := &CmdTool{}
			err := cmd.RunCmd("spx", ".spx", "test", embed.FS{}, "", "project")
			if tt.want == "" {
				if err == nil || !strings.Contains(err.Error(), "SPX_BIN") {
					t.Fatalf("invalid SPX_BIN error = %v", err)
				}
				return
			}
			if err != nil || cmd.BinDir != tt.want {
				t.Fatalf("bin dir = %q, %v, want %q", cmd.BinDir, err, tt.want)
			}
		})
	}
}

func TestRunCmdRejectsInvalidFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--goenv", "/tmp/goenv"},
		{"--headless=invalid"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			setTestCommandLine(t, append([]string{"spx", "run"}, args...)...)
			cmd := &CmdTool{}
			if err := cmd.RunCmd("spx", ".spx", "test", embed.FS{}, "", "project"); err == nil {
				t.Fatalf("RunCmd accepted invalid flags %v", args)
			}
			if cmd.ProjectDir != "" || cmd.TargetDir != "" {
				t.Fatalf("invalid flags prepared a project: %+v", cmd)
			}
		})
	}
}

func TestRuntimeArgs(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		want []string
	}{
		{"defaults", nil, []string{"--path", "."}},
		{"empty path", []string{"--path="}, nil},
		{
			"runtime flags",
			[]string{"--path", "game with spaces", "-serveraddr", "localhost:1234", "-servermode", "-controller", "Player", "--headless", "--nomap", "--debugweb", "--fullscreen", "-v"},
			[]string{"--path", "game with spaces", "-serveraddr", "localhost:1234", "-servermode", "-controller", "Player", "--headless", "--nomap", "--debugweb", "--fullscreen", "-v"},
		},
		{
			"build flags stay in CLI",
			[]string{"--path=", "-arch", "arm64", "-tags", "custom_tag", "-target", "board", "-build", "fast", "-mode", "minigame", "-o", "launcher", "-install", "-onlys", "-onlyc", "-movie"},
			nil,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			setTestCommandLine(t, append([]string{"spx", "run"}, test.args...)...)
			cmd := &CmdTool{}
			if err := cmd.parseCommandLineArgs(cmd.initializeFlags()); err != nil {
				t.Fatal(err)
			}
			if got := cmd.Args.RuntimeArgs(); !slices.Equal(got, test.want) {
				t.Fatalf("runtime arguments = %q, want %q", got, test.want)
			}
		})
	}
}

func TestInternalExportPackCommand(t *testing.T) {
	spec, ok := findCommand("exportpack")
	if !ok || !spec.hidden || spec.run == nil {
		t.Fatalf("exportpack spec = %+v, found %v", spec, ok)
	}
}

func TestRunCmdPropagatesSpecialCommandErrors(t *testing.T) {
	for _, name := range []string{"clear", "clearbuild", "stopweb"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			projectDir := "project"
			if name == "stopweb" {
				cmd := &CmdTool{TargetDir: root}
				if err := os.Mkdir(cmd.webServerPIDPath(), 0o755); err != nil {
					t.Fatal(err)
				}
			} else {
				// Removal must fail for an overlong path component on all hosts.
				if err := os.Mkdir(projectDir, 0o755); err != nil {
					t.Fatal(err)
				}
				projectDir = filepath.Join(projectDir, strings.Repeat("x", 300))
			}
			setTestCommandLine(t, "spx", name, "--path", root)

			cmd := &CmdTool{}
			err := cmd.RunCmd("spx", ".spx", "test", embed.FS{}, "", projectDir)
			var pathErr *os.PathError
			if !errors.As(err, &pathErr) {
				t.Fatalf("RunCmd(%s) error = %v, want filesystem error", name, err)
			}
		})
	}
}

func TestRunCmdHelpSkipsProjectSetup(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"no command", []string{"spx"}},
		{"help command", []string{"spx", "help"}},
		{"short help", []string{"spx", "-h"}},
		{"command help", []string{"spx", "build", "-h"}},
		{"version", []string{"spx", "version"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			setTestCommandLine(t, tt.args...)

			cmd := &CmdTool{}
			if err := cmd.RunCmd("spx", ".spx", "test", embed.FS{}, "", "project"); err != nil {
				t.Fatalf("RunCmd(%v): %v", tt.args, err)
			}
			if cmd.ProjectDir != "" || cmd.TargetDir != "" {
				t.Fatalf("help prepared a project: ProjectDir=%q TargetDir=%q", cmd.ProjectDir, cmd.TargetDir)
			}
			if cwd, err := os.Getwd(); err != nil || cwd != root {
				t.Fatalf("working directory = %q, %v; want %q", cwd, err, root)
			}
		})
	}
}

func TestRunCmdRejectsUnavailableAndUnknownCommands(t *testing.T) {
	for _, tt := range []struct{ name, want string }{
		{"runm", "not implemented"},
		{"exportbot", "not implemented"},
		{"typo", "unknown command"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			setTestCommandLine(t, "spx", tt.name)

			cmd := &CmdTool{}
			err := cmd.RunCmd("spx", ".spx", "test", embed.FS{}, "", "project")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("RunCmd(%s) error = %v; want %q", tt.name, err, tt.want)
			}
			if cmd.ProjectDir != "" || cmd.TargetDir != "" {
				t.Fatalf("rejected command prepared a project: ProjectDir=%q TargetDir=%q", cmd.ProjectDir, cmd.TargetDir)
			}
		})
	}
}

func TestCommandSpecsHaveExecution(t *testing.T) {
	seen := make(map[string]bool)
	for _, spec := range commandSpecs {
		if spec.name == "" || spec.group == "" || spec.summary == "" {
			t.Errorf("command has incomplete help metadata: %+v", spec)
		}
		if seen[spec.name] {
			t.Errorf("command %q appears more than once", spec.name)
		}
		seen[spec.name] = true
		if spec.run == nil && spec.build == nil && !spec.unavailable && spec.name != "help" && spec.name != "version" {
			t.Errorf("command %q can succeed without doing work", spec.name)
		}
		if spec.unavailable && (spec.setup != noSetup || spec.build != nil || spec.run != nil) {
			t.Errorf("unavailable command %q has execution steps", spec.name)
		}
	}
}

func TestGoBuildCommandBoundaries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake build tools use POSIX shell scripts")
	}
	// Select a different OS so using the host architecture list cannot pass.
	sharedOS, suffix := "linux", ".so"
	sharedArchs := []string{"amd64", "arm", "arm64", "386"}
	if runtime.GOOS == "linux" {
		sharedOS, suffix = "darwin", ".dylib"
		sharedArchs = []string{"amd64", "arm64"}
	}
	sharedName := func(arch string) string { return "gdspx-" + sharedOS + "-" + arch + suffix }
	for _, build := range []struct {
		name         string
		tool         string
		run          func(*CmdTool) error
		mobileExport bool
	}{
		{"wasm", "go", (*CmdTool).buildWasm, false},
		{"tinygo", "tinygo", (*CmdTool).buildTinyGo, false},
		{"shared", "go", (*CmdTool).buildSharedLibrary, false},
		{"apk", "go", (*CmdTool).ExportApk, true},
		{"ios", "go", (*CmdTool).ExportIos, true},
	} {
		failures := []string{"", "xgo:go", "go:mod", build.tool + ":build"}
		for _, failure := range failures {
			// Mobile cases exercise early failure, not SDK builds or packaging.
			if build.mobileExport && failure == "" {
				continue
			}
			name := failure
			if name == "" {
				name = "success"
			}
			t.Run(build.name+"/"+name, func(t *testing.T) {
				root, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				projectRoot := filepath.Join(root, "source project")
				binDir := filepath.Join(root, "tools")
				logPath := filepath.Join(root, "commands.log")
				for _, dir := range []string{projectRoot, binDir} {
					if err := os.MkdirAll(dir, 0755); err != nil {
						t.Fatal(err)
					}
				}
				const script = `#!/bin/sh
set -eu
tool="${0##*/}"
printf '%s|%s|%s|%s|%s|%s|%s\n' "$tool" "$PWD" "$*" "${GOOS-}" "${GOARCH-}" "${CGO_ENABLED-}" "${GODEBUG-}" >> "$SPX_TEST_BUILD_LOG"
if [ "$SPX_TEST_BUILD_FAIL" = "$tool:$1" ]; then
    exit 23
fi
case "$tool" in
    go|xgo|tinygo) ;;
    *) exit 97 ;;
esac
if [ "$tool" = "xgo" ]; then
    printf 'package main\n' > xgo_autogen.go
fi
`
				for _, tool := range []string{"go", "xgo", "tinygo", "godot", "xcrun", "lipo", "adb", "ios-deploy"} {
					if err := os.WriteFile(filepath.Join(binDir, tool), []byte(script), 0755); err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
				t.Setenv("SPX_TEST_BUILD_LOG", logPath)
				t.Setenv("SPX_TEST_BUILD_FAIL", failure)
				for _, key := range []string{"GOOS", "GOARCH", "CGO_ENABLED", "GODEBUG"} {
					t.Setenv(key, "")
				}

				tags, arch := "fixture_tag", runtime.GOARCH
				cmd := &CmdTool{
					TargetDir:  projectRoot,
					ProjectDir: filepath.Join(projectRoot, ".generated", "engine"),
					GoDir:      filepath.Join(projectRoot, ".generated", "engine", "go"),
					WebDir:     filepath.Join(projectRoot, "custom web"),
					LibPath:    "stale-library",
					EditorPath: filepath.Join(binDir, "godot"),
					Args: ExtraArgs{
						Tags: tags,
						Arch: arch,
					},
				}
				if build.name == "shared" {
					cmd.Args.Arch = "all"
					t.Setenv("GOOS", sharedOS)
				}
				const staleMain = "package main\n// previous generation\n"
				if build.mobileExport {
					// A failed regeneration must not export a previous main.go.
					for name, content := range map[string]string{
						filepath.Join(projectRoot, "assets", "index.json"): "{}",
						filepath.Join(cmd.GoDir, "main.go"):                staleMain,
						filepath.Join(cmd.GoDir, "ios_fixture.go.txt"):     "package main\n",
					} {
						writeCommandTestFile(t, name, content)
					}
					t.Setenv("ANDROID_NDK_ROOT", filepath.Join(root, "ndk"))
				}
				if failure == "go:mod" && cmd.spxRoot() != "" {
					t.Skip("fixture is inside a detected local SPX repository")
				}
				before, err := os.Getwd()
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if current, err := os.Getwd(); err != nil || current != before {
						if err := os.Chdir(before); err != nil {
							t.Errorf("restore working directory: %v", err)
						}
					}
				})

				err = build.run(cmd)
				if after, cwdErr := os.Getwd(); cwdErr != nil || after != before {
					t.Fatalf("working directory = %q (%v), want %q", after, cwdErr, before)
				}
				if failure == "" {
					if err != nil {
						t.Fatal(err)
					}
				} else if exitErr, ok := errors.AsType[*exec.ExitError](err); !ok || exitErr.ExitCode() != 23 {
					t.Fatalf("build error = %v, want wrapped exit status 23", err)
				}
				if build.name == "shared" {
					want := ""
					if failure == "" {
						want = filepath.Join(cmd.ProjectDir, "lib", sharedName(arch))
					}
					if cmd.LibPath != want {
						t.Fatalf("host library = %q, want %q", cmd.LibPath, want)
					}
				}

				data, err := os.ReadFile(logPath)
				if err != nil {
					t.Fatal(err)
				}
				calls := strings.Split(strings.TrimSpace(string(data)), "\n")
				var builtArchs []string
				for i, call := range calls {
					fields := strings.Split(call, "|")
					if len(fields) != 7 {
						t.Fatalf("invalid command record %q", call)
					}
					tool, dir, args := fields[0], fields[1], fields[2]
					if failure != "" && tool+":"+strings.SplitN(args, " ", 2)[0] == failure && i != len(calls)-1 {
						t.Fatalf("commands continued after %s failed: %v", failure, calls[i+1:])
					}
					if (tool == "xgo" || strings.HasPrefix(args, "build ")) && !strings.Contains(args, "-tags="+tags) {
						t.Fatalf("build omitted tags: %q", call)
					}
					if i == 0 && tool != "xgo" {
						t.Fatalf("first command = %q, want xgo", call)
					}
					wantDir := projectRoot
					if strings.HasPrefix(args, "build ") {
						builtArchs = append(builtArchs, fields[4])
						wantDir = cmd.GoDir
						if tool != build.tool {
							t.Fatalf("build tool = %q, want %q", tool, build.tool)
						}
						switch build.name {
						case "wasm":
							if !strings.HasSuffix(args, "-o "+filepath.Join(cmd.WebDir, "ispx.wasm")) {
								t.Fatalf("build ignored web output directory: %q", args)
							}
							if fields[3] != "js" || fields[4] != "wasm" {
								t.Fatalf("web build environment = %v", fields[3:])
							}
						case "tinygo":
							if fields[6] != "gotypesalias=0" {
								t.Fatalf("TinyGo GODEBUG = %q", fields[6])
							}
						case "shared":
							want := filepath.Join(cmd.ProjectDir, "lib", sharedName(fields[4]))
							if fields[3] != sharedOS || !strings.HasSuffix(args, "-o "+want) {
								t.Fatalf("wrong shared library target: %q", call)
							}
							fallthrough
						case "apk", "ios":
							if fields[5] != "1" || fields[4] == "" {
								t.Fatalf("shared build environment = %v", fields[3:])
							}
						}
					}
					if dir != wantDir {
						t.Fatalf("%s command directory = %q, want %q", tool, dir, wantDir)
					}
				}
				if failure == "xgo:go" || failure == "go:mod" {
					if len(builtArchs) != 0 {
						t.Fatalf("ran %d builds after generation failed", len(builtArchs))
					}
				} else if len(builtArchs) == 0 {
					t.Fatal("no build command was executed")
				} else if build.name == "shared" && failure == "" && !slices.Equal(builtArchs, sharedArchs) {
					t.Fatalf("architectures for %s = %v, want %v", sharedOS, builtArchs, sharedArchs)
				}
				if failure == "xgo:go" {
					if len(calls) != 1 {
						t.Fatalf("executed %d commands after xgo failure, want 1", len(calls))
					}
					if build.mobileExport {
						if got, err := os.ReadFile(filepath.Join(cmd.GoDir, "main.go")); err != nil || string(got) != staleMain {
							t.Fatalf("previous main.go = %q (%v), want unchanged stale fixture", got, err)
						}
					}
				} else {
					mainPath := filepath.Join(cmd.GoDir, "main.go")
					if got, err := os.ReadFile(mainPath); err != nil || string(got) != "package main\n" {
						t.Fatalf("generated main = %q (%v)", got, err)
					}
					if _, err := os.Stat(filepath.Join(projectRoot, "xgo_autogen.go")); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("generated source was not moved: %v", err)
					}
				}
				if build.mobileExport {
					for _, name := range []string{
						filepath.Join(cmd.ProjectDir, "lib"),
						filepath.Join(cmd.ProjectDir, ".builds"),
						filepath.Join(cmd.ProjectDir, ".godot", "tmp", "gobuild"),
						filepath.Join(cmd.GoDir, "ios_fixture.go"),
					} {
						if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
							t.Errorf("export continued after %s failed: %s exists or is inaccessible (%v)", failure, name, err)
						}
					}
					if got, err := os.ReadFile(filepath.Join(cmd.GoDir, "ios_fixture.go.txt")); err != nil || string(got) != "package main\n" {
						t.Fatalf("iOS artifact was restored after build failure: %q (%v)", got, err)
					}
				}
			})
		}
	}
}

func TestRunCmdBuildsOnceBeforeImportAndAction(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake build tools use POSIX shell scripts")
	}
	type testCase struct {
		name, command, tags, failure string
		cache, local                 bool
		want, errorContext           string
	}
	// buildSharedLibrary builds both host architectures on macOS.
	dllBuild := "dll"
	if runtime.GOOS == "darwin" {
		dllBuild = "dll dll"
	}
	built := "tidy generate tidy " + dllBuild
	var cases []testCase
	for _, command := range []string{"build", "editor", "rune", "export"} {
		action := " run"
		if command == "build" {
			action = ""
		}
		cases = append(cases,
			testCase{name: command + "/fresh", command: command, want: built + " import" + action},
			testCase{name: command + "/cached", command: command, cache: true, want: built + action},
		)
	}
	cases = append(cases,
		testCase{name: "pack fresh", command: "exportpack", want: "import run"},
		testCase{name: "pack cached", command: "exportpack", cache: true, want: "run"},
		testCase{name: "pack import failure", command: "exportpack", failure: "import", want: "import", errorContext: "godot import failed"},
		testCase{name: "generation failure", command: "editor", failure: "generate", want: "tidy generate", errorContext: "code generation failed"},
		testCase{name: "tidy failure", command: "editor", failure: "tidy:2", want: "tidy generate tidy", errorContext: "go mod tidy failed"},
		testCase{name: "build failure", command: "editor", failure: "dll", want: "tidy generate tidy dll", errorContext: "go shared-library build"},
		testCase{name: "import failure", command: "editor", failure: "import", want: built + " import", errorContext: "godot import failed"},
		testCase{name: "cached generation failure", command: "editor", cache: true, failure: "generate", want: "tidy generate", errorContext: "code generation failed"},
		testCase{name: "cached tidy failure", command: "editor", cache: true, failure: "tidy:2", want: "tidy generate tidy", errorContext: "go mod tidy failed"},
		testCase{name: "cached build failure", command: "editor", cache: true, failure: "dll", want: "tidy generate tidy dll", errorContext: "go shared-library build"},
		testCase{name: "template fresh", command: "exporttemplateweb", want: "import run"},
		testCase{name: "template cached", command: "exporttemplateweb", cache: true, want: "run"},
		testCase{name: "template import failure", command: "exporttemplateweb", failure: "import", want: "import", errorContext: "godot import failed"},
		testCase{name: "runtime skips import", command: "runnative", want: built + " run"},
		testCase{name: "custom build tags retain import and DLL", command: "build", tags: "custom_tag", want: built + " import"},
		testCase{name: "wasm skips import", command: "buildweb", want: "tidy generate tidy wasm"},
		testCase{name: "local project skips both tidies", command: "buildweb", local: true, want: "generate wasm"},
		testCase{name: "tinygo skips import", command: "buildtinygo", want: "tidy generate tidy tinygo"},
		testCase{name: "init skips import", command: "init"},
		testCase{name: "clear skips import", command: "clear"},
		testCase{name: "clearbuild skips import", command: "clearbuild"},
	)
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Chdir(root)
			if tt.local {
				writeSPXRepoMarker(t, root)
			}
			project := filepath.Join(root, "source project")
			binDir := filepath.Join(root, ".spx", "bin")
			logPath := filepath.Join(root, "commands.log")
			for _, dir := range []string{filepath.Join(project, "assets"), binDir} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range []string{"main.spx", filepath.Join("assets", "index.json")} {
				if err := os.WriteFile(filepath.Join(project, name), []byte("{}"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if tt.command == "exporttemplateweb" {
				writeCommandTestFile(t, filepath.Join(binDir, "gdspxtest_webpack.zip"), "template")
			}
			if tt.cache {
				writeProjectImportCache(t, filepath.Join(project, "project"))
			}
			const script = `#!/bin/sh
set -eu
tool="${0##*/}"
case "$tool:$1" in
    gdspxtest:--version) exit 0 ;;
    xgo:go) action=generate ;;
    go:mod) action=tidy ;;
    go:build) action=wasm; for arg in "$@"; do if [ "$arg" = -buildmode=c-shared ]; then action=dll; fi; done ;;
    tinygo:build) action=tinygo ;;
    gdspx*) action=run; for arg in "$@"; do if [ "$arg" = --import ]; then action=import; fi; done ;;
    *) exit 97 ;;
esac
printf '%s\n' "$action" >> "$SPX_TEST_ORDER_LOG"
count=0
while IFS= read -r previous; do
    if [ "$previous" = "$action" ]; then count=$((count + 1)); fi
done < "$SPX_TEST_ORDER_LOG"
if [ "$SPX_TEST_ORDER_FAIL" = "$action" ] || [ "$SPX_TEST_ORDER_FAIL" = "$action:$count" ]; then exit 23; fi
if [ "$action" = generate ]; then printf 'package main\n' > xgo_autogen.go; fi
if [ "$action" = dll ]; then
    while [ "$#" -gt 0 ]; do
        if [ "$1" = -o ]; then mkdir -p "${2%/*}"; printf 'fake bridge\n' > "$2"; break; fi
        shift
    done
fi
`
			for _, tool := range []string{"go", "xgo", "tinygo", "gdspxtest", "gdspxrttest"} {
				if err := os.WriteFile(filepath.Join(binDir, tool), []byte(script), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("SPX_BIN", binDir)
			t.Setenv(projectImportTimeoutEnvVar, "0")
			t.Setenv("SPX_TEST_ORDER_LOG", logPath)
			t.Setenv("SPX_TEST_ORDER_FAIL", tt.failure)
			for _, key := range []string{"GOOS", "GOARCH", "GODEBUG"} {
				t.Setenv(key, "")
			}
			setTestCommandLine(t, "spx", tt.command, "--path", project, "--tags", tt.tags)

			cmd := &CmdTool{}
			err = cmd.RunCmd("spx", ".spx", "test", webExportTestFS, "template/project", "project")
			if tt.errorContext == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.errorContext) {
				t.Fatalf("RunCmd error = %v, want %q", err, tt.errorContext)
			}
			data, err := os.ReadFile(logPath)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if got := strings.Join(strings.Fields(string(data)), " "); got != tt.want {
				t.Fatalf("command order = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRunCmdInitCreatesProjectScaffold(t *testing.T) {
	absolute := filepath.Join(t.TempDir(), "new project")
	for _, tt := range []struct {
		name   string
		args   []string
		target string
	}{
		{"default", nil, "."},
		{"relative", []string{"nested/new game"}, "nested/new game"},
		{"absolute", []string{absolute}, absolute},
		{"explicit flag", []string{"--path", "by-flag"}, "by-flag"},
		{"flags before path", []string{"-v=false", "by-name"}, "by-name"},
		{"after terminator", []string{"--", "-demo"}, "-demo"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			files := []string{"go.mod", "main.spx", "assets/index.json"}
			for _, name := range files {
				writeCommandTestFile(t, name, "existing source")
			}
			setTestCommandLine(t, append([]string{"spx", "init"}, tt.args...)...)
			const module = "module example.com/new-game\n\ngo 1.23\n"
			cmd := &CmdTool{GoModTemplate: module}
			if err := cmd.RunCmd("spx", ".spx", "test", embed.FS{}, "", "project"); err != nil {
				t.Fatal(err)
			}
			assertWorkingDirectory(t, root)
			if tt.target != "." {
				for _, name := range files {
					if readTestFile(t, name) != "existing source" {
						t.Errorf("init modified %s in the caller's directory", name)
					}
				}
			}
			if got := readTestFile(t, filepath.Join(tt.target, "go.mod")); got != module {
				t.Fatalf("go.mod = %q, want %q", got, module)
			}
			main := readTestFile(t, filepath.Join(tt.target, "main.spx"))
			if !strings.Contains(main, "onStart => {") || !strings.Contains(main, `println("Hello, SPX!")`) {
				t.Fatalf("main.spx is missing the startup example: %q", main)
			}
			index := readTestFile(t, filepath.Join(tt.target, "assets", "index.json"))
			if !strings.Contains(index, `"width":480`) || !strings.Contains(index, `"height":360`) {
				t.Fatalf("project dimensions are missing: %q", index)
			}
		})
	}
}

func TestRunCmdInitRejectsInvalidTargetBeforeWriting(t *testing.T) {
	for _, args := range [][]string{
		{"first", "second"}, {"--path", "first", "second"}, {"--path=.", "second"},
		{""}, {"--path="},
	} {
		t.Run(strings.Join(args, ","), func(t *testing.T) {
			root := t.TempDir()
			t.Chdir(root)
			setTestCommandLine(t, append([]string{"spx", "init"}, args...)...)
			if err := (&CmdTool{}).RunCmd("spx", ".spx", "test", embed.FS{}, "", "project"); err == nil {
				t.Error("init accepted ambiguous or empty target")
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
				t.Errorf("invalid init created files: %v, %v", entries, err)
			}
		})
	}
}

func TestRunCmdInitPreservesFilesOnFailure(t *testing.T) {
	for _, blocked := range []string{"read-only module", "module is a directory"} {
		t.Run(blocked, func(t *testing.T) {
			target := t.TempDir()
			for _, name := range []string{"main.spx", "assets/index.json"} {
				writeCommandTestFile(t, filepath.Join(target, name), "original "+name)
			}
			module := filepath.Join(target, "go.mod")
			if blocked == "read-only module" {
				writeCommandTestFile(t, module, "existing module")
				if err := os.Chmod(module, 0o444); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(module, 0o644) })
				if file, err := os.OpenFile(module, os.O_WRONLY, 0); err == nil {
					file.Close()
					t.Skip("current account can write a read-only file")
				}
			} else if err := os.Mkdir(module, 0o755); err != nil {
				t.Fatal(err)
			}
			setTestCommandLine(t, "spx", "init", target)
			if err := (&CmdTool{}).RunCmd("spx", ".spx", "test", embed.FS{}, "", "project"); err == nil {
				t.Fatal("init succeeded with an unwritable module")
			}
			for _, name := range []string{"main.spx", "assets/index.json"} {
				if got := readTestFile(t, filepath.Join(target, name)); got != "original "+name {
					t.Errorf("failed init changed %s", name)
				}
			}
		})
	}
}

func TestRunCmdInitRestoresAssetWhenSourceCannotBeCreated(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires POSIX directory permissions")
	}
	target := t.TempDir()
	index := filepath.Join(target, "assets", "index.json")
	writeCommandTestFile(t, index, "original settings")
	if err := os.Chmod(target, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(target, 0o755) })
	probe, err := os.CreateTemp(target, "probe-*")
	if err == nil {
		probe.Close()
		t.Skip("current account can create files in a read-only directory")
	}
	if !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}

	setTestCommandLine(t, "spx", "init", target)
	err = (&CmdTool{}).RunCmd("spx", ".spx", "test", embed.FS{}, "", "project")
	if !errors.Is(err, os.ErrPermission) || !strings.Contains(err.Error(), "main.spx") {
		t.Fatalf("init = %v, want failure creating main.spx", err)
	}
	if got := readTestFile(t, index); got != "original settings" {
		t.Errorf("failed init left index.json as %q", got)
	}
	for _, name := range []string{"main.spx", "go.mod"} {
		if _, err := os.Lstat(filepath.Join(target, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s after rollback: got %v, want not found", name, err)
		}
	}
}

func TestInitRestoresPublishedFilesAfterCommitFailure(t *testing.T) {
	for _, failure := range []string{"new path occupied", "partial write"} {
		t.Run(failure, func(t *testing.T) {
			target := t.TempDir()
			files := []initFile{
				{name: "main.spx", contents: strings.NewReader("replacement")},
				{name: "new.spx", contents: strings.NewReader("new")},
				{name: "go.mod", contents: strings.NewReader("new module")},
			}
			writeCommandTestFile(t, filepath.Join(target, "main.spx"), "original script")
			module := filepath.Join(target, "go.mod")
			if failure == "partial write" {
				writeCommandTestFile(t, module, "original module")
				files[2].contents = io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF))
			}
			for i := range files {
				t.Cleanup(files[i].cleanup)
				if err := files[i].prepare(target); err != nil {
					t.Fatal(err)
				}
			}
			wantModule := "original module"
			if failure == "new path occupied" {
				// A different creator wins the final path after preflight.
				wantModule = "competing module"
				writeCommandTestFile(t, module, wantModule)
			}
			if err := publishInitFiles(files); err == nil || !strings.Contains(err.Error(), "go.mod") {
				t.Fatalf("publish = %v, want final file failure", err)
			}
			if got := readTestFile(t, files[0].path); got != "original script" {
				t.Errorf("rollback left main.spx as %q", got)
			}
			if _, err := os.Lstat(files[1].path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("new file after rollback: %v", err)
			}
			if got := readTestFile(t, module); got != wantModule {
				t.Errorf("after rollback go.mod = %q, want %q", got, wantModule)
			}
		})
	}
}

func TestInitPreservesScaffoldLinks(t *testing.T) {
	target := t.TempDir()
	source := filepath.Join(target, "main.spx")
	if err := os.Symlink("script", source); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	module := filepath.Join(target, "go.mod")
	writeCommandTestFile(t, module, "old module")
	alias := filepath.Join(target, "module-copy")
	if err := os.Link(module, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	cmd := &CmdTool{Args: ExtraArgs{Path: target}, GoModTemplate: "new module"}
	if err := cmd.Init(); err != nil {
		t.Fatal(err)
	}
	if link, err := os.Readlink(source); err != nil || link != "script" {
		t.Fatalf("source symlink = %q, %v", link, err)
	}
	if got := readTestFile(t, filepath.Join(target, "script")); got != initSource {
		t.Fatal("init did not create the source behind the link")
	}
	if got := readTestFile(t, alias); got != cmd.GoModTemplate {
		t.Fatal("init broke the module hard link")
	}
}

func TestInitRejectsLinkedScaffoldOutputs(t *testing.T) {
	for _, tc := range []struct {
		name string
		link func(string, string) error
	}{
		{"hard link", os.Link},
		{"symlink", os.Symlink},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := t.TempDir()
			source := filepath.Join(target, "main.spx")
			module := filepath.Join(target, "go.mod")
			index := filepath.Join(target, "assets", "index.json")
			writeCommandTestFile(t, source, "original source")
			writeCommandTestFile(t, index, "original settings")
			if err := tc.link(source, module); err != nil {
				t.Skipf("%s unavailable: %v", tc.name, err)
			}
			link, err := os.Lstat(module)
			if err != nil {
				t.Fatal(err)
			}

			cmd := CmdTool{Args: ExtraArgs{Path: target}, GoModTemplate: "new module"}
			if err := cmd.Init(); err == nil || !strings.Contains(err.Error(), "main.spx") || !strings.Contains(err.Error(), "go.mod") {
				t.Errorf("Init() = %v, want an error naming both linked outputs", err)
			}
			if got := readTestFile(t, source); got != "original source" {
				t.Errorf("source after init = %q", got)
			}
			if got := readTestFile(t, index); got != "original settings" {
				t.Errorf("settings after init = %q", got)
			}
			if current, err := os.Lstat(module); err != nil || !os.SameFile(link, current) {
				t.Errorf("init replaced the %s: %v", tc.name, err)
			}
		})
	}
}

func TestInitRollbackKeepsReplacementDirectory(t *testing.T) {
	root := t.TempDir()
	assets := filepath.Join(root, "assets")
	if err := os.Mkdir(assets, 0o755); err != nil {
		t.Fatal(err)
	}
	created, err := initDirectoryInfo(assets)
	if err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(root, "original")
	if err := os.Rename(assets, moved); err != nil {
		t.Fatal(err)
	}
	if _, err := initDirectoryInfo(assets); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat missing assets directory: %v", err)
	}
	if err := os.Mkdir(assets, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := removeInitPath(assets, created); err == nil {
		t.Error("rollback accepted the replacement directory")
	}
	if info, err := os.Stat(assets); err != nil || !info.IsDir() {
		t.Errorf("replacement directory was removed: %v", err)
	}
	if original, err := os.Stat(moved); err != nil || !os.SameFile(created, original) {
		t.Errorf("captured identity no longer matches the original directory: %v", err)
	}
}

func TestInitReportsScaffoldWriteFailures(t *testing.T) {
	for _, tt := range []struct {
		name, blocked, want string
		file                bool
	}{
		{"target directory", "", "failed to create target directory", true},
		{"assets directory", "assets", "failed to create assets directory", true},
		{"asset index", "assets/index.json", "failed to create assets/index.json", false},
		{"main program", "main.spx", "failed to create main.spx", false},
		{"module file", "go.mod", "failed to create go.mod", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "project")
			blocked := filepath.Join(target, tt.blocked)
			if tt.file {
				writeCommandTestFile(t, blocked, "occupied")
			} else if err := os.MkdirAll(blocked, 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := &CmdTool{Args: ExtraArgs{Path: target}, GoModTemplate: "module example.com/new-game\n"}
			if err := cmd.Init(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Init error = %v, want %q", err, tt.want)
			}
			if tt.file && readTestFile(t, blocked) != "occupied" {
				t.Fatal("initialization overwrote the blocking file")
			}
			if tt.name == "module file" {
				if _, err := os.Stat(filepath.Join(target, "assets")); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("failed init left new assets directory: %v", err)
				}
			}
		})
	}
}

func TestCommandRejectsInvalidSetup(t *testing.T) {
	cmd := &CmdTool{}
	if err := cmd.prepareCommand(commandSpec{name: "invalid", setup: 99}, "", ""); err == nil || !strings.Contains(err.Error(), "invalid setup") {
		t.Fatalf("setup error = %v", err)
	}
}

func TestEngineCommandsUseGeneratedProjectDirectory(t *testing.T) {
	for _, command := range []string{"editor", "rune"} {
		t.Run(command, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			project := filepath.Join(root, "generated project")
			if err := os.Mkdir(project, 0o755); err != nil {
				t.Fatal(err)
			}
			logPath := filepath.Join(root, "engine.log")
			t.Setenv("SPX_TEST_ENGINE_LOG", logPath)
			bin := installCommandTestTools(t, map[string]string{
				"godot": `printf '%s\000' "$PWD" "$@" > "$SPX_TEST_ENGINE_LOG"`,
			})
			setTestCommandLine(t, "spx", command, "--path", root)
			cmd := CmdTool{EditorPath: filepath.Join(bin, "godot")}
			help := cmd.initializeFlags()
			if err := cmd.parseCommandLineArgs(help); err != nil {
				t.Fatal(err)
			}
			before := workingDirectory(t)
			if err := cmd.setupPaths("generated project"); err != nil {
				t.Fatal(err)
			}
			if command == "editor" {
				err = cmd.executeEditor()
			} else {
				err = cmd.executeRune()
			}
			if err != nil {
				t.Fatal(err)
			}
			want := project + "\x00--path\x00" + project + "\x00"
			if command == "editor" {
				want += "-e\x00"
			}
			if got := readTestFile(t, logPath); got != want {
				t.Fatalf("Engine invocation = %q, want %q", got, want)
			}
			if cmd.Args.Path != root {
				t.Fatalf("Engine invocation changed source path to %q", cmd.Args.Path)
			}
			assertWorkingDirectory(t, before)
		})
	}
}

func TestBuildRejectsBlockedProjectFiles(t *testing.T) {
	for _, scenario := range []string{"Go directory", "generated main", "wasm output", "TinyGo output"} {
		t.Run(scenario, func(t *testing.T) {
			installCommandTestTools(t, map[string]string{
				"xgo": `printf 'package main\n' > xgo_autogen.go`,
				"go":  `test "$*" = 'mod tidy'`,
			})
			root := t.TempDir()
			cmd := &CmdTool{TargetDir: root, ProjectDir: filepath.Join(root, "project"), GoDir: filepath.Join(root, "project", "go")}
			cmd.WebDir = filepath.Join(cmd.ProjectDir, ".builds", "web")
			want := ""
			switch scenario {
			case "Go directory":
				writeCommandTestFile(t, cmd.GoDir, "existing file")
				want = "create Go source directory"
			case "generated main":
				writeCommandTestFile(t, filepath.Join(cmd.GoDir, "main.go", "keep"), "existing directory")
				want = "move generated Go source"
			default:
				writeCommandTestFile(t, filepath.Join(cmd.ProjectDir, ".builds"), "existing file")
				want = "failed to create web build directory"
				if scenario == "TinyGo output" {
					want = "failed to create TinyGo build directory"
				}
			}
			var err error
			if scenario == "TinyGo output" {
				err = cmd.buildTinyGo()
			} else {
				err = cmd.buildWasm()
			}
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("build error = %v, want %q", err, want)
			}
		})
	}
}

func TestTinyGoBuildOptions(t *testing.T) {
	for _, test := range []struct {
		target, tags, wantTarget string
	}{
		{"", "", "esp32-coreboard-v2"},
		{"esp32", "", "esp32-coreboard-v2"},
		{"pico", "fixture_tag", "pico"},
	} {
		t.Run(test.target, func(t *testing.T) {
			root := t.TempDir()
			argsPath := filepath.Join(root, "tinygo-args")
			t.Setenv("SPX_TEST_TINYGO_ARGS", argsPath)
			installCommandTestTools(t, map[string]string{
				"xgo":    `printf 'package main\n' > xgo_autogen.go`,
				"go":     "",
				"tinygo": `printf '%s\n' "$@" > "$SPX_TEST_TINYGO_ARGS"`,
			})
			cmd := &CmdTool{
				TargetDir: root, ProjectDir: filepath.Join(root, "project"), GoDir: filepath.Join(root, "project", "go"),
				Args: ExtraArgs{Target: test.target, Tags: test.tags},
			}
			if err := cmd.buildTinyGo(); err != nil {
				t.Fatal(err)
			}
			args := strings.Split(strings.TrimSpace(readTestFile(t, argsPath)), "\n")
			if !slices.Contains(args, "-target="+test.wantTarget) {
				t.Fatalf("TinyGo args = %q, want target %q", args, test.wantTarget)
			}
			var tags []string
			for _, arg := range args {
				if tag, ok := strings.CutPrefix(arg, "-tags="); ok {
					tags = append(tags, tag)
				}
			}
			var wantTags []string
			if test.tags != "" {
				wantTags = []string{test.tags}
			}
			if !slices.Equal(tags, wantTags) {
				t.Fatalf("TinyGo tags = %q, want %q", tags, wantTags)
			}
		})
	}
}

func TestSharedBuildArchitectureSelection(t *testing.T) {
	for _, platform := range []struct {
		goos, hostArch string
		supported      []string
	}{
		{"darwin", "arm64", []string{"amd64", "arm64"}},
		{"windows", "amd64", []string{"amd64", "386"}},
		{"linux", "arm64", []string{"amd64", "arm", "arm64", "386"}},
		{"freebsd", "386", []string{"386"}},
	} {
		for _, arch := range append([]string{"", "all", "invalid-architecture"}, platform.supported...) {
			t.Run(platform.goos+"/"+arch, func(t *testing.T) {
				got, err := targetArchitectures(platform.goos, platform.hostArch, arch)
				if arch == "invalid-architecture" && platform.goos != "darwin" {
					wantError := "invalid arch " + arch + ". Valid archs for " + platform.goos + ": " + strings.Join(platform.supported, ",")
					if got != nil || err == nil || err.Error() != wantError {
						t.Fatalf("architectures = %v, %v; want error %q", got, err, wantError)
					}
					return
				}
				want := []string{arch}
				if arch == "" {
					want = []string{platform.hostArch}
				}
				if arch == "all" || platform.goos == "darwin" {
					want = platform.supported
				}
				if err != nil || !slices.Equal(got, want) {
					t.Fatalf("architectures = %v, %v; want %v", got, err, want)
				}
			})
		}
	}
	if runtime.GOOS != "darwin" {
		cmd := &CmdTool{ProjectDir: t.TempDir(), Args: ExtraArgs{Arch: "invalid-architecture"}}
		if err := cmd.buildSharedLibrary(); err == nil || !strings.Contains(err.Error(), "invalid arch") {
			t.Fatalf("invalid architecture error = %v", err)
		}
	}
}

func TestSharedBuildReportsMissingHostLibrary(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS always builds both supported host architectures")
	}
	arch := "all"
	root := t.TempDir()
	cmd := &CmdTool{
		TargetDir: root, ProjectDir: filepath.Join(root, "project"), GoDir: filepath.Join(root, "project", "go"),
		LibPath: filepath.Join(root, "spx-test-"+runtime.GOARCH+".so"),
	}
	supported, err := targetArchitectures(runtime.GOOS, runtime.GOARCH, arch)
	if err != nil {
		t.Fatal(err)
	}
	arch = ""
	for _, candidate := range supported {
		if candidate != runtime.GOARCH {
			arch = candidate
			break
		}
	}
	if arch == "" {
		t.Skip("platform has no supported cross-build architecture")
	}
	cmd.Args.Arch = arch
	logPath := filepath.Join(root, "architecture.log")
	t.Setenv("SPX_TEST_ARCH_LOG", logPath)
	installCommandTestTools(t, map[string]string{
		"xgo": `printf 'package main\n' > xgo_autogen.go`,
		"go":  `if [ "$1" = build ]; then printf '%s' "$GOARCH" > "$SPX_TEST_ARCH_LOG"; fi`,
	})
	if err := cmd.buildSharedLibrary(); err == nil || !strings.Contains(err.Error(), "no shared library built for host architecture "+runtime.GOARCH) {
		t.Fatalf("cross-build error = %v, want missing host library", err)
	}
	if cmd.LibPath != "" || readTestFile(t, logPath) != arch {
		t.Fatalf("cross-build retained host library %q or did not build %s", cmd.LibPath, arch)
	}
}

func TestHideIOSFilesPreservesDirectoryBoundaries(t *testing.T) {
	for _, scenario := range []string{"literal project path", "missing directory", "unreadable directory", "blocked destination"} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			goDir := filepath.Join(root, "project[one]", "go")
			cmd := &CmdTool{GoDir: goDir}
			var warnings bytes.Buffer
			spxlog.SetOutput(&warnings)
			t.Cleanup(func() {
				spxlog.SetStdoutOutput(os.Stdout)
				spxlog.SetStderrOutput(os.Stderr)
			})

			if scenario == "missing directory" {
				cmd.hideIOSFiles()
				if warnings.Len() != 0 {
					t.Fatalf("first build warned about missing Go directory: %s", warnings.String())
				}
				return
			}
			if scenario == "unreadable directory" {
				writeCommandTestFile(t, goDir, "occupied")
				cmd.hideIOSFiles()
				if !strings.Contains(warnings.String(), goDir) || readTestFile(t, goDir) != "occupied" {
					t.Fatalf("directory failure did not preserve its source or report its path: %s", warnings.String())
				}
				return
			}

			writeCommandTestFile(t, filepath.Join(goDir, "ios_main.go"), "iOS source")
			writeCommandTestFile(t, filepath.Join(goDir, "ios_saved.go.txt"), "already hidden")
			writeCommandTestFile(t, filepath.Join(goDir, "main.go"), "main source")
			otherSource := filepath.Join(root, "projecto", "go", "ios_other.go")
			writeCommandTestFile(t, otherSource, "other project")
			if scenario == "blocked destination" {
				writeCommandTestFile(t, filepath.Join(goDir, "ios_blocked.go"), "blocked source")
				writeCommandTestFile(t, filepath.Join(goDir, "ios_blocked.go.txt", "keep"), "existing directory")
			}
			cmd.hideIOSFiles()
			if readTestFile(t, filepath.Join(goDir, "ios_main.go.txt")) != "iOS source" {
				t.Fatal("iOS source contents changed")
			}
			if _, err := os.Stat(filepath.Join(goDir, "ios_main.go")); !os.IsNotExist(err) {
				t.Fatalf("iOS source was not hidden: %v", err)
			}
			if readTestFile(t, filepath.Join(goDir, "ios_saved.go.txt")) != "already hidden" ||
				readTestFile(t, filepath.Join(goDir, "main.go")) != "main source" || readTestFile(t, otherSource) != "other project" {
				t.Fatal("hiding iOS sources changed an excluded file or another project")
			}
			if scenario == "blocked destination" {
				if readTestFile(t, filepath.Join(goDir, "ios_blocked.go")) != "blocked source" ||
					readTestFile(t, filepath.Join(goDir, "ios_blocked.go.txt", "keep")) != "existing directory" ||
					!strings.Contains(warnings.String(), "Failed to rename") {
					t.Fatalf("rename failure did not preserve both paths and warn: %s", warnings.String())
				}
			} else if warnings.Len() != 0 {
				t.Fatalf("unexpected warning: %s", warnings.String())
			}
		})
	}
}

func writeCommandTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func setTestCommandLine(t *testing.T, args ...string) {
	t.Helper()
	oldFlags, oldArgs := flag.CommandLine, os.Args
	flag.CommandLine = flag.NewFlagSet("spx", flag.ContinueOnError)
	flag.CommandLine.SetOutput(io.Discard)
	os.Args = args
	t.Cleanup(func() { flag.CommandLine, os.Args = oldFlags, oldArgs })
}

// installCommandTestTools isolates command lookup so no host SDK or browser can
// accidentally run when a test exercises external-tool orchestration.
func installCommandTestTools(t *testing.T, scripts map[string]string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake command tools use POSIX shell scripts")
	}
	binDir := t.TempDir()
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(binDir, name), []byte("#!/bin/sh\nset -eu\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)
	return binDir
}

// Restrict only a temporary test fixture; restore its mode before TempDir cleanup.
func restrictCommandTestPath(t *testing.T, name string, mode os.FileMode) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires POSIX permissions enforced for an unprivileged user")
	}
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(name, info.Mode().Perm()); err != nil && !os.IsNotExist(err) {
			t.Errorf("restore fixture permissions: %v", err)
		}
	})
}
