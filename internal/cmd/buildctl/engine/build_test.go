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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

func TestBuildEngineRejectsInvalidProfileBeforePreparingEnvironment(t *testing.T) {
	repoRoot := t.TempDir()
	moduleSource := filepath.Join(repoRoot, "godot_modules", "spx")
	mustWriteFile(t, filepath.Join(moduleSource, "SCsub"), []byte("# fixture\n"))
	mustWriteFile(t, filepath.Join(moduleSource, "config.py"), []byte("# fixture\n"))
	mustWriteFile(t, filepath.Join(moduleSource, "spx_scons_profile.json"), []byte(`{"schema":`))
	t.Setenv("SPX_MODULE_SRC", moduleSource)

	err := BuildEngine(BuildConfig{Target: "template", Platform: "linux"}, repoRoot)
	if err == nil || !strings.Contains(err.Error(), "parse SCons profile") {
		t.Fatalf("BuildEngine error = %v, want profile parse error", err)
	}
}

func TestSConsBuildScriptIncludesProfileAndCustomModule(t *testing.T) {
	module, moduleSource := loadEngineTestSPXModule(t, `{
  "schema": 1,
  "common": ["optimize=size", "module_text_server_adv_enabled=true"],
  "editor_release": [],
  "template_release": ["debug_symbols=false"]
}`)
	script := templateSConsBuildScript(
		"/tmp/spx tools/scons",
		module,
		[]string{"platform=android target=template_debug arch=arm32"},
	)
	for _, arg := range []string{
		"'/tmp/spx tools/scons'",
		"'optimize=size'",
		"'module_text_server_adv_enabled=true'",
		"'debug_symbols=false'",
		"'custom_modules=" + moduleSource + "'",
	} {
		if !strings.Contains(script, arg) {
			t.Fatalf("expected %q in script: %s", arg, script)
		}
	}
	if !strings.Contains(script, "'platform=android' 'target=template_debug' 'arch=arm32'") {
		t.Fatalf("expected command args in script: %s", script)
	}
}

func TestSConsScriptQuotesCommandPath(t *testing.T) {
	module, moduleSource := loadEngineTestSPXModule(t, `{
  "schema": 1,
  "common": [],
  "editor_release": [],
  "template_release": []
}`)
	script := templateSConsBuildScript("/tmp/spx tools/scons", module, []string{"platform=ios target=template_debug"})
	want := "'/tmp/spx tools/scons' 'platform=ios' 'target=template_debug' 'custom_modules=" + moduleSource + "'"
	if script != want {
		t.Fatalf("templateSConsBuildScript did not quote command path: %q", script)
	}
}

func TestBuildEngineDesktopCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executables require a POSIX shell")
	}
	module, moduleSource := loadEngineTestSPXModule(t, `{
  "schema": 1, "common": ["optimize=size"],
  "editor_release": ["debug_symbols=true"], "template_release": ["debug_symbols=false"]
}`)
	for _, target := range []string{"editor", "template"} {
		for _, platform := range []string{"linux", "macos", "windows"} {
			for _, failure := range []string{"success", "build"} {
				t.Run(target+"/"+platform+"/"+failure, func(t *testing.T) {
					root, err := filepath.EvalSymlinks(t.TempDir())
					if err != nil {
						t.Fatal(err)
					}
					buildEnv := buildEnvironment{
						EngineDir: filepath.Join(root, "godot"), BinDir: filepath.Join(root, "spx bin"),
						Platform: platform, Arch: "arm64", Version: "test",
					}
					plan, err := resolveEngineBuildShellPlan(buildEnv, BuildConfig{Target: target, Platform: platform})
					if err != nil {
						t.Fatal(err)
					}
					source, destination := plan.EditorSource, plan.EditorDestination
					wantArgs := []string{"optimize=size", "debug_symbols=true", "target=editor", "dev_build=yes", "compiledb=yes"}
					if plan.EditorUseVSProj {
						wantArgs = append(wantArgs, "vsproj=yes", "vsproj_gen_only=no")
					}
					if target == "template" {
						source, destination = plan.TemplateSource, plan.TemplateDestination
						wantArgs = []string{"optimize=size", "debug_symbols=false", "platform=" + plan.TemplateSConsPlatform, "target=template_release"}
					}
					source = filepath.Join(buildEnv.EngineDir, source)
					wantArgs = append(wantArgs, "custom_modules="+moduleSource)
					mustWriteFile(t, source, []byte("stale"))
					mustWriteFile(t, destination, []byte("old installation"))
					linked := filepath.Join(root, "linked template")
					if err := linkOrCopyFile(destination, linked); err != nil {
						t.Fatal(err)
					}
					database := filepath.Join(buildEnv.EngineDir, "compile_commands.json")
					mustWriteFile(t, database, []byte("[]\n"))
					scons := filepath.Join(root, "build tools", "scons")
					writeEngineTestTool(t, scons, `set -eu
test -s .spx_build_lock/pid
printf '%s\n' "$PWD" "$SPX_MARKER" "$@" > "$SPX_BUILD_RECORD"
vsproj=no
vsproj_gen_only=yes
compiledb=no
for arg in "$@"; do
  case "$arg" in
    vsproj=*) vsproj=${arg#vsproj=} ;;
    vsproj_gen_only=*) vsproj_gen_only=${arg#vsproj_gen_only=} ;;
    compiledb=*) compiledb=${arg#compiledb=} ;;
  esac
done
# Godot exits successfully before building targets in project-only mode.
if [ "$vsproj" = yes ] && [ "$vsproj_gen_only" = yes ]; then exit 0; fi
if [ "$SPX_FAILURE" = build ]; then exit 23; fi
printf built > "$SPX_ARTIFACT"
if [ "$compiledb" = yes ]; then
  printf '[{"command":"built editor"}]\n' > compile_commands.json
fi
`)
					env := shared.CurrentEnvMap()
					env["SPX_MARKER"] = "space ' quote $literal"
					env["SPX_FAILURE"] = failure
					env["SPX_ARTIFACT"] = source
					env["SPX_BUILD_RECORD"] = filepath.Join(root, "build record")
					if target == "editor" {
						err = buildEngineEditor(buildEnv, env, scons, module, plan, false)
					} else {
						err = buildEngineTemplate(buildEnv, env, scons, module, plan)
					}
					wantOutput := "built"
					if failure == "success" {
						if err != nil {
							t.Fatal(err)
						}
					} else {
						var exitErr *exec.ExitError
						if !errors.As(err, &exitErr) || exitErr.ExitCode() != 23 {
							t.Fatalf("build error = %v, want exit 23", err)
						}
						wantOutput = "old installation"
					}
					wantDatabase := "[]\n"
					if target == "editor" && failure == "success" {
						wantDatabase = "[{\"command\":\"built editor\"}]\n"
					}
					if data, err := os.ReadFile(database); err != nil || string(data) != wantDatabase {
						t.Fatalf("compilation database = %q (%v), want %q", data, err, wantDatabase)
					}
					wantRecord := append([]string{buildEnv.EngineDir, env["SPX_MARKER"]}, wantArgs...)
					assertEngineTestCommandRecord(t, env["SPX_BUILD_RECORD"], wantRecord)
					data, err := os.ReadFile(destination)
					if err != nil || string(data) != wantOutput {
						t.Fatalf("installed artifact = %q (%v), want %q", data, err, wantOutput)
					}
					if got, err := os.ReadFile(linked); err != nil || string(got) != "old installation" {
						t.Fatalf("build mutated a shared template: %q, %v", got, err)
					}
					if _, err := os.Stat(filepath.Join(buildEnv.EngineDir, ".spx_build_lock")); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("build lock was not released: %v", err)
					}
				})
			}
		}
	}
}

