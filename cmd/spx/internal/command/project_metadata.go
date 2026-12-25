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
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goplus/mod/modfile"
	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/spxproject"
)

// projectMetadata records the selected framework and its original declaration.
type projectMetadata struct {
	metadataFile  string
	metadataBytes []byte
	classes       spxproject.Classes
}

// loadProjectMetadata selects the framework that owns both .spx and its entry extension.
func loadProjectMetadata(dir string) (projectMetadata, error) {
	metadataPath, data, err := readProjectMetadata(dir)
	if err != nil {
		return projectMetadata{}, err
	}
	classes, err := spxproject.Parse(metadataPath, data)
	if err != nil {
		return projectMetadata{}, fmt.Errorf("parse project metadata %q: %w", metadataPath, err)
	}
	// A later project can claim the entry extension while leaving .spx as a work class.
	project := classes[".spx"]
	if project == nil || classes[project.Ext] != project {
		return projectMetadata{}, fmt.Errorf("project metadata %q has no .spx project", metadataPath)
	}
	return projectMetadata{
		metadataFile:  metadataPath,
		metadataBytes: data,
		classes:       classes,
	}, nil
}

// readProjectMetadata reads the preferred metadata file from dir.
func readProjectMetadata(dir string) (string, []byte, error) {
	reader := fileutil.StableReader{AllowMissing: true}
	for _, name := range []string{"gox.mod", "gop.mod"} {
		path := filepath.Join(dir, name)
		data, info, err := reader.Read(path)
		if err == fileutil.ErrNotRegular {
			return "", nil, fmt.Errorf("project metadata %q is not a regular non-symlink file", path)
		}
		if err != nil {
			return "", nil, fmt.Errorf("read project metadata %q: %w", path, err)
		}
		if info != nil {
			return path, data, nil
		}
	}
	return "", nil, fmt.Errorf("no gox.mod or gop.mod in %q", dir)
}

// findProjectFile identifies the single entry file in the game directory.
func (m projectMetadata) findProjectFile(dir string, entries []os.DirEntry) (string, error) {
	project := m.classes[".spx"]
	var entry string
	for _, file := range entries {
		if !file.Type().IsRegular() {
			continue
		}
		name := file.Name()
		// XGo skips files starting with an underscore before compiling a directory.
		if strings.HasPrefix(name, "_") || modfile.ClassExt(name) != project.Ext || !project.IsProj(project.Ext, name) {
			continue
		}
		if entry != "" {
			return "", fmt.Errorf("multiple project files in %q: %q and %q", dir, entry, name)
		}
		entry = name
	}
	// IsProj does not enforce a literal entry name when project and work
	// classes use different extensions.
	if entry == "" || (project.FullExt == "main"+project.Ext && entry != project.FullExt) {
		return "", fmt.Errorf("no project file matching %q in %q", project.FullExt, dir)
	}
	return filepath.Join(dir, entry), nil
}
