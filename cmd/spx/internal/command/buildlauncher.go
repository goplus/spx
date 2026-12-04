/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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
	"cmp"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/launchpack/projectarchive"
	"github.com/goplus/spx/v4/internal/portableconfig"
)

const spxModulePath = "github.com/goplus/spx/v4"

type launcherBuilder func(context.Context, launchpack.Config) (launchpack.Result, error)

// Only the resolved source checkout can opt into the CLI's registered location.
// Leave the environment captured for module graph verification unchanged.
func (s launcherSource) runtimeEnv(bin string) []string {
	if !s.sourceMode || os.Getenv("SPX_BIN") != "" || !spxlink.IsRegisteredOverride(s.root, bin) {
		return s.env
	}
	env := slices.DeleteFunc(slices.Clone(s.env), func(entry string) bool {
		return entry == "SPX_BIN=" || runtime.GOOS == "windows" && strings.EqualFold(entry, "SPX_BIN=")
	})
	return append(env, "SPX_BIN="+bin)
}

func (cmd *CmdTool) runBuildLauncher() error {
	// A launcher is a host executable; target, runtime, and multiplayer flags
	// have no meaning for this packaging-only command.
	if err := validateBuildLauncherArgs(cmd.Args); err != nil {
		return err
	}
	if flag.NArg() != 0 {
		return fmt.Errorf("buildlauncher: unexpected positional arguments: %q", flag.Args())
	}
	projectPath := cmp.Or(cmd.Args.Path, ".")
	projectDir, err := canonicalDirectory(projectPath)
	if err != nil {
		return fmt.Errorf("buildlauncher: project path: %w", err)
	}
	goCommand, err := resolveGoCommand()
	if err != nil {
		return fmt.Errorf("buildlauncher: Go command: %w", err)
	}
	project, source, err := resolveLauncherInputs(context.Background(), projectDir, goCommand)
	if err != nil {
		return err
	}
	moduleRoot := filepath.Dir(project.metadataFile)
	protected := launcherOutputProtection{
		Files: append([]string{
			filepath.Join(moduleRoot, "gox.mod"),
			filepath.Join(moduleRoot, "gop.mod"),
			filepath.Join(project.dir, ".config"),
		}, project.sourceFiles...),
	}
	protected.Files = append(protected.Files, source.protectedFiles...)
	if source.root != "" {
		protected.Roots = append(protected.Roots, filepath.Join(source.root, "cmd", "ispxnative"))
	}
	final, err := resolveLauncherOutput(launcherOutputInputs{
		ProjectDir: project.dir,
		Classes:    project.classes,
		PackDir:    project.packDir,
		Protection: protected,
	}, cmd.Args.Output)
	if err != nil {
		return err
	}
	stage, cleanup, err := stageLauncherOutput(final)
	if err != nil {
		return err
	}
	defer cleanup()

	snapshot, err := portableconfig.SnapshotPortableConfig(project.dir)
	if err != nil {
		return fmt.Errorf("buildlauncher: portable config: %w", err)
	}
	config := launchpack.Config{
		ProjectDir:  project.dir,
		ProjectFile: project.file,
		PackDir:     project.packDir,
		PackIndex:   project.packIndex,
		SourceFiles: project.sourceFiles,
		Metadata: &projectarchive.Metadata{
			Name: filepath.Base(project.metadataFile),
			Data: project.metadataBytes,
		},
		PortableConfig:    snapshot,
		RuntimeSourceRoot: source.root,
		Source: launchpack.SourceIdentity{
			SelectedPath:     spxModulePath,
			SelectedVersion:  source.selectedVersion,
			EffectivePath:    source.effectivePath,
			EffectiveVersion: source.effectiveVersion,
			Main:             source.main,
			SourceMode:       source.sourceMode,
		},
		GoCommand:     source.goCommand,
		WorkDir:       source.workDir,
		GoWork:        source.goWork,
		GraphFlags:    source.graphFlags,
		BuildFlags:    buildLauncherBuildFlags(cmd.Args),
		Output:        stage,
		BridgePackage: spxModulePath + "/cmd/ispxnative",
		VerifyGraph:   source.verifyGraph,
		IO: launchpack.IO{
			Stdin:  os.Stdin,
			Stdout: os.Stdout,
			Stderr: os.Stderr,
			Env:    source.runtimeEnv(cmd.BinDir),
		},
	}
	builder := cmd.launcherBuilder
	if builder == nil {
		builder = launchpack.BuildLauncher
	}
	if _, err := builder(context.Background(), config); err != nil {
		return fmt.Errorf("buildlauncher: %w", err)
	}
	if err := commitLauncherOutput(stage, final, protected); err != nil {
		return err
	}
	logInfof("Built launcher: %s", final)
	return nil
}

func validateBuildLauncherArgs(args ExtraArgs) error {
	for _, unsupported := range []struct {
		name  string
		value string
	}{
		{name: "serveraddr", value: args.ServerAddr},
		{name: "controller", value: args.ControllerName},
		{name: "arch", value: args.Arch},
		{name: "tags", value: args.Tags},
	} {
		if unsupported.value != "" {
			return fmt.Errorf("buildlauncher: -%s is not supported for the host-only launcher (got %q)", unsupported.name, unsupported.value)
		}
	}

	for _, unsupported := range []struct {
		name  string
		value bool
	}{
		{name: "servermode", value: args.ServerMode},
		{name: "headless", value: args.HeadlessMode},
		{name: "onlys", value: args.OnlyServer},
		{name: "onlyc", value: args.OnlyClient},
		{name: "nomap", value: args.NoMap},
		{name: "install", value: args.Install},
		{name: "debugweb", value: args.DebugWebService},
		{name: "fullscreen", value: args.FullScreen},
		{name: "movie", value: args.Movie},
	} {
		if unsupported.value {
			return fmt.Errorf("buildlauncher: -%s is not supported for the host-only launcher (got true)", unsupported.name)
		}
	}

	if target := cmp.Or(args.Target, "esp32"); target != "esp32" {
		return fmt.Errorf("buildlauncher: -target is not supported for the host-only launcher (got %q)", target)
	}
	if build := cmp.Or(args.Build, "normal"); build != "normal" {
		return fmt.Errorf("buildlauncher: -build is not supported for the host-only launcher (got %q)", build)
	}
	if mode := cmp.Or(args.Mode, "none"); mode != "none" {
		return fmt.Errorf("buildlauncher: -mode is not supported for the host-only launcher (got %q)", mode)
	}
	return nil
}

func buildLauncherBuildFlags(args ExtraArgs) []string {
	if args.Verbose {
		return []string{"-v=true"}
	}
	return nil
}
