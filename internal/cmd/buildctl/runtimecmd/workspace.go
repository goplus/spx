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

package runtimecmd

import (
	"os"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

const (
	runtimeIndexJSON            = `{"map":{"width":480,"height":360}}`
	runtimeWorkspaceProjectName = "spx-runtime"
)

// runExport owns the temporary SPX project until publish has consumed its output.
func runExport(runner shared.ScriptRunner, command string, publish func(buildDir, binDir string) error, flags ...string) error {
	root := runner.RepoRootDir()
	binDir, err := shared.ResolveBinDir(root)
	if err != nil {
		return err
	}
	tempDir := filepath.Join(root, ".tmp")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		return err
	}
	workspace, err := os.MkdirTemp(tempDir, "runtime-workspace-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workspace)

	project := filepath.Join(workspace, runtimeWorkspaceProjectName)
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return err
	}
	if err := writeRuntimeProject(project); err != nil {
		return err
	}
	args := []string{"run", "./cmd/spx", command, "--path", project}
	if err := runner.RunCommand(root, "go", append(args, flags...)...); err != nil {
		return err
	}
	return publish(filepath.Join(project, "project", ".builds"), binDir)
}

func writeRuntimeProject(project string) error {
	assets := filepath.Join(project, "assets")
	if err := os.MkdirAll(assets, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(assets, "index.json"), []byte(runtimeIndexJSON), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(project, "main.spx"), nil, 0o644)
}
