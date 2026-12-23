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
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Ask Go for the selected sources, including build tags, local replacements,
// CGo and go:embed files. Downloaded modules are pinned by go.mod and go.sum.
func goInputs(root, pkg string, recipes ...string) (string, error) {
	cmd := exec.Command("go", "list", "-deps", "-json=Dir,Module,GoFiles,CgoFiles,CFiles,CXXFiles,HFiles,SFiles,SysoFiles,EmbedFiles", pkg)
	cmd.Dir = root
	if pkg == "./cmd/ispx" {
		cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	}
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("list %s dependencies: %w", pkg, err)
	}
	files := sources(root, append(recipes, "go.mod", "go.sum", "go.work", "go.work.sum")...)
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p struct {
			Dir    string
			Module *struct {
				Main    bool
				Replace *struct{}
			}
			GoFiles, CgoFiles, CFiles, CXXFiles, HFiles, SFiles, SysoFiles, EmbedFiles []string
		}
		if err := dec.Decode(&p); err != nil {
			return "", fmt.Errorf("decode %s dependencies: %w", pkg, err)
		}
		if p.Module == nil || (!p.Module.Main && p.Module.Replace == nil) {
			continue
		}
		for _, names := range [][]string{p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.HFiles, p.SFiles, p.SysoFiles, p.EmbedFiles} {
			for _, name := range names {
				files = append(files, filepath.Join(p.Dir, name))
			}
		}
	}
	flags := buildFlags("GOFLAGS", "GOEXPERIMENT", "GOWORK", "CC", "CXX", "SDKROOT",
		"CGO_ENABLED", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS")
	return hashFiles(runtime.Version()+runtime.GOOS+runtime.GOARCH+flags, files)
}

func buildFlags(keys ...string) string {
	var flags strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&flags, "%s=%s\x00", key, os.Getenv(key))
	}
	return flags.String()
}

func sources(root string, patterns ...string) []string {
	var files []string
	for _, pattern := range patterns {
		matches, _ := fs.Glob(os.DirFS(root), pattern)
		for _, match := range matches {
			if !strings.HasSuffix(match, "_test.go") {
				files = append(files, filepath.Join(root, match))
			}
		}
	}
	return files
}

func hashFiles(seed string, files []string) (string, error) {
	h := sha256.New()
	fmt.Fprintln(h, seed)
	for _, path := range files {
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			fmt.Fprintf(h, "%q missing\n", path)
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("not a regular build input: %s", path)
		}
		fmt.Fprintf(h, "%q %d %d\n", path, info.Size(), info.Mode())
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

func templateInputs(root string) (string, error) {
	// The exporter prepares and copies the project before invoking Godot.
	// Track the packages involved in that path, including shared helpers.
	files := sources(root,
		"cmd/spx/appname.txt", "cmd/spx/internal/command/*.go", "cmd/spx/internal/util/*.go",
		"internal/base/fileutil/*.go", "internal/base/spxpath/*.go", "internal/base/webmode/*.go",
		"internal/cmd/buildctl/runtimecmd/*.go",
	)
	err := filepath.WalkDir(filepath.Join(root, defaultTemplateProjectDir), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return hashFiles("", files)
}
