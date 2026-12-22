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
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	toolpkg "github.com/goplus/spx/v4/internal/cmd/buildctl/tool"
)

type buildEnvironment = shared.BuildEnvironment

func BuildEngine(cfg BuildConfig, repoRoot string) error {
	buildEnv, err := shared.ResolveBuildEnvironment(repoRoot, cfg.Platform)
	if err != nil {
		return err
	}
	module, err := shared.LoadSPXModule(buildEnv.SPXModuleSrc)
	if err != nil {
		return err
	}
	plan, err := resolveEngineBuildShellPlan(buildEnv, cfg)
	if err != nil {
		return err
	}
	if cfg.TestModule && plan.Target != "editor" {
		return fmt.Errorf("SPX module tests require a host editor build")
	}
	commandEnv, sconsCommand, err := prepareEngineBuildEnvironment(buildEnv)
	if err != nil {
		return err
	}

	switch plan.Target {
	case "editor":
		return buildEngineEditor(buildEnv, commandEnv, sconsCommand, module, plan, cfg.TestModule)
	case "template":
		return buildEngineTemplate(buildEnv, commandEnv, sconsCommand, module, plan)
	default:
		return fmt.Errorf("unsupported build target: %s", plan.Target)
	}
}

func prepareEngineBuildEnvironment(buildEnv buildEnvironment) (map[string]string, string, error) {
	runOptionalStreamingCommand("", "xgo", "version")
	runOptionalStreamingCommand("", "go", "version")

	if err := os.MkdirAll(buildEnv.TemplateDir, 0o755); err != nil {
		return nil, "", err
	}

	printBuildEnvironmentSummary(buildEnv)

	sconsCommand, err := toolpkg.EnsureSCons()
	if err != nil {
		return nil, "", err
	}
	if err := shared.EnsureEngineSource(buildEnv.RepoRoot, func(name string, args ...string) error {
		return shared.RunStreamingCommand("", name, args...)
	}); err != nil {
		return nil, "", err
	}

	commandEnv, err := shared.CurrentBuildEnv()
	if err != nil {
		return nil, "", err
	}
	return commandEnv, sconsCommand, nil
}

func printBuildEnvironmentSummary(buildEnv buildEnvironment) {
	fmt.Fprintf(os.Stdout, "PROJ_DIR=%s\n", buildEnv.RepoRoot)
	fmt.Fprintf(os.Stdout, "ENGINE_DIR=%s\n", buildEnv.EngineDir)
	fmt.Fprintf(os.Stdout, "GODOT_SRC=%s\n", buildEnv.EngineDir)
	fmt.Fprintf(os.Stdout, "ENGINE_VERSION=%s\n", buildEnv.EngineVersion)
	fmt.Fprintf(os.Stdout, "SPX_BIN=%s\n", buildEnv.BinDir)
	fmt.Fprintf(os.Stdout, "VERSION=%s\n", buildEnv.Version)
	fmt.Fprintf(os.Stdout, "Platform: %s\n", buildEnv.Platform)
	fmt.Fprintf(os.Stdout, "Architecture: %s\n", buildEnv.Arch)
	fmt.Fprintf(os.Stdout, "Destination directory: %s\n", buildEnv.TemplateDir)
	fmt.Fprintf(os.Stdout, "Godot source: %s@%s (%s)\n", buildEnv.GodotRepository, buildEnv.GodotCommit, buildEnv.GodotRef)
	fmt.Fprintf(os.Stdout, "SPX module source: %s\n", buildEnv.SPXModuleSrc)
}

func buildEngineEditor(buildEnv buildEnvironment, commandEnv map[string]string, sconsCommand string, module shared.SPXModule, plan BuildShellPlan, testModule bool) error {
	// Generate the host compilation database alongside the editor.
	buildArgs := []string{"target=editor", "dev_build=yes", "compiledb=yes"}
	if testModule {
		buildArgs = append(buildArgs, "tests=yes")
	}
	if plan.EditorUseVSProj {
		buildArgs = append(buildArgs, "vsproj=yes", "vsproj_gen_only=no")
	}
	args := module.EditorBuildArgs(buildArgs...)
	fmt.Fprintf(os.Stdout, "scons %s\n", shellJoin(args))
	return withEngineBuildLock(engineBuildLockDir(buildEnv.EngineDir), func() error {
		if err := runTrackedEngineCommandWithEnv(buildEnv.EngineDir, commandEnv, sconsCommand, args...); err != nil {
			return err
		}
		source := filepath.Join(buildEnv.EngineDir, plan.EditorSource)
		if testModule {
			if err := runSPXModuleTests(buildEnv.EngineDir, commandEnv, source); err != nil {
				return err
			}
		}
		fmt.Fprintf(os.Stdout, "Destination binary path: %s\n", plan.EditorDestination)
		return copyEngineAssetAtomically(source, plan.EditorDestination, nil)
	})
}

func runSPXModuleTests(workdir string, env map[string]string, editor string) error {
	args := []string{"--headless", "--test", "--test-case=*SPX*"}
	output, err := shared.RunCommandOutputWithEnv(workdir, shared.EnvMapToSlice(env), editor, append(args, "--list-test-cases")...)
	fmt.Fprint(os.Stdout, string(output))
	if err != nil {
		return fmt.Errorf("list SPX module tests: %w", err)
	}
	if !bytes.Contains(output, []byte("[SPX]")) {
		return fmt.Errorf("the tests=yes editor did not register SPX module tests")
	}
	if err := runTrackedEngineCommandWithEnv(workdir, env, editor, args...); err != nil {
		return fmt.Errorf("run SPX module tests: %w", err)
	}
	return nil
}

