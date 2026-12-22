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

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	toolpkg "github.com/goplus/spx/v4/internal/cmd/buildctl/tool"
)

func runEnv(args []string) error {
	if len(args) == 0 {
		printEnvUsage()
		return shared.ErrUsage
	}
	err := runEnvCommand(args[0], args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

func runEnvCommand(name string, args []string) error {
	var run func() error
	switch name {
	case "bin-dir":
		return runEnvBinDir(args)
	case "export-engine-build-shell":
		return runEnvExportEngineBuildShell(args)
	case "export-shell":
		return runEnvExportShell(args)
	case "ensure-engine-source":
		run = runEnvEnsureEngineSource
	case "export-emsdk-shell":
		run = runEnvExportEMSDKShell
	case "export-jdk-shell":
		run = runEnvExportJDKShell
	case "export-macos-vulkan-shell":
		run = runEnvExportMacOSVulkanShell
	case "help", "-h", "--help":
		printEnvUsage()
		return nil
	default:
		printEnvUsage()
		return fmt.Errorf("unknown env command %q", name)
	}
	if err := shared.ParseNoArgs("env "+name, args, os.Stderr); err != nil {
		return err
	}
	return run()
}

func printEnvUsage() {
	fmt.Fprintln(os.Stderr, "Usage: buildctl env <bin-dir|ensure-engine-source|export-emsdk-shell|export-engine-build-shell|export-jdk-shell|export-shell|export-macos-vulkan-shell> [options]")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Commands:")
	fmt.Fprintln(os.Stderr, "  bin-dir                   Print the SPX installation directory (--global for Go tools)")
	fmt.Fprintln(os.Stderr, "  ensure-engine-source      Clone the tagged Godot source tree when it is missing")
	fmt.Fprintln(os.Stderr, "  export-emsdk-shell        Print shell exports for the activated emsdk environment")
	fmt.Fprintln(os.Stderr, "  export-shell              Print shell export statements for shared build environment values")
	fmt.Fprintln(os.Stderr, "  export-engine-build-shell Print shell exports for engine build target/platform values")
	fmt.Fprintln(os.Stderr, "  export-jdk-shell          Print shell exports for the configured JDK environment")
	fmt.Fprintln(os.Stderr, "  export-macos-vulkan-shell Print shell exports for the detected macOS Vulkan SDK")
}

func runEnvBinDir(args []string) error {
	fs := flag.NewFlagSet("env bin-dir", flag.ContinueOnError)
	global := fs.Bool("global", false, "use Go's installation directory")
	if err := shared.ParseFlags(fs, args); err != nil {
		return err
	}
	resolve := shared.CurrentBinDir
	if *global {
		resolve = globalBinDir
	}
	dir, err := resolve()
	if err != nil {
		return err
	}
	fmt.Println(dir)
	return nil
}

func globalBinDir() (string, error) {
	data, err := exec.Command("go", "env", "-json", "GOBIN", "GOPATH").Output()
	if err != nil {
		return "", fmt.Errorf("resolve Go installation directory: %w", err)
	}
	var env struct{ GOBIN, GOPATH string }
	if err := json.Unmarshal(data, &env); err != nil {
		return "", err
	}
	dir := env.GOBIN
	if dir == "" {
		paths := filepath.SplitList(env.GOPATH)
		if len(paths) == 0 || paths[0] == "" {
			return "", errors.New("cannot install globally without GOBIN or GOPATH")
		}
		dir = filepath.Join(paths[0], "bin")
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("expected an absolute Go installation directory, got %q", dir)
	}
	return filepath.Clean(dir), nil
}

func runEnvExportEngineBuildShell(args []string) error {
	cfg, err := engine.ParseEnvExportEngineBuildShellArgs(args)
	if err != nil {
		return err
	}

	repoRoot, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}
	plan, err := engine.ResolveEngineBuildShellPlan(repoRoot, cfg)
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stdout, plan.ShellExports())
	return nil
}

func runEnvExportJDKShell() error {
	exports, err := toolpkg.ResolveJDKShellExports()
	if err != nil {
		return err
	}
	for _, key := range []string{"JAVA_HOME", "PATH"} {
		if value, ok := exports[key]; ok && value != "" {
			fmt.Fprintf(os.Stdout, "export %s=%s\n", key, shared.ShellQuote(value))
		}
	}
	return nil
}

func runEnvExportEMSDKShell() error {
	exports, err := toolpkg.ResolveEMSDKShellExports()
	if err != nil {
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(exports)) {
		fmt.Fprintf(os.Stdout, "export %s=%s\n", key, shared.ShellQuote(exports[key]))
	}
	return nil
}

func runEnvExportShell(args []string) error {
	fs := flag.NewFlagSet("env export-shell", flag.ContinueOnError)
	platform := fs.String("platform", "", "override detected platform: android, ios, web, linux, windows, or macos")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: buildctl env export-shell [--platform android|ios|web|linux|windows|macos]")
	}
	if err := shared.ParseFlags(fs, args); err != nil {
		return err
	}
	if err := shared.ValidateOptionalPlatform(*platform); err != nil {
		return err
	}
	repoRoot, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}
	env, err := shared.ResolveBuildEnvironment(repoRoot, *platform)
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stdout, env.ShellExports())
	return nil
}

func runEnvEnsureEngineSource() error {
	repoRoot, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}
	return shared.EnsureEngineSource(repoRoot, func(name string, args ...string) error {
		return shared.RunStreamingCommand("", name, args...)
	})
}

func runEnvExportMacOSVulkanShell() error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	sdkRoot, err := shared.ResolveMacOSVulkanSDKRoot(homeDir, os.Getenv("VULKAN_SDK"))
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stdout, shared.MacOSVulkanSDKShellExports(sdkRoot))
	return nil
}
