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

package launchpack

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/goplus/spx/v4/internal/launchpack/assets"
	"github.com/goplus/spx/v4/internal/launchpack/projectarchive"
)

// collectProjectAllowlist checks the selected source paths and resources
// before the archive reads them.
func collectProjectAllowlist(cfg Config) ([]string, error) {
	if !slices.Contains(cfg.SourceFiles, cfg.ProjectFile) {
		return nil, fmt.Errorf("launchpack: project file %q is not in the source allowlist", cfg.ProjectFile)
	}
	projectFiles := make([]string, len(cfg.SourceFiles))
	for i, file := range cfg.SourceFiles {
		if filepath.Dir(file) != cfg.ProjectDir {
			return nil, fmt.Errorf("launchpack: project source %q is not at the project root", file)
		}
		if err := regularPath("project source", file, false); err != nil {
			return nil, err
		}
		projectFiles[i] = filepath.Base(file)
	}

	if err := assets.Validate(assets.Config{
		ProjectDir: cfg.ProjectDir,
		PackDir:    cfg.PackDir,
		PackIndex:  cfg.PackIndex,
	}); err != nil {
		return nil, fmt.Errorf("launchpack: validate typed project resources: %w", err)
	}
	return projectFiles, nil
}

// prepareProjectArchiveConfig combines the selected sources, metadata, and portable configuration.
func prepareProjectArchiveConfig(cfg Config) (projectarchive.Config, error) {
	files, err := collectProjectAllowlist(cfg)
	if err != nil {
		return projectarchive.Config{}, err
	}
	if err := cfg.PortableConfig.Verify(cfg.ProjectDir); err != nil {
		return projectarchive.Config{}, fmt.Errorf("launchpack: %w", err)
	}
	return projectarchive.Config{
		ProjectDir:    cfg.ProjectDir,
		ProjectFiles:  files,
		Metadata:      cfg.Metadata,
		IncludeConfig: cfg.PortableConfig.Present(),
		ConfigBytes:   cfg.PortableConfig.Bytes(),
		PackDir:       cfg.PackDir,
		Output:        cfg.Output,
	}, nil
}