func TestBuildEngineEditorModuleTests(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executables require a POSIX shell")
	}
	module, moduleSource := loadEngineTestSPXModule(t, `{"schema":1,"common":[],"editor_release":[],"template_release":[]}`)
	for _, platform := range []string{"linux", "macos", "windows"} {
		for _, failure := range []string{"success", "build", "list", "empty", "test"} {
			t.Run(platform+"/"+failure, func(t *testing.T) {
				root, err := filepath.EvalSymlinks(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				buildEnv := buildEnvironment{
					EngineDir: filepath.Join(root, "godot"), BinDir: filepath.Join(root, "spx bin"),
					Platform: platform, Arch: "arm64", Version: "test",
				}
				plan, err := resolveEngineBuildShellPlan(buildEnv, BuildConfig{Target: "editor"})
				if err != nil {
					t.Fatal(err)
				}
				source := filepath.Join(buildEnv.EngineDir, plan.EditorSource)
				writeEngineTestTool(t, source, `set -eu
test -s .spx_build_lock/pid
if [ "$#" = 4 ]; then
  printf '%s\n' "$PWD" "$SPX_MARKER" "$@" > "$SPX_RECORD.list"
  [ "$SPX_FAILURE" != list ] || exit 23
  if [ "$SPX_FAILURE" = empty ]; then printf '0 test cases\n'; else printf '[SPX] fixture\n'; fi
else
  test -s "$SPX_RECORD.list"
  printf '%s\n' "$PWD" "$SPX_MARKER" "$@" > "$SPX_RECORD.test"
  [ "$SPX_FAILURE" != test ] || exit 23
fi
`)
				mustWriteFile(t, plan.EditorDestination, []byte("old installation"))
				scons := filepath.Join(root, "build tools", "scons")
				writeEngineTestTool(t, scons, `set -eu
test -s .spx_build_lock/pid
printf '%s\n' "$PWD" "$SPX_MARKER" "$@" > "$SPX_RECORD.build"
[ "$SPX_FAILURE" != build ] || exit 23
`)
				env := shared.CurrentEnvMap()
				env["SPX_MARKER"] = "space ' quote $literal"
				env["SPX_FAILURE"] = failure
				env["SPX_RECORD"] = filepath.Join(root, "commands")
				err = buildEngineEditor(buildEnv, env, scons, module, plan, true)
				if failure == "success" {
					if err != nil {
						t.Fatal(err)
					}
				} else if failure == "empty" {
					if err == nil || !strings.Contains(err.Error(), "did not register SPX module tests") {
						t.Fatalf("empty test list error = %v", err)
					}
				} else {
					var exitErr *exec.ExitError
					if !errors.As(err, &exitErr) || exitErr.ExitCode() != 23 {
						t.Fatalf("error = %v, want exit 23", err)
					}
				}
				wantBuild := []string{buildEnv.EngineDir, env["SPX_MARKER"], "target=editor", "dev_build=yes", "compiledb=yes", "tests=yes"}
				if plan.EditorUseVSProj {
					wantBuild = append(wantBuild, "vsproj=yes", "vsproj_gen_only=no")
				}
				assertEngineTestCommandRecord(t, env["SPX_RECORD"]+".build", append(wantBuild, "custom_modules="+moduleSource))
				wantTest := []string{buildEnv.EngineDir, env["SPX_MARKER"], "--headless", "--test", "--test-case=*SPX*"}
				for _, stage := range []string{"list", "test"} {
					path := env["SPX_RECORD"] + "." + stage
					called := failure != "build" && (stage == "list" || failure == "success" || failure == "test")
					if !called {
						if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
							t.Fatalf("unexpected %s execution after %s failure", stage, failure)
						}
						continue
					}
					args := append([]string(nil), wantTest...)
					if stage == "list" {
						args = append(args, "--list-test-cases")
					}
					assertEngineTestCommandRecord(t, path, args)
				}
				wantInstalled := []byte("old installation")
				if failure == "success" {
					wantInstalled, err = os.ReadFile(source)
					if err != nil {
						t.Fatal(err)
					}
				}
				if data, err := os.ReadFile(plan.EditorDestination); err != nil || string(data) != string(wantInstalled) {
					t.Fatalf("installed artifact = %q (%v), want %q", data, err, wantInstalled)
				}
				if _, err := os.Stat(engineBuildLockDir(buildEnv.EngineDir)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("build lock was not released: %v", err)
				}
			})
		}
	}
}

func TestAndroidTemplateRequiresJDK(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("JDK fixture requires a POSIX shell")
	}
	home := t.TempDir()
	t.Setenv("JAVA_HOME", home)
	t.Setenv("PATH", filepath.Join(home, "bin"))
	writeEngineTestTool(t, filepath.Join(home, "bin", "java"), "exit 1\n")
	err := buildEngineTemplate(buildEnvironment{EngineDir: t.TempDir()}, nil, "scons", shared.SPXModule{}, BuildShellPlan{Platform: "android"})
	if err == nil || !strings.Contains(err.Error(), "JDK") {
		t.Fatalf("build without JDK or package manager: %v", err)
	}
}

