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
	"runtime/debug"
	"strings"
)

// Ask Go for the selected sources, including build tags, local replacements,
// CGo and go:embed files. A workspace can select newer dependencies than go.mod.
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
	var modules strings.Builder
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p struct {
			Dir    string
			Module *debug.Module

			GoFiles, CgoFiles, CFiles, CXXFiles   []string
			HFiles, SFiles, SysoFiles, EmbedFiles []string
		}
		if err := dec.Decode(&p); err != nil {
			return "", fmt.Errorf("decode %s dependencies: %w", pkg, err)
		}
		m := p.Module
		if m == nil {
			continue
		}
		fmt.Fprintf(&modules, "%s@%s %s\n", m.Path, m.Version, m.Sum)
		if m.Replace != nil {
			m = m.Replace
			fmt.Fprintf(&modules, "=>%s@%s %s\n", m.Path, m.Version, m.Sum)
		}
		// Only workspace modules and local replacements have mutable sources.
		if m.Version != "" {
			continue
		}
		for _, names := range [][]string{p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.HFiles, p.SFiles, p.SysoFiles, p.EmbedFiles} {
			for _, name := range names {
				files = append(files, filepath.Join(p.Dir, name))
			}
		}
	}
	flags, err := goBuildFlags(root, cmd.Env)
	if err != nil {
		return "", err
	}
	return hashFiles(flags+modules.String(), files)
}

func goBuildFlags(root string, env []string) (string, error) {
	// Ask the same toolchain as go list so that go env -w settings also count.
	keys := []string{"GOVERSION", "GOOS", "GOARCH", "GOFLAGS", "GOEXPERIMENT", "GOWORK", "CC", "CXX", "CGO_ENABLED"}
	cmd := exec.Command("go", "env", "-json",
		"GO386", "GOAMD64", "GOARM", "GOARM64", "GOMIPS", "GOMIPS64", "GOPPC64", "GORISCV64", "GOWASM")
	cmd.Args = append(cmd.Args, keys...)
	cmd.Dir, cmd.Env, cmd.Stderr = root, env, os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read Go build settings: %w", err)
	}
	var settings map[string]string
	if err := json.Unmarshal(out, &settings); err != nil {
		return "", fmt.Errorf("decode Go build settings: %w", err)
	}
	// Little-endian ports share the tuning setting of their big-endian peers.
	tuning := "GO" + strings.ToUpper(strings.TrimSuffix(settings["GOARCH"], "le"))
	var flags strings.Builder
	for _, key := range append(keys, tuning) {
		fmt.Fprintf(&flags, "%s=%s\x00", key, settings[key])
	}
	return flags.String() + buildFlags("SDKROOT", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS"), nil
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
