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

package workflow

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

func engineInputs(root string) (string, error) {
	env, err := shared.ResolveBuildEnvironment(root, "")
	if err != nil {
		return "", err
	}
	if _, err := shared.LoadSPXModule(env.SPXModuleSrc); err != nil {
		return "", err
	}
	if err := shared.EnsureEngineSource(root, func(name string, args ...string) error {
		return shared.RunStreamingCommand("", name, args...)
	}); err != nil {
		return "", err
	}
	edits, err := godotChanges(env.EngineDir)
	if err != nil {
		return "", err
	}
	recipes := sources(root, "internal/release/runtime.lock.json",
		"internal/cmd/buildctl/engine/build*.go", "internal/cmd/buildctl/shared/scons_profile.go",
		"internal/cmd/buildctl/shared/spx_module.go", "internal/cmd/buildctl/shared/build_env.go")
	flags := buildFlags("CC", "CXX", "SDKROOT", "SCONSFLAGS")
	return hashModuleTree(fmt.Sprint(env, flags), env.SPXModuleSrc, append(edits, recipes...))
}

// The Godot HEAD is pinned and validated by EnsureEngineSource. Only local
// edits need hashing, including staged and untracked files in a shared checkout.
func godotChanges(dir string) ([]string, error) {
	// Concurrent builds in a shared checkout create the lock and editor database.
	cmd := exec.Command("git", "--no-optional-locks", "-C", dir, "status", "--porcelain=v1",
		"--no-renames", "-z", "--untracked-files=all",
		"--", ".", ":(exclude).spx_build_lock", ":(exclude)compile_commands.json")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("inspect Godot changes: %w", err)
	}
	// SConstruct always reads custom.py, which Godot ignores in Git.
	files := []string{filepath.Join(dir, "custom.py")}
	for record := range bytes.SplitSeq(out, []byte{0}) {
		if len(record) > 3 {
			files = append(files, filepath.Join(dir, string(record[3:])))
		}
	}
	// Git groups tracked and untracked paths separately. Staging an edit must
	// not change the build key, even when Git also reports custom.py.
	slices.Sort(files)
	return slices.Compact(files), nil
}

func hashModuleTree(seed, root string, files []string) (string, error) {
	// Follow a symlink at SPX_MODULE_SRC without following links inside the tree.
	err := fs.WalkDir(os.DirFS(root), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return nil
		}
		// SCons writes intermediate files into the module source tree.
		switch filepath.Ext(path) {
		case ".o", ".os", ".ox", ".obj", ".tmp", ".gcda", ".gcno", ".pyc":
		default:
			files = append(files, filepath.Join(root, path))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return hashFiles(seed, files)
}
