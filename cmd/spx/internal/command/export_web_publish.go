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
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/goplus/spx/v4/cmd/spx/internal/util"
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
		return fmt.Errorf("create web export stage: %w", err)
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

	// Keep private ACLs off the project volume. Fold the resolved output
	// path so case aliases share a lock during publication.
	key := sha256.Sum256([]byte(strings.ToLower(final)))
	lease, err := acquireProjectLock(context.Background(), fmt.Sprintf("web-%x", key))
	if err != nil {
		return fmt.Errorf("lock web export: %w", err)
	}
	defer lease.Close()

	if err := installWebProjectTemplate(template, cmd.ProjectDir); err != nil {
		return fmt.Errorf("install web project template: %w", err)
	}
	return publishWebDirectory(cmd.WebDir, final, filepath.Join(stage, "previous"), exchangeWebDirectories)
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
	if err == nil && !info.IsDir() {
		return fmt.Errorf("expected a directory at %q", dir)
	}
	return err
}

func publishWebDirectory(staged, final, previous string, exchange func(string, string) error) error {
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
	// Some filesystems reject the exchange flag. Sandboxes can also block
	// renameat2 with EPERM while permitting ordinary renames.
	err = exchange(staged, final)
	if !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.EPERM) {
		return err
	}

	if err := os.Rename(final, previous); err != nil {
		return fmt.Errorf("back up web export: %w", err)
	}
	if err := os.Rename(staged, final); err != nil {
		return restoreWebDirectory(previous, final, err)
	}
	if err := os.RemoveAll(previous); err != nil {
		logWarnf("Could not clean up previous web export at %s: %v", previous, err)
	}
	return nil
}

func restoreWebDirectory(previous, final string, publishErr error) error {
	if err := os.Rename(previous, final); err != nil {
		return errors.Join(publishErr, fmt.Errorf("previous web export is at %s: %w", previous, err))
	}
	return publishErr
}
