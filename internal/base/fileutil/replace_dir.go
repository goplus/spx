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

package fileutil

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
)

// ReplaceDir builds a complete directory beside dst before publishing it.
func ReplaceDir(dst string, populate func(dir string) error) error {
	stage, err := os.MkdirTemp(filepath.Dir(dst), ".spx-stage-*")
	if err != nil {
		return err
	}
	defer os.Remove(stage) // Retain the backup if rollback fails.
	next, previous := filepath.Join(stage, "next"), filepath.Join(stage, "previous")
	if err := os.Mkdir(next, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(next)
	if err := populate(next); err != nil {
		return err
	}
	return PublishDir(next, dst, previous)
}

// PublishDir installs a staged tree, swapping directories atomically where
// supported. The caller owns staged and must remove it after publication.
// previous must be a free path outside staged, reserved for fallback rollback.
func PublishDir(staged, dst, previous string) error {
	return publishDir(staged, dst, previous, exchangeDirs)
}

func publishDir(staged, final, previous string, exchange func(string, string) error) error {
	info, err := os.Lstat(final)
	if errors.Is(err, os.ErrNotExist) {
		return os.Rename(staged, final)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("destination %q is not a directory", final)
	}
	// Some filesystems reject the exchange flag. Sandboxes can also block
	// renameat2 with EPERM while permitting ordinary renames.
	err = exchange(staged, final)
	if !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.EPERM) {
		return err
	}

	if err := os.Rename(final, previous); err != nil {
		return fmt.Errorf("back up %q: %w", final, err)
	}
	if err := os.Rename(staged, final); err != nil {
		return restoreDir(previous, final, err)
	}
	if err := os.RemoveAll(previous); err != nil {
		log.Printf("Could not clean up previous directory at %s: %v", previous, err)
	}
	return nil
}

func restoreDir(previous, final string, publishErr error) error {
	if err := os.Rename(previous, final); err != nil {
		return errors.Join(publishErr, fmt.Errorf("previous directory is at %s: %w", previous, err))
	}
	return publishErr
}
