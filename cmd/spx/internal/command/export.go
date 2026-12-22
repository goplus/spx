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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goplus/spx/v4/cmd/spx/internal/util"
)

const desktopExportName = "gdexport"

// ExportBuild runs a platform export with the current Godot project.
func (cmd *CmdTool) ExportBuild(platform string) error {
	logInfof("Starting export: platform=%s, project=%s", platform, cmd.ProjectDir)
	os.MkdirAll(filepath.Join(cmd.ProjectDir, ".builds", strings.ToLower(platform)), 0o755)
	execCmd := exec.Command(cmd.EditorPath, "--headless", "--quit", "--path", cmd.ProjectDir, "--export-debug", platform)
	err := execCmd.Run()
	if err != nil {
		logWarnf("Export failed for platform=%s: %v", platform, err)
	}
	return err
}

// Export exports the current project for the host desktop platform.
func (cmd *CmdTool) Export() error {
	targetDir := filepath.Join(cmd.ProjectDir, ".builds", "pc")
	targetPath, platformName, err := resolveDesktopExportTarget(runtime.GOOS, filepath.Join(targetDir, desktopExportName))
	if err != nil {
		return err
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return fmt.Errorf("failed to create export directory: %w", err)
	}
	return util.RunCommandInDir(cmd.ProjectDir, cmd.EditorPath, "--headless", "--quit", "--path", cmd.ProjectDir, "--export-debug", platformName, targetPath)
}

// setupResourceEnv prepares the resource template without generating a Go project.
func (cmd *CmdTool) setupResourceEnv(fsRelDir string) error {
	if err := cmd.prepareEditor(); err != nil {
		return err
	}
	if err := util.CopyDir(cmd.ProjectFS, fsRelDir, cmd.ProjectDir, true); err != nil {
		return fmt.Errorf("prepare resource template files: %w", err)
	}
	return cmd.updateProjectName()
}

// ExportPack exports the desktop runtime resources without loading project
// GDExtensions or requiring platform export templates.
func (cmd *CmdTool) ExportPack() error {
	return cmd.exportPack(runtime.GOOS, util.RunCommandInDir)
}

func (cmd *CmdTool) exportPack(goos string, run func(string, string, ...string) error) error {
	platformName, err := desktopExportPlatformName(goos)
	if err != nil {
		return err
	}

	targetDir := filepath.Join(cmd.ProjectDir, ".builds", "pc")
	targetPath := filepath.Join(targetDir, desktopExportName+".pck")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return fmt.Errorf("failed to create export directory: %w", err)
	}
	return run(cmd.ProjectDir, cmd.EditorPath, "--headless", "--quit", "--recovery-mode", "--path", cmd.ProjectDir, "--export-pack", platformName, targetPath)
}
