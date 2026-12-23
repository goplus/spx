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

package tool

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

type InstallConfig struct {
	Web            bool
	ReuseBridge    bool
	NoEmbedRuntime bool
}

func Run(args []string) error {
	if len(args) == 0 {
		printToolUsage()
		return shared.ErrUsage
	}

	name, args := args[0], args[1:]
	var run func() error
	switch name {
	case "install":
		return runToolInstall(args)
	case "setup-ndk":
		return runToolSetupNDK(args)
	case "help", "-h", "--help":
		printToolUsage()
		return nil
	case "clean-assets":
		run = cleanAssets
	case "setup-emsdk":
		run = SetupEMSDK
	case "setup-jdk":
		run = SetupJDK
	case "setup-scons":
		run = setupSCons
	default:
		printToolUsage()
		return fmt.Errorf("unknown tool command %q", name)
	}
	if err := shared.ParseNoArgs("tool "+name, args, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	return run()
}

func InstallTools(cfg InstallConfig, runner shared.ScriptRunner) error {
	var args []string
	if cfg.Web {
		args = append(args, "--web")
	}
	if cfg.ReuseBridge {
		args = append(args, "--reuse-bridge")
	}
	if cfg.NoEmbedRuntime {
		args = append(args, "--no-embed-runtime")
	}
	return runner.RunScript("cmd/spx/install.sh", args...)
}

func printToolUsage() {
	fmt.Fprintln(os.Stderr, `Usage: buildctl tool <clean-assets|install|setup-emsdk|setup-jdk|setup-ndk|setup-scons> [options]

Commands:
  clean-assets Remove installed SPX/Godot runtime assets from this worktree
  install     Build and install spx tooling with embedded runtime by default
  setup-emsdk Install or activate the pinned Emscripten SDK
  setup-jdk   Install or verify the runtime-lock JDK
  setup-ndk   Download and install Android NDK
  setup-scons Install the pinned SCons version`)
}

func cleanAssets() error {
	dir, err := shared.CurrentBinDir()
	if err != nil {
		return err
	}
	return cleanInstalledAssets(dir)
}

func runToolInstall(args []string) error {
	cfg, err := parseToolInstallArgs(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	repoRoot, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}

	runner := shared.CommandRunner{RepoRoot: repoRoot}
	return InstallTools(cfg, runner)
}

func parseToolInstallArgs(args []string) (InstallConfig, error) {
	cfg := InstallConfig{}

	fs := flag.NewFlagSet("tool install", flag.ContinueOnError)
	fs.BoolVar(&cfg.Web, "web", false, "build web tooling and install ispx web runtime")
	fs.BoolVar(&cfg.NoEmbedRuntime, "no-embed-runtime", false, "build spx without embedded desktop runtime assets")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: buildctl tool install [--web] [--no-embed-runtime]")
	}

	if err := shared.ParseFlags(fs, args); err != nil {
		return InstallConfig{}, err
	}
	return cfg, nil
}

func runToolSetupNDK(args []string) error {
	cfg, err := parseToolSetupNDKArgs(args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	return setupAndroidNDK(cfg)
}
