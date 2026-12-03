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
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/goplus/spx/v4/cmd/spx/internal/util"
	"github.com/goplus/spx/v4/internal/runtimebundle"
)

// A value receiver keeps staging paths private to this export.
func (cmd CmdTool) exportWebMode(mode string) error {
	final := cmd.WebDir
	parent := filepath.Dir(final)
	for _, dir := range []string{cmd.ProjectDir, parent} {
		if err := ensureWebDirectory(dir); err != nil {
			return fmt.Errorf("failed to create web export directory: %w", err)
		}
	}
	logInfof("Exporting web assets to %s", final)
	stage, err := os.MkdirTemp(parent, ".web-export-*")
	if err != nil {
		return err
	}
	// Leave a previous publication available if the filesystem rejects rollback.
	defer os.Remove(stage)
	work := filepath.Join(stage, "new")
	defer os.RemoveAll(work)
	cmd.WebDir = filepath.Join(work, "web")

	template := filepath.Join(work, "template")
	if err := util.CopyDir(cmd.ProjectFS, "template/project", template, true); err != nil {
		return fmt.Errorf("prepare web project template: %w", err)
	}
	if err := cmd.buildWebBundle(mode); err != nil {
		return err
	}
	// Serialize only publication so concurrent exports can prepare independently.
	// A private lock directory also works in projects with shared Windows ACLs.
	lease, err := (runtimebundle.CrossProcessLockProvider{}).AcquireExclusive(context.Background(),
		filepath.Join(parent, ".spx-web-locks", "publish"))
	if err != nil {
		return fmt.Errorf("lock web export: %w", err)
	}
	defer lease.Close()

	if err := installWebProjectTemplate(template, cmd.ProjectDir); err != nil {
		return fmt.Errorf("install web project template: %w", err)
	}
	return publishWebDirectory(cmd.WebDir, final, filepath.Join(stage, "previous"))
}

// Fill missing scaffold files without overwriting another target's project settings.
// The server script is owned by the CLI and follows the version of the exported runtime.
func installWebProjectTemplate(template, project string) error {
	root, err := os.OpenRoot(project)
	if err != nil {
		return err
	}
	defer root.Close()
	source, err := filepath.Rel(project, template)
	if err != nil {
		return err
	}
	return fs.WalkDir(os.DirFS(template), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		path := filepath.FromSlash(name)
		info, err := root.Lstat(path)
		if err == nil {
			if entry.IsDir() != info.IsDir() {
				return fmt.Errorf("template path conflicts with existing project entry %q", path)
			}
			if name != ".godot/gdspx_web_server.py" {
				return nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// One rename installs a missing file or its entire subtree.
		if err := root.Rename(filepath.Join(source, path), path); err != nil {
			return err
		}
		if entry.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
}

func ensureWebDirectory(dir string) error {
	if err := os.Mkdir(dir, 0o755); !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected a directory at %q", dir)
	}
	return nil
}

func publishWebDirectory(staged, final, previous string) error {
	info, err := os.Lstat(final)
	if errors.Is(err, os.ErrNotExist) {
		return os.Rename(staged, final)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("web output %q is not a directory", final)
	}
	if err := exchangeWebDirectories(staged, final); !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	return replaceWebDirectoryWithBackup(staged, final, previous)
}

// Directory exchange is optional on some filesystems and unavailable on Windows.
func replaceWebDirectoryWithBackup(staged, final, previous string) error {
	if err := os.Rename(final, previous); err != nil {
		return fmt.Errorf("back up web export: %w", err)
	}
	if err := os.Rename(staged, final); err != nil {
		if restoreErr := os.Rename(previous, final); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("previous web export is at %s: %w", previous, restoreErr))
		}
		return err
	}
	if err := os.RemoveAll(previous); err != nil {
		logWarnf("Could not clean up previous web export at %s: %v", previous, err)
	}
	return nil
}