func buildEngineTemplate(buildEnv buildEnvironment, commandEnv map[string]string, sconsCommand string, module shared.SPXModule, plan BuildShellPlan) error {
	fmt.Fprintf(os.Stdout, "Output directory: %s\n", buildEnv.TemplateDir)

	switch plan.Platform {
	case "linux", "windows", "macos":
		fmt.Fprintf(os.Stdout, "Destination binary path: %s\n", plan.TemplateDestination)
		args := module.TemplateBuildArgs("platform="+plan.TemplateSConsPlatform, "target=template_release")
		return withEngineBuildLock(engineBuildLockDir(buildEnv.EngineDir), func() error {
			if err := runTrackedEngineCommandWithEnv(buildEnv.EngineDir, commandEnv, sconsCommand, args...); err != nil {
				return err
			}
			return copyEngineAssetAtomically(filepath.Join(buildEnv.EngineDir, plan.TemplateSource), plan.TemplateDestination, nil)
		})
	case "ios", "android":
		if plan.Platform == "android" {
			if err := toolpkg.SetupJDK(); err != nil {
				return err
			}
			jdkExports, err := toolpkg.ResolveJDKShellExports()
			if err != nil {
				return fmt.Errorf("resolve JDK build environment: %w", err)
			}
			commandEnv = mergeStringMaps(commandEnv, jdkExports)
		}
		script := templateSConsBuildScript(sconsCommand, module, plan.TemplateSConsCommands)
		return withEngineBuildLock(engineBuildLockDir(buildEnv.EngineDir), func() error {
			return buildMobileTemplate(buildEnv, commandEnv, script, plan)
		})
	case "web":
		if err := toolpkg.SetupEMSDK(); err != nil {
			return err
		}
		emsdkExports, err := toolpkg.ResolveEMSDKShellExports()
		if err != nil {
			return fmt.Errorf("resolve Emscripten build environment: %w", err)
		}
		commandEnv = mergeStringMaps(commandEnv, emsdkExports)
		webArgs := []string{"platform=web", "target=template_release", "threads=no"}
		if plan.WebLinkOptimize != nil {
			webArgs = append(webArgs, fmt.Sprintf("web_link_optimize=%t", *plan.WebLinkOptimize))
		}
		webArgs = module.TemplateBuildArgs(webArgs...)
		fmt.Fprintf(os.Stdout, "scons %s\n", shellJoin(webArgs))
		return withEngineBuildLock(engineBuildLockDir(buildEnv.EngineDir), func() error {
			if err := runTrackedEngineCommandWithEnv(buildEnv.EngineDir, commandEnv, sconsCommand, webArgs...); err != nil {
				return err
			}
			srcZip := filepath.Join(buildEnv.EngineDir, "bin", "godot.web.template_release.wasm32.nothreads.zip")
			if err := waitForNonEmptyFile(srcZip, 5*time.Second); err != nil {
				return err
			}
			return copyEngineAssetAtomically(srcZip, plan.WebCachedTemplateZip, nil)
		})
	default:
		return fmt.Errorf("unknown platform: %s", plan.Platform)
	}
}

// Gradle and the final copies consume SCons outputs under the same engine lock.
func buildMobileTemplate(env buildEnvironment, commandEnv map[string]string, script string, plan BuildShellPlan) error {
	if err := runTrackedEngineCommandWithEnv(env.EngineDir, commandEnv, "bash", "-lc", script); err != nil {
		return err
	}
	bin := filepath.Join(env.EngineDir, "bin")
	if plan.Platform == "ios" {
		return copyEngineAssetAtomically(filepath.Join(bin, "godot_ios.zip"), filepath.Join(env.TemplateDir, "ios.zip"), nil)
	}
	if len(plan.TemplatePostCommands) > 0 {
		dir := filepath.Join(env.EngineDir, plan.TemplatePostDir)
		if err := runTrackedEngineCommandWithEnv(dir, commandEnv, "bash", "-lc", strings.Join(plan.TemplatePostCommands, " &&\n")); err != nil {
			return err
		}
	}
	if err := copyGlobMatches(filepath.Join(bin, "android*.apk"), env.TemplateDir); err != nil {
		return err
	}
	return copyEngineAssetAtomically(filepath.Join(bin, "android_source.zip"), filepath.Join(env.TemplateDir, "android_source.zip"), nil)
}

func templateSConsBuildScript(sconsCommand string, module shared.SPXModule, commands []string) string {
	lines := make([]string, 0, len(commands))
	for _, command := range commands {
		if strings.TrimSpace(command) == "" {
			continue
		}
		args := module.TemplateBuildArgs(strings.Fields(command)...)
		lines = append(lines, shellJoin(append([]string{sconsCommand}, args...)))
	}
	return strings.Join(lines, " &&\n")
}

func shellJoin(args []string) string {
	quoted := make([]string, len(args))
	for index, arg := range args {
		quoted[index] = shared.ShellQuote(arg)
	}
	return strings.Join(quoted, " ")
}

func engineBuildLockDir(engineDir string) string {
	return filepath.Join(engineDir, ".spx_build_lock")
}

func mergeStringMaps(base, extra map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(extra))
	maps.Copy(merged, base)
	maps.Copy(merged, extra)
	return merged
}

func copyGlobMatches(pattern, dstDir string) error {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return err
	}
	for _, match := range matches {
		if err := copyEngineAssetAtomically(match, filepath.Join(dstDir, filepath.Base(match)), nil); err != nil {
			return err
		}
	}
	return nil
}

func runOptionalStreamingCommand(workdir, name string, args ...string) {
	_ = shared.RunStreamingCommand(workdir, name, args...)
}

func waitForNonEmptyFile(path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() && info.Size() > 0 {
			return nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("waiting for %s: %w", path, err)
			}
			return fmt.Errorf("waiting for %s: file is still empty", path)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
