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
	"cmp"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/goplus/spx/v4/cmd/spx/internal/util"
)

func (cmd *CmdTool) buildWasm() error {
	if err := cmd.generateGo(); err != nil {
		return err
	}
	if err := os.MkdirAll(cmd.WebDir, 0o755); err != nil {
		return fmt.Errorf("failed to create web build directory: %w", err)
	}
	output := filepath.Join(cmd.WebDir, "ispx.wasm")
	logDebugf("Building WebAssembly binary: %s", output)
	opts := util.CommandOptions{Dir: cmd.GoDir, Env: []string{"GOOS=js", "GOARCH=wasm"}}
	args := cmd.Args.WithBuildTags("build")
	if err := util.ExecCommand(opts, "go", append(args, "-o", output)...); err != nil {
		return fmt.Errorf("webassembly build failed: %w", err)
	}
	return nil
}

func (cmd *CmdTool) buildTinyGo() error {
	if err := cmd.generateGo(); err != nil {
		return err
	}

	target := cmd.Args.Target
	if target == "" || target == "esp32" {
		target = "esp32-coreboard-v2"
	}

	tinyGoBuildDir := filepath.Join(cmd.ProjectDir, ".builds", "tinygo")
	if err := os.MkdirAll(tinyGoBuildDir, 0o755); err != nil {
		return fmt.Errorf("failed to create TinyGo build directory: %w", err)
	}
	outputPath := filepath.Join(tinyGoBuildDir, "golib.o")

	args := cmd.Args.WithBuildTags(
		"build",
		"-o", outputPath,
		"-target="+target,
		"-no-debug",
		"-opt=2",
		"-gc=leaking",
		"-scheduler=none",
	)
	args = append(args, ".")

	envVars := []string{"GODEBUG=gotypesalias=0"}
	logInfof("Building TinyGo static library for target: %s", target)
	if err := util.ExecCommand(util.CommandOptions{Dir: cmd.GoDir, Env: envVars}, "tinygo", args...); err != nil {
		return fmt.Errorf("tinygo build failed: %w", err)
	}

	logInfof("Built TinyGo static library: %s", outputPath)
	return nil
}

func (cmd *CmdTool) buildSharedLibrary() error {
	cmd.LibPath = ""
	cmd.hideIOSFiles()
	goos := cmp.Or(os.Getenv("GOOS"), runtime.GOOS)
	archs, err := targetArchitectures(goos, runtime.GOARCH, cmd.Args.Arch)
	if err != nil {
		return err
	}
	if err := cmd.generateGo(); err != nil {
		return err
	}

	var hostLibrary string
	args := cmd.Args.WithBuildTags("build", "-buildmode=c-shared")
	for _, arch := range archs {
		output := filepath.Join(cmd.ProjectDir, "lib", libraryFileName(engineName, goos, arch))
		opts := util.CommandOptions{Dir: cmd.GoDir, Env: []string{"CGO_ENABLED=1", "GOARCH=" + arch}}
		logDebugf("Building shared library for %s: %s", arch, output)
		if err := util.ExecCommand(opts, "go", append(args, "-o", output)...); err != nil {
			return fmt.Errorf("go shared-library build for %s failed: %w", arch, err)
		}
		if arch == runtime.GOARCH {
			hostLibrary = output
		}
	}
	if hostLibrary == "" {
		return fmt.Errorf("no shared library built for host architecture %s", runtime.GOARCH)
	}
	cmd.LibPath = hostLibrary
	return nil
}

// generateGo moves the XGo output into the generated project before the final tidy.
func (cmd *CmdTool) generateGo() error {
	args := cmd.Args.WithBuildTags("go")
	if err := util.ExecCommand(util.CommandOptions{Dir: cmd.TargetDir}, "xgo", args...); err != nil {
		return fmt.Errorf("code generation failed using xgo CLI: %w", err)
	}
	if err := os.MkdirAll(cmd.GoDir, 0o755); err != nil {
		return fmt.Errorf("create Go source directory: %w", err)
	}
	src := filepath.Join(cmd.TargetDir, "xgo_autogen.go")
	dst := filepath.Join(cmd.GoDir, "main.go")
	if err := os.Rename(src, dst); err != nil {
		return fmt.Errorf("move generated Go source: %w", err)
	}
	if cmd.spxRoot() != "" {
		return nil
	}
	if err := cmd.tidyGoMod(); err != nil {
		return fmt.Errorf("go mod tidy failed: %w", err)
	}
	return nil
}

// hideIOSFiles renames ios* files to .txt files.
func (cmd *CmdTool) hideIOSFiles() {
	files, err := os.ReadDir(cmd.GoDir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		logWarnf("Failed to read iOS source directory %s: %v", cmd.GoDir, err)
		return
	}

	for _, file := range files {
		name := file.Name()
		if !strings.HasPrefix(name, "ios") || strings.HasSuffix(name, ".txt") {
			continue
		}
		source := filepath.Join(cmd.GoDir, name)
		if err := os.Rename(source, source+".txt"); err != nil {
			logWarnf("Failed to rename %s to %s: %v", source, source+".txt", err)
		}
	}
}

func targetArchitectures(goos, hostArch, requestedArch string) ([]string, error) {
	if goos == "darwin" {
		return []string{"amd64", "arm64"}, nil
	}

	if requestedArch == "" {
		return []string{hostArch}, nil
	}

	var validArchs []string
	switch goos {
	case "windows":
		validArchs = []string{"amd64", "386"}
	case "linux":
		validArchs = []string{"amd64", "arm", "arm64", "386"}
	default:
		validArchs = []string{hostArch}
	}

	if requestedArch == "all" {
		return validArchs, nil
	}

	if slices.Contains(validArchs, requestedArch) {
		return []string{requestedArch}, nil
	}

	return nil, fmt.Errorf("invalid arch %s. Valid archs for %s: %s",
		requestedArch, goos, strings.Join(validArchs, ","))
}
