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

package tool

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

func TestInstallWeb(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake Go tool uses /bin/sh")
	}
	root, err := shared.FindRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	// Use the source directory as the inventory, independent of the installer.
	browserFiles, err := os.ReadDir(filepath.Join(root, "cmd/ispx/web"))
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct{ name, wantErr string }{
		{"fresh install", ""},
		{"repair interpreter", ""},
		{"sync scripts", ""},
		{"invalid bin", "absolute path"},
		{"interpreter is a file", "expected a Web runtime directory"},
		{"missing Go", "locate Go WASM loader"},
		{"empty build", "is empty"},
		{"failed build", "exit status 23"},
		{"missing source", "capture.js"},
		{"unreadable source", "capture.js"},
		{"empty source", "is empty"},
		{"unrelated file", "user.txt"},
		{"ambiguous directory", "unrecognized"},
		{"compressed destination directory", "ispx.wasm.br"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			for _, entry := range browserFiles {
				writeToolFixture(t, filepath.Join(repo, "cmd/ispx/web", entry.Name()), entry.Name(), 0o644)
			}
			bin := filepath.Join(repo, "install directory")
			goRoot := filepath.Join(repo, "Go SDK")
			t.Setenv("SPX_BIN", bin)
			t.Setenv("PATH", goRoot)
			t.Setenv("FAKE_GOROOT", goRoot)
			writeToolFixture(t, filepath.Join(goRoot, "lib/wasm/wasm_exec.js"), "loader", 0o644)
			writeToolFixture(t, filepath.Join(goRoot, "go"), `#!/bin/sh
set -eu
if [ "$*" = "env GOROOT" ]; then echo "$FAKE_GOROOT"; exit 0; fi
[ "$1" = build ] && [ "$GOOS/$GOARCH" = js/wasm ] || exit 1
while [ "$1" != -o ]; do shift; done
printf %s "${FAKE_WASM-wasm}" > "$2"
exit "${FAKE_BUILD_EXIT:-0}"
`, 0o755)

			want := map[string]string{
				"spx": "desktop CLI", "gdspxrt4.0.5.pck": "desktop pack",
				"ispx/game.js": "old script", "ispx/go.wasm.exec.js": "old loader", "ispx.wasm": "old wasm", "ispx.wasm.br": "old compressed wasm",
			}
			syncOnly := tt.name == "sync scripts"
			switch tt.name {
			case "fresh install":
				clear(want)
			case "invalid bin":
				t.Setenv("SPX_BIN", "relative")
			case "interpreter is a file":
				delete(want, "ispx/game.js")
				delete(want, "ispx/go.wasm.exec.js")
				want["ispx"] = "keep"
			case "missing Go":
				t.Setenv("PATH", t.TempDir())
			case "empty build":
				t.Setenv("FAKE_WASM", "")
			case "failed build":
				t.Setenv("FAKE_BUILD_EXIT", "23")
			case "empty source":
				writeToolFixture(t, filepath.Join(repo, "cmd/ispx/web/capture.js"), "", 0o644)
			case "unreadable source":
				if os.Geteuid() == 0 {
					t.Skip("requires an unprivileged user")
				}
				if err := os.Chmod(filepath.Join(repo, "cmd/ispx/web/capture.js"), 0); err != nil {
					t.Fatal(err)
				}
			case "missing source":
				if err := os.Remove(filepath.Join(repo, "cmd/ispx/web/capture.js")); err != nil {
					t.Fatal(err)
				}
			case "ambiguous directory":
				delete(want, "ispx/go.wasm.exec.js")
			case "compressed destination directory", "sync scripts":
				delete(want, "ispx.wasm.br")
				want["ispx.wasm.br/keep"] = "user data"
			case "unrelated file":
				want["ispx/user.txt"] = "user data"
			}
			for name, data := range want {
				writeToolFixture(t, filepath.Join(bin, name), data, 0o644)
			}

			install := InstallWeb
			if syncOnly {
				install = SyncBrowserFiles
			}
			err := install(repo)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				if !syncOnly {
					delete(want, "ispx.wasm.br")
					want["ispx.wasm"] = "wasm"
				}
				want["ispx/go.wasm.exec.js"] = "loader"
				for _, entry := range browserFiles {
					want["ispx/"+entry.Name()] = entry.Name()
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("InstallWeb error = %v, want %q", err, tt.wantErr)
			}

			got := make(map[string]string)
			files := os.DirFS(bin)
			if err := fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				data, err := fs.ReadFile(files, path)
				got[path] = string(data)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(got, want) {
				t.Fatalf("installed files = %q, want %q", got, want)
			}
		})
	}
}

func TestSyncBrowserFilesRejectsInaccessibleDestinations(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file")
	writeToolFixture(t, file, "keep", 0o644)
	t.Setenv("SPX_BIN", file)
	if err := SyncBrowserFiles(root); err == nil {
		t.Fatal("accepted a file as the installation directory")
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return
	}
	// Do not replace an interpreter whose existing contents cannot be inspected.
	dir := filepath.Join(root, "ispx")
	if err := os.Mkdir(dir, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	locked := t.TempDir()
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(locked, 0o755)
	for _, bin := range []string{root, filepath.Join(locked, "new")} {
		t.Setenv("SPX_BIN", bin)
		if err := SyncBrowserFiles(root); !errors.Is(err, fs.ErrPermission) {
			t.Fatalf("sync into %s: %v", bin, err)
		}
	}
}
