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
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/workflow"
	"github.com/goplus/spx/v4/internal/release"
)

func runInstall(args []string) error {
	var cfg workflow.InstallConfig
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	global := fs.Bool("global", false, "install a standalone CLI in Go's bin directory without registering this worktree")
	fs.StringVar(&cfg.Mode, "web", "", "include a Web runtime (normal, minigame or miniprogram)")
	fs.BoolVar(&cfg.Force, "force", false, "rebuild selected tools and re-export Web assets")
	if err := shared.ParseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if cfg.Mode != "" {
		if err := webmode.Validate(cfg.Mode); err != nil {
			return err
		}
	}
	root, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}
	runner := shared.CommandRunner{RepoRoot: root}
	if *global {
		return installGlobal(cfg, runner)
	}
	return installWorktree(cfg, runner)
}

func runSetup(args []string) error {
	cfg, err := parseSetupCommandArgs(args)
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
	return setupAssets(cfg, runner)
}

func parseSetupCommandArgs(args []string) (setupConfig, error) {
	if len(args) == 0 {
		printSetupCommandUsage()
		return setupConfig{}, shared.ErrUsage
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printSetupCommandUsage()
		return setupConfig{}, flag.ErrHelp
	}

	if args[0] == "preview" {
		if err := shared.ParseNoArgs("setup preview", args[1:], os.Stderr); err != nil {
			return setupConfig{}, err
		}
		return setupConfig{target: "preview", mode: webmode.Normal}, nil
	}
	cfg := setupConfig{target: args[0]}
	fs := flag.NewFlagSet("setup "+cfg.target, flag.ContinueOnError)
	fs.StringVar(&cfg.mode, "mode", "", "Web mode: normal, minigame, or miniprogram")
	fs.StringVar(&cfg.assetDir, "asset-dir", "", "Read engine assets from a local workflow artifact directory")
	fs.BoolVar(&cfg.publishedRuntime, "published-runtime", false, "Install the locked runtime pack from its published release")
	fs.BoolVar(&cfg.exportBundle, "export-bundle", false, "Export the Web bundle after preparing Web assets")
	fs.Usage = printSetupCommandUsage
	if err := shared.ParseFlags(fs, args[1:]); err != nil {
		return setupConfig{}, err
	}

	switch cfg.target {
	case "host":
		if cfg.mode != "" {
			return setupConfig{}, errors.New("--mode is only supported by setup web and setup full")
		}
	case "web", "full":
		cfg.mode = cmp.Or(cfg.mode, webmode.Normal)
		if err := webmode.Validate(cfg.mode); err != nil {
			return setupConfig{}, err
		}
	default:
		fs.Usage()
		return setupConfig{}, fmt.Errorf("unsupported setup target: %s", cfg.target)
	}
	if cfg.publishedRuntime && cfg.assetDir != "" {
		return setupConfig{}, errors.New("--published-runtime cannot be combined with --asset-dir")
	}
	if cfg.target == "web" && cfg.publishedRuntime {
		return setupConfig{}, errors.New("--published-runtime is only supported by setup host and setup full")
	}
	if cfg.exportBundle && cfg.target != "web" {
		return setupConfig{}, errors.New("--export-bundle is only supported by setup web")
	}
	return cfg, nil
}

func printSetupCommandUsage() {
	fmt.Fprintln(os.Stderr, "Usage: buildctl setup <host|web|full> [--mode normal|minigame|miniprogram] [--asset-dir path] [--published-runtime]")
	fmt.Fprintln(os.Stderr, "       buildctl setup preview")
	fmt.Fprintln(os.Stderr, "       buildctl setup web [--mode normal|minigame|miniprogram] [--asset-dir path] --export-bundle")
}

func runBuild(args []string) error {
	cfg, err := parseBuildCommandArgs(args)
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
	return workflow.Build(cfg, runner)
}

