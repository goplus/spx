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
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// launcherProject records the sources and metadata selected for one launcher.
type launcherProject struct {
	projectMetadata
	dir         string
	file        string
	sourceFiles []string
	packDir     string
	packIndex   string
}

// loadLauncherProject applies the module's class framework to the game directory.
func loadLauncherProject(moduleRoot, projectDir string) (launcherProject, error) {
	meta, err := loadProjectMetadata(moduleRoot)
	if err != nil {
		return launcherProject{}, fmt.Errorf("buildlauncher: %w", err)
	}
	pack := meta.classes[".spx"].Pack
	if pack == nil || pack.Directory == "" || pack.IndexFile == "" {
		return launcherProject{}, fmt.Errorf("buildlauncher: project metadata %q must declare 'pack <directory> <indexfile>'", meta.metadataFile)
	}
	p := launcherProject{
		projectMetadata: meta,
		dir:             projectDir,
		packDir:         pack.Directory,
		packIndex:       pack.IndexFile,
	}
	if err := p.loadSources(); err != nil {
		return launcherProject{}, err
	}
	return p, nil
}

// verifyMetadata checks the exact input used for the archive, including
// whether a new gox.mod has taken precedence over a legacy gop.mod.
func (p launcherProject) verifyMetadata() error {
	name, data, err := readProjectMetadata(filepath.Dir(p.metadataFile))
	if err != nil {
		return err
	}
	if name != p.metadataFile || !bytes.Equal(data, p.metadataBytes) {
		return fmt.Errorf("project metadata changed: %s", p.metadataFile)
	}
	return nil
}

// loadSources selects the entry point and records the same sources for output
// protection and packaging, even if new files appear during the build.
func (p *launcherProject) loadSources() error {
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return fmt.Errorf("buildlauncher: read project directory: %w", err)
	}
	for _, file := range entries {
		name := file.Name()
		if !p.classes.IsSource(name) {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return fmt.Errorf("buildlauncher: inspect project source %q: %w", name, err)
		}
		if file.Type()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("buildlauncher: project source %q is not a regular non-symlink file", name)
		}
		p.sourceFiles = append(p.sourceFiles, filepath.Join(p.dir, name))
	}
	p.file, err = p.findProjectFile(p.dir, entries)
	if err != nil {
		return fmt.Errorf("buildlauncher: %w", err)
	}
	return nil
}
