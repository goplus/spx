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
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
)

// Keep existing files open through commit and rollback. Updating their inodes
// preserves links, permissions and other metadata owned by the project.
type initFile struct {
	name, path   string
	contents     io.Reader
	file, backup *os.File
	original     os.FileInfo
	keepBackup   bool
}

func (f *initFile) prepare(target string, prepared ...initFile) error {
	f.path = filepath.Join(target, filepath.FromSlash(f.name))
	// Open an existing file through its original path. Only a dangling leaf
	// link needs resolving so the missing file can be created with O_EXCL.
	for hops := 0; ; hops++ {
		info, err := os.Stat(f.path)
		if err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%s does not resolve to a regular file", f.path)
			}
			return f.backupExisting(prepared)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		parent, _ := filepath.Split(f.path)
		link, err := os.Readlink(f.path)
		if errors.Is(err, os.ErrNotExist) {
			_, err = os.Stat(parent)
			return err
		}
		if err != nil {
			return err
		}
		if hops >= 40 {
			return fmt.Errorf("too many symlinks resolving %s", f.path)
		}
		// Keep every path component for the host OS to resolve, including
		// ".." after a directory link and a trailing directory separator.
		if filepath.VolumeName(link) == "" {
			if len(link) > 0 && os.IsPathSeparator(link[0]) {
				parent = filepath.VolumeName(f.path)
			}
			link = parent + link
		}
		f.path = link
	}
}

func (f *initFile) backupExisting(prepared []initFile) error {
	var err error
	f.file, err = os.OpenFile(f.path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	f.original, err = f.file.Stat()
	if err != nil {
		return err
	}
	for _, other := range prepared {
		if os.SameFile(f.original, other.original) {
			return fmt.Errorf("target file is also used by %s", other.name)
		}
	}
	f.backup, err = os.CreateTemp("", "spx-init-original-*")
	if err != nil {
		return err
	}
	if _, err := io.Copy(f.backup, f.file); err != nil {
		return err
	}
	return f.backup.Sync()
}

func (f *initFile) cleanup() {
	if f.file != nil {
		f.file.Close()
	}
	if f.backup != nil {
		f.backup.Close()
		if !f.keepBackup {
			os.Remove(f.backup.Name())
		}
	}
}

func publishInitFiles(files []initFile) error {
	for i := range files {
		f := &files[i]
		if err := f.publish(); err != nil {
			err = fmt.Errorf("failed to create %s: %w", f.name, err)
			// A failed write or truncate can have already changed the current file.
			for j := i; j >= 0; j-- {
				err = errors.Join(err, files[j].restore())
			}
			return err
		}
	}
	return nil
}

func (f *initFile) publish() error {
	if f.file == nil {
		var err error
		f.file, err = os.OpenFile(f.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
	}
	return writeInitContents(f.file, f.contents)
}

func writeInitContents(dst *os.File, source io.Reader) error {
	if _, err := dst.Seek(0, io.SeekStart); err != nil {
		return err
	}
	n, err := io.Copy(dst, source)
	if err != nil {
		return err
	}
	if err := dst.Truncate(n); err != nil {
		return err
	}
	return dst.Sync()
}

func (f *initFile) restore() error {
	if f.file == nil {
		return nil // Exclusive creation failed before this path was touched.
	}
	if f.backup != nil {
		snapshot := io.NewSectionReader(f.backup, 0, math.MaxInt64)
		err := writeInitContents(f.file, snapshot)
		f.keepBackup = err != nil
		if err != nil {
			return fmt.Errorf("restore %s from %s: %w", f.path, f.backup.Name(), err)
		}
		return nil
	}
	created, err := f.file.Stat()
	if err != nil {
		return err
	}
	closeErr := f.file.Close()
	f.file = nil
	return errors.Join(closeErr, removeInitPath(f.path, created))
}

// Remove only the entry init created. A failed init must leave a concurrent
// creator's replacement alone.
func removeInitPath(path string, created os.FileInfo) error {
	current, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(created, current) {
		return fmt.Errorf("cannot roll back %s: another entry has replaced it", path)
	}
	return os.Remove(path)
}
