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

package memfs

import (
	"io"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
)

const (
	fileMode = fs.FileMode(0o444)
	dirMode  = fs.FileMode(0o444) | fs.ModeDir
)

// FS is a read-only filesystem backed by the caller's files.
type FS map[string][]byte

// file implements [fs.File].
type file struct {
	name    string
	content []byte
	offset  int64
}

// dir implements [fs.ReadDirFile].
type dir struct {
	fsys    FS
	name    string
	entries []fs.DirEntry
}

// fileInfo implements [fs.FileInfo].
type fileInfo struct {
	name string
	size int64
	mode fs.FileMode
}

// Open implements [fs.FS].
func (f FS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}

	// Check if it's a file.
	if content, ok := f[name]; ok {
		return &file{
			name:    name,
			content: content,
		}, nil
	}

	// Check if it's a directory.
	if f.hasDir(name) {
		return &dir{
			fsys: f,
			name: name,
		}, nil
	}

	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// ReadDir implements [fs.ReadDirFS].
func (f FS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}

	prefix := ""
	if name != "." {
		prefix = name + "/"
	}

	// Map entry names to whether they are directories (true = dir, false = file).
	// If an entry appears both as a file and a directory prefix, it's a directory.
	entries := make(map[string]bool)
	for p := range f {
		after, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		entryName, _, isDir := strings.Cut(after, "/")
		if entryName == "" {
			continue
		}
		entries[entryName] = isDir || entries[entryName]
	}

	// Check if the directory exists. The root directory always exists.
	if name != "." && len(entries) == 0 {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}

	des := make([]fs.DirEntry, 0, len(entries))
	for _, entryName := range slices.Sorted(maps.Keys(entries)) {
		mode, size := fileMode, int64(len(f[prefix+entryName]))
		if entries[entryName] {
			mode, size = dirMode, 0
		}
		des = append(des, fs.FileInfoToDirEntry(newFileInfo(entryName, size, mode)))
	}
	return des, nil
}

// Stat implements [fs.StatFS].
func (f FS) Stat(name string) (fs.FileInfo, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}

	// Check if it's a file.
	if content, ok := f[name]; ok {
		return newFileInfo(name, int64(len(content)), fileMode), nil
	}

	// Check if it's a directory.
	if f.hasDir(name) {
		return newFileInfo(name, 0, dirMode), nil
	}

	return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
}

// hasDir reports whether name exists as a directory.
func (f FS) hasDir(name string) bool {
	if name == "." {
		return true
	}
	prefix := name + "/"
	for p := range f {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// Stat implements [fs.File].
func (f *file) Stat() (fs.FileInfo, error) {
	return newFileInfo(f.name, int64(len(f.content)), fileMode), nil
}

// Read implements [fs.File].
func (f *file) Read(b []byte) (int, error) {
	if f.offset >= int64(len(f.content)) {
		return 0, io.EOF
	}

	n := copy(b, f.content[f.offset:])
	f.offset += int64(n)
	return n, nil
}

// Close implements [fs.File].
func (f *file) Close() error {
	return nil
}

// Stat implements [fs.File].
func (d *dir) Stat() (fs.FileInfo, error) {
	return newFileInfo(d.name, 0, dirMode), nil
}

// Read implements [fs.File].
func (d *dir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.name, Err: fs.ErrInvalid}
}

// Close implements [fs.File].
func (d *dir) Close() error {
	return nil
}

// ReadDir implements [fs.ReadDirFile].
func (d *dir) ReadDir(n int) ([]fs.DirEntry, error) {
	if d.entries == nil {
		entries, err := d.fsys.ReadDir(d.name)
		if err != nil {
			return nil, err
		}
		d.entries = entries
	}

	if n > 0 && len(d.entries) == 0 {
		return nil, io.EOF
	}
	if n <= 0 || n > len(d.entries) {
		n = len(d.entries)
	}
	entries := d.entries[:n]
	d.entries = d.entries[n:]
	return entries, nil
}

func newFileInfo(name string, size int64, mode fs.FileMode) *fileInfo {
	return &fileInfo{name: path.Base(name), size: size, mode: mode}
}

func (fi *fileInfo) Name() string { return fi.name }

func (fi *fileInfo) Size() int64 { return fi.size }

func (fi *fileInfo) Mode() fs.FileMode { return fi.mode }

func (fi *fileInfo) ModTime() time.Time { return time.Unix(0, 0) }

func (fi *fileInfo) IsDir() bool { return fi.mode.IsDir() }

func (fi *fileInfo) Sys() any { return nil }