func TestAndroidTemplateKeepsSourceOnAPKFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("mobile template commands require bash")
	}
	env := buildEnvironment{EngineDir: t.TempDir(), TemplateDir: t.TempDir()}
	bin := filepath.Join(env.EngineDir, "bin")
	mustWriteFile(t, filepath.Join(bin, "android_release.apk"), []byte("apk"))
	mustWriteFile(t, filepath.Join(bin, "android_source.zip"), []byte("new"))
	previous := filepath.Join(env.TemplateDir, "android_source.zip")
	mustWriteFile(t, previous, []byte("previous"))
	blocked := filepath.Join(env.TemplateDir, "android_release.apk")
	mustMkdirAll(t, blocked)
	err := buildMobileTemplate(env, shared.CurrentEnvMap(), ":", BuildShellPlan{Platform: "android"})
	if err == nil || !strings.Contains(err.Error(), blocked) {
		t.Fatalf("install blocked APK: %v", err)
	}
	assertFileContent(t, previous, "previous")
}

func TestBuildEngineMobileTemplateCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture executables require a POSIX shell")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	module, moduleSource := loadEngineTestSPXModule(t, `{
  "schema": 1, "common": ["optimize=size"],
  "editor_release": [], "template_release": ["debug_symbols=false"]
}`)
	for _, tt := range []struct{ platform, failure string }{
		{"ios", "success"}, {"ios", "build"},
		{"android", "success"}, {"android", "build"}, {"android", "post"},
	} {
		t.Run(tt.platform+"/"+tt.failure, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			buildEnv := buildEnvironment{
				EngineDir: filepath.Join(root, "custom engine"), TemplateDir: filepath.Join(root, "templates"),
			}
			plan := BuildShellPlan{
				Platform:              tt.platform,
				TemplateSConsCommands: []string{"platform=" + tt.platform + " target=template_release arch=arm64"},
				TemplatePostDir:       filepath.Join("platform", "android", "java"),
				TemplatePostCommands:  []string{"./gradlew generateGodotTemplates"},
			}
			postDir := filepath.Join(buildEnv.EngineDir, plan.TemplatePostDir)
			if tt.failure == "build" {
				plan.TemplateSConsCommands = append(plan.TemplateSConsCommands, "arch=should_not_run")
			}
			mustMkdirAll(t, buildEnv.TemplateDir)
			for _, name := range []string{"godot_ios.zip", "android_debug.apk", "android_release.apk", "android_source.zip"} {
				// Existing artifacts must not be copied when either command fails.
				mustWriteFile(t, filepath.Join(buildEnv.EngineDir, "bin", name), []byte("stale"))
			}
			javaHome := filepath.Join(root, "test jdk")
			writeEngineTestTool(t, filepath.Join(javaHome, "bin", "java"),
				"printf '%s\\n' 'openjdk version \""+release.DefaultRuntimeLock().Toolchain.JDK+".0.0\"'\n")
			t.Setenv("JAVA_HOME", javaHome)
			t.Setenv("PATH", shared.PrependToPath(os.Getenv("PATH"), filepath.Join(javaHome, "bin")))
			scons := filepath.Join(root, "build tools", "scons")
			writeEngineTestTool(t, scons, `set -eu
test -s .spx_build_lock/pid
printf locked > .spx_build_lock/mobile
printf '%s\n' "$PWD" "$SPX_MARKER" "$JAVA_HOME" "$@" > "$SPX_BUILD_RECORD"
if [ "$SPX_FAILURE" = build ]; then exit 23; fi
for name in godot_ios.zip android_debug.apk android_release.apk android_source.zip; do
  printf built > "bin/$name"
done
`)
			writeEngineTestTool(t, filepath.Join(postDir, "gradlew"), `set -eu
