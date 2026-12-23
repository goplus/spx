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
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/goplus/spx/v4/cmd/spx/internal/util"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/webserver"
)

const (
	engineName                  = "gdspx"
	projectImportTimeoutEnvVar  = "SPX_GODOT_IMPORT_TIMEOUT"
	defaultProjectImportTimeout = 10 * time.Minute
)

var projectNameReplacer = strings.NewReplacer("_", "", " ", "", "\"", "", "\n", "", "\r", "")

func (cmd *CmdTool) prepareBuild(templateDir string) error {
	if arch := cmp.Or(os.Getenv("GOARCH"), runtime.GOARCH); arch != "amd64" && arch != "arm64" {
		return fmt.Errorf("unsupported GOARCH %q: SPX requires amd64 or arm64", arch)
	}
	if err := cmd.prepareEditor(); err != nil {
		return err
	}
	if err := os.MkdirAll(cmd.runtimeTempDir(), 0o755); err != nil {
		return fmt.Errorf("failed to create temp directory: %w", err)
	}
	cmd.GoDir = filepath.Join(cmd.ProjectDir, "go")
	cmd.RuntimePath = spxpath.Executable(cmd.BinDir, "gdspxrt"+cmd.Version)

	if err := util.CopyDir(cmd.ProjectFS, templateDir, cmd.ProjectDir, true); err != nil {
		return fmt.Errorf("prepare project files: %w", err)
	}
	if err := cmd.configureDesktopTemplate(runtime.GOOS, runtime.GOARCH); err != nil {
		return err
	}
	if err := cmd.prepareModule(); err != nil {
		return err
	}
	return cmd.updateProjectName()
}

// prepareModule makes SPX available to XGo before it generates the real imports.
func (cmd *CmdTool) prepareModule() (err error) {
	if cmd.spxRoot() != "" {
		return nil
	}
	if err := cmd.ensureGoMod(); err != nil {
		return fmt.Errorf("prepare project module: %w", err)
	}

	// Go sees the generated project, but the game packer skips it. Leave any
	// existing xgo_autogen.go alone until XGo actually generates a new one.
	stub, err := os.CreateTemp(cmd.ProjectDir, "spx_tidy_*.go")
	if err != nil {
		return fmt.Errorf("prepare temporary Go source: %w", err)
	}
	defer func() {
		if removeErr := os.Remove(stub.Name()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			err = errors.Join(err, fmt.Errorf("remove temporary Go source: %w", removeErr))
		}
	}()
	_, writeErr := fmt.Fprintf(stub, "package main\nimport _ %q\n", spxModulePath)
	if err := errors.Join(writeErr, stub.Close()); err != nil {
		return fmt.Errorf("write temporary Go source: %w", err)
	}
	if err := cmd.tidyGoMod(); err != nil {
		return fmt.Errorf("prepare module dependencies: %w", err)
	}
	return nil
}

// Clear removes generated project files.
func (cmd *CmdTool) Clear() error {
	for _, artifact := range []string{
		cmd.ProjectDir,
		cmd.runtimeTempDir(),
		filepath.Join(cmd.TargetDir, "go.sum"),
		filepath.Join(cmd.TargetDir, "xgo_autogen.go"),
	} {
		if err := os.RemoveAll(artifact); err != nil {
			return fmt.Errorf("failed to remove project directory: %w", err)
		}
	}
	return nil
}

// ClearBuild removes build artifacts while preserving the generated project.
func (cmd *CmdTool) ClearBuild() error {
	buildDir := filepath.Join(cmd.ProjectDir, ".builds")
	if err := os.RemoveAll(buildDir); err != nil {
		return fmt.Errorf("failed to remove build directory: %w", err)
	}
	return nil
}

