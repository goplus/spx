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

// Package spxlink selects registered installations for the spx command.
package spxlink

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
)

// A file per worktree lets simultaneous registrations proceed independently.
type Registry struct{ dir string }

func Open() (Registry, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return Registry{}, err
	}
	return Registry{filepath.Join(dir, "spx", "links")}, nil
}

func (r Registry) entry(root string) string {
	if runtime.GOOS == "windows" {
		root = strings.ToLower(root)
	}
	return filepath.Join(r.dir, fmt.Sprintf("%x", sha256.Sum256([]byte(root))))
}

func writePath(name, value string) error {
	return fileutil.WriteFileAtomic(name, func(f *os.File) error {
		_, err := f.WriteString(value)
		return err
	}, nil)
}

func (r Registry) Register(root, bin string) error {
	root, err := fileutil.CanonicalPath(root)
	if err != nil {
		return err
	}
	bin, err = fileutil.CanonicalPath(bin)
	if err != nil {
		return err
	}
	if _, err := Executable(bin); err != nil {
		return err
	}
	entry := r.entry(root)
	if current, err := os.ReadFile(entry); err != nil || string(current) != bin {
		if err := writePath(entry, bin); err != nil {
			return err
		}
	}
	// The first worktree becomes the default. Linking another never changes it.
	if _, err := os.Lstat(r.defaultPath()); err == nil {
		return nil
	}
	file, err := os.CreateTemp(r.dir, ".default-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(root)
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	// Publish only if no concurrent install or spx use won first.
	if err := os.Link(file.Name(), r.defaultPath()); !errors.Is(err, os.ErrExist) {
		return err
	}
	return nil
}

func (r Registry) defaultPath() string { return filepath.Join(r.dir, "default") }

func (r Registry) Use(root string) error {
	if root == "" {
		return errors.New("run spx use in a registered SPX checkout")
	}
	if _, err := r.lookup(root); err != nil {
		return err
	}
	return writePath(r.defaultPath(), root)
}

func (r Registry) lookup(root string) (string, error) {
	data, err := os.ReadFile(r.entry(root))
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("unregistered SPX checkout %q; run make install there", root)
	}
	if err != nil {
		return "", err
	}
	bin := string(data)
	canonical, err := filepath.EvalSymlinks(bin)
	if err != nil || canonical != bin {
		return "", fmt.Errorf("SPX directory %q has moved; run make install in its checkout", bin)
	}
	return Executable(bin)
}

// IsLinkedOverride reports whether this checkout registered the running CLI's
// custom installation. An unlinked or moved installation grants no override.
func IsLinkedOverride(root, bin string) bool {
	if root == "" || bin == "" || bin == spxpath.WorktreeBin(root) {
		return false
	}
	registry, err := Open()
	if err != nil {
		return false
	}
	cli, err := registry.lookup(root)
	return err == nil && filepath.Dir(cli) == bin
}

// Resolve prefers a target project's checkout over the calling directory.
// Unknown projects never grant permission to execute a binary found in them.
func (r Registry) Resolve(project, cwd, override string) (string, error) {
	if override != "" {
		return Executable(override)
	}
	root := spxpath.CheckoutRoot(project)
	if root == "" {
		root = spxpath.CheckoutRoot(cwd)
	}
	if root == "" {
		data, err := os.ReadFile(r.defaultPath())
		if errors.Is(err, os.ErrNotExist) {
			return "", errors.New("no default SPX installation; run make install in an SPX checkout")
		}
		if err != nil {
			return "", err
		}
		root = string(data)
	}
	return r.lookup(root)
}

// Executable requires a concrete CLI and never searches PATH.
func Executable(bin string) (string, error) {
	dir, err := spxpath.BinDir("", bin)
	if err != nil {
		return "", err
	}
	path := spxpath.Executable(dir, "spx")
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("SPX CLI unavailable (run make install): %w", err)
	}
	if !info.Mode().IsRegular() || runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
		return "", fmt.Errorf("expected a regular executable at %q", path)
	}
	return path, nil
}