test ! -e ../.spx_build_lock
test -s "$SPX_ENGINE_DIR/.spx_build_lock/pid"
test -s "$SPX_ENGINE_DIR/.spx_build_lock/mobile"
test -s "$SPX_BUILD_RECORD"
printf '%s\n' "$PWD" "$SPX_MARKER" "$JAVA_HOME" "$@" > "$SPX_POST_RECORD"
if [ "$SPX_FAILURE" = post ]; then exit 23; fi
printf post > "$SPX_ENGINE_DIR/bin/android_source.zip"
`)
			env := shared.CurrentEnvMap()
			env["JAVA_HOME"] = "caller java home"
			env["SPX_MARKER"] = "space ' quote $literal"
			env["SPX_FAILURE"] = tt.failure
			env["SPX_ENGINE_DIR"] = buildEnv.EngineDir
			env["SPX_BUILD_RECORD"] = filepath.Join(root, "build-record")
			env["SPX_POST_RECORD"] = filepath.Join(root, "post-record")
			var outputs map[string]string
			if tt.failure == "success" {
				if tt.platform == "ios" {
					outputs = map[string]string{"ios.zip": "built"}
				} else {
					outputs = map[string]string{"android_debug.apk": "built", "android_release.apk": "built", "android_source.zip": "post"}
				}
			}
			for name := range outputs {
				dst := filepath.Join(buildEnv.TemplateDir, name)
				mustWriteFile(t, dst, []byte("previous"))
				if err := linkOrCopyFile(dst, filepath.Join(root, "previous", name)); err != nil {
					t.Fatal(err)
				}
			}
			err = buildEngineTemplate(buildEnv, env, scons, module, plan)
			if tt.failure == "success" {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) || exitErr.ExitCode() != 23 {
					t.Fatalf("build error = %v, want exit 23", err)
				}
			}
			wantJavaHome := env["JAVA_HOME"]
			if tt.platform == "android" {
				wantJavaHome = javaHome
			}
			assertEngineTestCommandRecord(t, env["SPX_BUILD_RECORD"], []string{
				buildEnv.EngineDir, env["SPX_MARKER"], wantJavaHome, "optimize=size", "debug_symbols=false",
				"platform=" + tt.platform, "target=template_release", "arch=arm64", "custom_modules=" + moduleSource,
			})
			if tt.platform == "android" && tt.failure != "build" {
				assertEngineTestCommandRecord(t, env["SPX_POST_RECORD"], []string{postDir, env["SPX_MARKER"], javaHome, "generateGodotTemplates"})
			} else if shared.FileExists(env["SPX_POST_RECORD"]) {
				t.Fatal("unexpected post-build command")
			}
			if env["JAVA_HOME"] != "caller java home" {
				t.Fatal("JDK exports mutated the caller environment")
			}
			for _, lock := range []string{
				filepath.Join(buildEnv.EngineDir, ".spx_build_lock"),
				filepath.Join(filepath.Dir(postDir), ".spx_build_lock"),
			} {
				if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("build lock %s was not released: %v", lock, err)
				}
			}
			entries, err := os.ReadDir(buildEnv.TemplateDir)
			if err != nil || len(entries) != len(outputs) {
				t.Fatalf("template outputs = %v (%v), want %v", entries, err, outputs)
			}
			for name, want := range outputs {
				assertFileContent(t, filepath.Join(root, "previous", name), "previous")
				assertFileContent(t, filepath.Join(buildEnv.TemplateDir, name), want)
			}
		})
	}
}

func TestShellJoinRoundTrip(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is unavailable")
	}
	want := []string{
		"platform=windows",
		"custom_modules=C:/SPX Modules/module's $(not-executed)",
	}
	script := "set -- " + shellJoin(want) + `; printf '%s\n' "$@"`
	output, err := exec.Command(bash, "-c", script).Output()
	if err != nil {
		t.Fatalf("shell round trip returned error: %v", err)
	}
	got := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("shell round trip = %#v, want %#v", got, want)
	}
}

func TestMergeStringMapsOverridesExisting(t *testing.T) {
	merged := mergeStringMaps(
		map[string]string{"PATH": "/usr/bin", "A": "1"},
		map[string]string{"PATH": "/custom/bin:/usr/bin", "B": "2"},
	)
	if merged["PATH"] != "/custom/bin:/usr/bin" || merged["A"] != "1" || merged["B"] != "2" {
		t.Fatalf("unexpected merged map: %#v", merged)
	}
}

func TestBuildEngineEntryPoint(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("toolchain fixture requires Linux or macOS")
	}
	for _, scenario := range []string{"editor", "template", "invalid platform", "invalid target", "template tests", "template directory", "missing python", "missing source"} {
		t.Run(scenario, func(t *testing.T) {
			root := isolateEngineEnvironment(t)
			t.Chdir(root)
			_, moduleSource := loadEngineTestSPXModule(t, `{"schema":1,"common":[],"editor_release":[],"template_release":[]}`)
			t.Setenv("SPX_MODULE_SRC", moduleSource)
			cfg := BuildConfig{Target: "template", Platform: "linux"}
			if scenario == "editor" {
				cfg.Target = "editor"
			}
			env, err := shared.ResolveBuildEnvironment(root, cfg.Platform)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := resolveEngineBuildShellPlan(env, cfg)
			if err != nil {
				t.Fatal(err)
			}
			lock := release.DefaultRuntimeLock()
			bin := filepath.Join(root, "tools")
			for _, name := range []string{"go", "xgo", "python3"} {
				writeEngineTestTool(t, filepath.Join(bin, name), "exit 0\n")
			}
			// Keep macOS toolchain discovery inside the fixture as well.
			t.Setenv("SDKROOT", root)
			t.Setenv("CC", filepath.Join(bin, "go"))
			t.Setenv("CXX", filepath.Join(bin, "go"))
			for _, name := range []string{"CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS"} {
				t.Setenv(name, "")
			}
			// Any source acquisition is intercepted; no real git or installer is on PATH.
			writeEngineTestTool(t, filepath.Join(bin, "git"), "printf '%s\\n' '"+lock.Godot.Commit+"'\n")
			venvBin := filepath.Join(root, ".bin", "scons-"+lock.Toolchain.SCons, "bin")
			writeEngineTestTool(t, filepath.Join(venvBin, "python"), "printf '%s\\n' '"+lock.Toolchain.SCons+"'\n")
			record := filepath.Join(root, "scons-record")
			t.Setenv("SPX_BUILD_RECORD", record)
			writeEngineTestTool(t, filepath.Join(venvBin, "scons"), "[ \"$1\" = --version ] && exit 0\nprintf '%s\\n' \"$@\" > \"$SPX_BUILD_RECORD\"\n")
			t.Setenv("PATH", bin)
			source, destination := plan.TemplateSource, plan.TemplateDestination
			if scenario == "editor" {
				source, destination = plan.EditorSource, plan.EditorDestination
			}
			mustWriteFile(t, filepath.Join(env.EngineDir, source), []byte("built artifact"))
			wantError := ""
			switch scenario {
			case "invalid platform":
				cfg.Platform, wantError = "invalid", "unsupported platform"
			case "invalid target":
				cfg.Target, wantError = "invalid", "unsupported build target"
			case "template tests":
				cfg.TestModule, wantError = true, "SPX module tests require a host editor build"
			case "template directory":
				mustWriteFile(t, filepath.Dir(env.TemplateDir), []byte("blocked"))
				wantError = "not a directory"
			case "missing python":
				if err := os.Remove(filepath.Join(bin, "python3")); err != nil {
					t.Fatal(err)
				}
				wantError = "neither python3 nor python"
			case "missing source":
				writeEngineTestTool(t, filepath.Join(bin, "git"), "exit 73\n")
				if err := os.RemoveAll(env.EngineDir); err != nil {
					t.Fatal(err)
				}
				wantError = "exit status 73"
			}
			err = BuildEngine(cfg, root)
			if wantError != "" {
				if err == nil || !strings.Contains(err.Error(), wantError) {
					t.Fatalf("BuildEngine error = %v, want %q", err, wantError)
				}
				if shared.FileExists(record) || shared.FileExists(destination) {
					t.Fatal("preparation failure ran the build or installed an artifact")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(destination); err != nil || string(data) != "built artifact" {
				t.Fatalf("installed artifact = %q, %v", data, err)
			}
			if data, err := os.ReadFile(record); err != nil || !strings.Contains(string(data), "target="+map[string]string{"editor": "editor", "template": "template_release"}[scenario]) {
				t.Fatalf("build command = %q, %v", data, err)
			}
		})
	}
}

func TestBuildEngineWebTemplate(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("EMSDK fixture requires Linux or macOS")
	}
	commands := make(map[string]string)
	for _, name := range []string{"bash", "env", "head"} {
		path, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("%s is unavailable", name)
		}
		commands[name] = path
	}
	optimized, unoptimized := true, false
	for _, tt := range []struct {
		name, mode, profile string
		optimize            *bool
	}{
		{"normal", "normal", "no", nil},
		{"minigame", "minigame", "no", nil},
		{"optimized profile", "normal", "yes", nil},
		{"optimized override", "normal", "no", &optimized},
		{"fast override", "miniprogram", "yes", &unoptimized},
		{"sdk failure", "normal", "no", nil},
		{"build failure", "normal", "no", nil},
		{"cache failure", "normal", "no", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			module, moduleSource := loadEngineTestSPXModule(t, `{"schema":1,"common":["web_link_optimize=`+tt.profile+`"],"editor_release":[],"template_release":["optimize=size"]}`)
			root := isolateEngineEnvironment(t)
			sdk := filepath.Join(root, ".local", "share", "emsdk", "emsdk")
			if runtime.GOOS == "darwin" {
				sdk = filepath.Join(root, "Library", "Application Support", "emsdk", "emsdk")
			}
			bin := filepath.Join(root, "tools")
			for _, name := range []string{"env", "head"} {
				writeEngineTestTool(t, filepath.Join(bin, name), "exec "+shared.ShellQuote(commands[name])+" \"$@\"\n")
			}
			// Login profiles must not replace the isolated PATH or load host SDKs.
			writeEngineTestTool(t, filepath.Join(bin, "bash"), "[ \"$1\" = -lc ] && [ \"$#\" = 2 ] || exit 98\nexec "+shared.ShellQuote(commands["bash"])+" --noprofile --norc -c \"$2\"\n")
			t.Setenv("PATH", bin)
			compilerBin := filepath.Join(sdk, "upstream", "emscripten")
			t.Setenv("EM_CACHE", filepath.Join(root, "em-cache"))
			t.Setenv("EM_CONFIG", filepath.Join(root, "em-config"))
			version := release.DefaultRuntimeLock().Toolchain.EMSDK
			for _, compiler := range []string{"emcc", "em++"} {
				writeEngineTestTool(t, filepath.Join(compilerBin, compiler), "printf '%s\\n' 'emcc fixture "+version+"'\n")
			}
			mustWriteFile(t, filepath.Join(sdk, "emsdk_env.sh"), []byte("export EMSDK="+shared.ShellQuote(sdk)+"\nexport PATH="+shared.ShellQuote(compilerBin)+":\"$PATH\"\n"))
			writeEngineTestTool(t, filepath.Join(sdk, "emsdk"), "[ \"$1\" = activate ] || exit 90\n[ \"$SPX_WEB_CASE\" != 'sdk failure' ] || exit 23\n")
			t.Setenv("SPX_WEB_CASE", tt.name)
			env := buildEnvironment{EngineDir: filepath.Join(root, "godot"), TemplateDir: filepath.Join(root, "templates"), BinDir: filepath.Join(root, "bin"), Version: "test"}
			plan, err := resolveEngineBuildShellPlan(env, BuildConfig{Target: "template", Platform: "web", Mode: tt.mode, WebLinkOptimize: tt.optimize})
			if err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(env.EngineDir, "bin", "godot.web.template_release.wasm32.nothreads.zip")
			mustWriteFile(t, source, []byte("web template"))
			previous := filepath.Join(env.TemplateDir, "web_debug.zip")
			mustWriteFile(t, previous, []byte("previous"))
			commandEnv := shared.CurrentEnvMap()
			commandEnv["EMSDK"] = "old SDK"
			commandEnv["SPX_BUILD_RECORD"] = filepath.Join(root, "build-record")
			scons := filepath.Join(root, "scons")
			writeEngineTestTool(t, scons, "[ \"$SPX_WEB_CASE\" != 'build failure' ] || exit 23\nprintf '%s\\n' \"$EMSDK\" \"$@\" > \"$SPX_BUILD_RECORD\"\n")
			if tt.name == "cache failure" {
				mustWriteFile(t, filepath.Dir(plan.WebCachedTemplateZip), []byte("blocked"))
			} else {
				mustWriteFile(t, plan.WebCachedTemplateZip, []byte("old installation"))
			}
			err = buildEngineTemplate(env, commandEnv, scons, module, plan)
			if commandEnv["EMSDK"] != "old SDK" {
				t.Fatal("SDK exports mutated the caller environment")
			}
			assertFileContent(t, previous, "previous")
			if entries, err := os.ReadDir(env.TemplateDir); err != nil || len(entries) != 1 {
				t.Fatalf("Godot template directory changed: %v, %v", entries, err)
			}
			if strings.HasSuffix(tt.name, "failure") {
				if tt.name == "cache failure" {
					if err == nil || !strings.Contains(err.Error(), "not a directory") {
						t.Fatalf("cache error = %v, want blocked destination", err)
					}
				} else {
					var exitErr *exec.ExitError
					if !errors.As(err, &exitErr) || exitErr.ExitCode() != 23 {
						t.Fatalf("build error = %v, want exit 23", err)
					}
					assertFileContent(t, plan.WebCachedTemplateZip, "old installation")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantArgs := []string{sdk, "web_link_optimize=" + tt.profile, "optimize=size", "platform=web", "target=template_release", "threads=no"}
			if tt.optimize != nil {
				wantArgs = append(wantArgs, fmt.Sprintf("web_link_optimize=%t", *tt.optimize))
			}
			wantArgs = append(wantArgs, "custom_modules="+moduleSource)
			assertEngineTestCommandRecord(t, commandEnv["SPX_BUILD_RECORD"], wantArgs)
			assertFileContent(t, plan.WebCachedTemplateZip, "web template")
			if entries, err := os.ReadDir(env.BinDir); err != nil || len(entries) != 1 {
				t.Fatalf("unexpected web installation: %v, %v", entries, err)
			}
		})
	}
}

func TestBuildArtifactHelpers(t *testing.T) {
	root := t.TempDir()
	if err := copyGlobMatches("[", root); err == nil {
		t.Fatal("invalid glob accepted")
	}
	if err := copyGlobMatches(filepath.Join(root, "*.apk"), root); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "artifact.apk")
	mustWriteFile(t, source, []byte("artifact"))
	blocked := filepath.Join(root, "blocked")
	mustWriteFile(t, blocked, nil)
	if err := copyGlobMatches(filepath.Join(root, "*.apk"), blocked); err == nil {
		t.Fatal("blocked copy destination accepted")
	}
	if err := buildEngineTemplate(buildEnvironment{}, nil, "", shared.SPXModule{}, BuildShellPlan{Platform: "unsupported"}); err == nil || !strings.Contains(err.Error(), "unknown platform") {
		t.Fatalf("unsupported template=%v", err)
	}
	if script := templateSConsBuildScript("scons", shared.SPXModule{}, []string{"", " \t"}); script != "" {
		t.Fatalf("blank script=%q", script)
	}
}

func TestWaitForNonEmptyFile(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty")
	mustWriteFile(t, empty, nil)
	for _, tt := range []struct {
		path    string
		message string
	}{{filepath.Join(root, "missing"), "waiting for"}, {empty, "file is still empty"}, {root, "file is still empty"}} {
		if err := waitForNonEmptyFile(tt.path, 0); err == nil || !strings.Contains(err.Error(), tt.message) {
			t.Fatalf("wait %s=%v", tt.path, err)
		}
	}
	synctest.Test(t, func(t *testing.T) {
		ready := filepath.Join(root, "eventual")
		done := make(chan error, 1)
		go func() { done <- waitForNonEmptyFile(ready, time.Second) }()
		synctest.Wait()
		select {
		case err := <-done:
			t.Fatalf("wait completed before the file was ready: %v", err)
		default:
		}
		mustWriteFile(t, ready, []byte("ready"))
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func loadEngineTestSPXModule(t *testing.T, profile string) (shared.SPXModule, string) {
	t.Helper()
	moduleSource := filepath.Join(t.TempDir(), "SPX Modules", "spx")
	mustWriteFile(t, filepath.Join(moduleSource, "SCsub"), []byte("# fixture\n"))
	mustWriteFile(t, filepath.Join(moduleSource, "config.py"), []byte("# fixture\n"))
	mustWriteFile(t, filepath.Join(moduleSource, shared.SConsProfileFilename), []byte(profile))
	module, err := shared.LoadSPXModule(moduleSource)
	if err != nil {
		t.Fatalf("LoadSPXModule returned error: %v", err)
	}
	return module, moduleSource
}

func writeEngineTestTool(t *testing.T, path, script string) {
	t.Helper()
	mustWriteFile(t, path, []byte("#!/bin/sh\n"+script))
	if err := os.Chmod(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func assertEngineTestCommandRecord(t *testing.T, path string, want []string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if got := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"); err != nil || !slices.Equal(got, want) {
		t.Fatalf("command record = %q (%v), want %q", data, err, want)
	}
}