func parseBuildCommandArgs(args []string) (workflow.BuildConfig, error) {
	if len(args) == 0 {
		printBuildCommandUsage()
		return workflow.BuildConfig{}, shared.ErrUsage
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printBuildCommandUsage()
		return workflow.BuildConfig{}, flag.ErrHelp
	}

	cfg := workflow.BuildConfig{Target: args[0]}
	fs := flag.NewFlagSet("build "+cfg.Target, flag.ContinueOnError)
	fs.StringVar(&cfg.Mode, "mode", "", "Web mode: normal, minigame, or miniprogram")
	fs.BoolVar(&cfg.Force, "force", false, "run all dev build steps")
	webLinkOptimize := fs.Bool("web-link-optimize", true, "override the module profile's Web link optimization (true for release optimization)")
	fs.Usage = printBuildCommandUsage
	if err := shared.ParseFlags(fs, args[1:]); err != nil {
		return workflow.BuildConfig{}, err
	}

	fs.Visit(func(f *flag.Flag) {
		if f.Name == "web-link-optimize" {
			cfg.WebLinkOptimize = webLinkOptimize
		}
	})
	return workflow.NormalizeBuildConfig(cfg)
}

func printBuildCommandUsage() {
	fmt.Fprintln(os.Stderr, "Usage: buildctl build <dev|editor|desktop|web|android|ios> [--mode normal|minigame|miniprogram] [--web-link-optimize] [--force]")
}

func runDoctor(args []string) error {
	if err := shared.ParseNoArgs("doctor", args, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}

	repoRoot, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}
	return inspectBuildConfiguration(repoRoot, os.Stdout)
}

func inspectBuildConfiguration(repoRoot string, output io.Writer) error {
	lock := release.DefaultRuntimeLock()
	lockPath := filepath.Join(repoRoot, "internal", "release", "runtime.lock.json")
	worktreeLock, err := release.LoadRuntimeLock(lockPath)
	if err != nil {
		return err
	}
	embeddedDigest, err := lock.SHA256()
	if err != nil {
		return err
	}
	worktreeDigest, err := worktreeLock.SHA256()
	if err != nil {
		return err
	}
	if embeddedDigest != worktreeDigest {
		return fmt.Errorf("buildctl embeds runtime lock %s, but %s has %s; rebuild buildctl", embeddedDigest, lockPath, worktreeDigest)
	}

	env, err := shared.ResolveBuildEnvironment(repoRoot, "")
	if err != nil {
		return err
	}

	module, err := shared.LoadSPXModule(env.SPXModuleSrc)
	if err != nil {
		return err
	}

	engineStatus := "missing; the next engine build will prepare it"
	if shared.DirExists(env.EngineDir) {
		headOutput, err := shared.RunCommandOutput("git", "-C", env.EngineDir, "rev-parse", "HEAD")
		if err != nil {
			return fmt.Errorf("inspect Godot source %s: %w", env.EngineDir, err)
		}
		head := strings.TrimSpace(string(headOutput))
		if head != env.GodotCommit {
			return fmt.Errorf("existing Godot source %s is at %s, but runtime.lock.json requires %s", env.EngineDir, head, env.GodotCommit)
		}
		engineStatus = "pinned commit ready"
	}

	fmt.Fprintf(output, "Repository: %s\n", env.RepoRoot)
	fmt.Fprintf(output, "SPX bin: %s\n", env.BinDir)
	fmt.Fprintf(output, "Host: %s/%s\n", env.Platform, env.Arch)
	fmt.Fprintf(output, "Runtime: %s (Godot %s)\n", env.Version, env.EngineVersion)
	fmt.Fprintf(output, "Runtime lock: %s (%s)\n", lockPath, embeddedDigest)
	fmt.Fprintf(output, "Godot source: %s (%s)\n", env.EngineDir, engineStatus)
	fmt.Fprintf(output, "SPX module: %s\n", module.Source())
	fmt.Fprintf(output, "SCons profile: %s (valid)\n", filepath.Join(module.Source(), shared.SConsProfileFilename))
	fmt.Fprintf(output, "Toolchain: go=%s xgo=%s scons=%s emsdk=%s android_ndk=%s jdk=%s\n",
		lock.Toolchain.Go,
		lock.Toolchain.XGo,
		lock.Toolchain.SCons,
		lock.Toolchain.EMSDK,
		lock.Toolchain.AndroidNDK,
		lock.Toolchain.JDK,
	)
	fmt.Fprintln(output, "Configuration: OK")
	if cli, err := spxlink.Executable(env.BinDir); err != nil {
		fmt.Fprintf(output, "CLI: %v\n", err)
	} else {
		fmt.Fprintf(output, "CLI: %s (run spx doctor to check runtime files)\n", cli)
	}
	return nil
}