// setupPaths resolves command paths and server options without changing cwd.
func (cmd *CmdTool) setupPaths(dstRelDir string) error {
	if err := cmd.resolveProjectPaths(cmd.Args.Path, dstRelDir); err != nil {
		return err
	}
	info, err := os.Stat(cmd.TargetDir)
	if err != nil {
		return fmt.Errorf("failed to inspect target directory: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("target path %q is not a directory", cmd.TargetDir)
	}

	cmd.ServerPort = cmd.Args.Port
	if addr := cmd.Args.ServerAddr; addr != "" {
		_, rawPort, err := net.SplitHostPort(addr)
		if err != nil {
			return fmt.Errorf("invalid server address format: %w", err)
		}
		cmd.ServerPort, err = webserver.ParsePort(rawPort)
		if err != nil {
			return err
		}
	}

	return nil
}

func (cmd *CmdTool) prepareEditor() error {
	cmd.EditorPath = spxpath.Executable(cmd.BinDir, engineName+cmd.Version)
	info, err := os.Stat(cmd.EditorPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		// A build can prepare Go sources without running the editor.
		return nil
	case err != nil:
		return fmt.Errorf("inspect SPX editor: %w", err)
	case !info.Mode().IsRegular():
		return fmt.Errorf("SPX editor %q is not a regular file", cmd.EditorPath)
	case info.Mode().Perm()&0o111 == 0:
		return os.Chmod(cmd.EditorPath, 0o755)
	}
	return nil
}

func (cmd *CmdTool) updateProjectName() error {
	projectName := projectNameReplacer.Replace(filepath.Base(cmd.TargetDir))

	engineFilePath := filepath.Join(cmd.ProjectDir, "project.godot")
	content, err := os.ReadFile(engineFilePath)
	if err != nil {
		return fmt.Errorf("failed to read project file: %w", err)
	}

	replacedContent := strings.ReplaceAll(
		string(content),
		`config/name="spx"`,
		fmt.Sprintf(`config/name="%s"`, projectName),
	)
	if err := os.WriteFile(engineFilePath, []byte(replacedContent), 0o644); err != nil {
		return fmt.Errorf("failed to write project file: %w", err)
	}
	return nil
}

// ensureGoMod creates the module scaffold only when go.mod is missing.
func (cmd *CmdTool) ensureGoMod() error {
	goModPath := filepath.Join(cmd.TargetDir, "go.mod")
	info, err := os.Stat(goModPath)
	if errors.Is(err, os.ErrNotExist) {
		return os.WriteFile(goModPath, []byte(cmd.GoModTemplate), 0o644)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("project module %q is not a regular file", goModPath)
	}
	return nil
}

func (cmd *CmdTool) tidyGoMod() error {
	return util.ExecCommand(util.CommandOptions{Dir: cmd.TargetDir}, "go", "mod", "tidy")
}

// Import in recovery mode to avoid loading project GDExtensions.
func (cmd *CmdTool) importAssets() error {
	logInfof("Importing project resources")
	ctx := context.Background()
	timeout := projectImportTimeout()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	args := []string{"--headless", "--path", cmd.ProjectDir, "--import", "--recovery-mode"}
	engine := exec.CommandContext(ctx, cmd.EditorPath, args...)
	engine.Dir = cmd.ProjectDir
	engine.Stdout, engine.Stderr = os.Stdout, os.Stderr
	if err := engine.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("godot import timed out after %s; override with %s: %w", timeout, projectImportTimeoutEnvVar, err)
		}
		return fmt.Errorf("godot import failed (cmd=%q dir=%q args=%q): %w", cmd.EditorPath, cmd.ProjectDir, args, err)
	}
	return nil
}

func projectImportTimeout() time.Duration {
	timeoutValue := strings.TrimSpace(os.Getenv(projectImportTimeoutEnvVar))
	if timeoutValue == "" {
		return defaultProjectImportTimeout
	}
	timeout, err := time.ParseDuration(timeoutValue)
	if err != nil || timeout < 0 {
		logWarnf("Invalid %s=%q, using default %s", projectImportTimeoutEnvVar, timeoutValue, defaultProjectImportTimeout)
		return defaultProjectImportTimeout
	}
	return timeout
}

// spxRoot returns the SPX checkout containing the source project, if any.
func (cmd *CmdTool) spxRoot() string {
	return spxpath.CheckoutRoot(cmd.TargetDir)
}
