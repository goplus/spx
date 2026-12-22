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
		{"repair interpreter", ""},
		{"failed build", "exit status 23"},
		{"missing source", "capture.js"},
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
printf wasm > "$2"
exit "${FAKE_BUILD_EXIT:-0}"
`, 0o755)

			want := map[string]string{
				"spx": "desktop CLI", "gdspxrt4.0.5.pck": "desktop pack",
				"ispx/game.js": "old script", "ispx/go.wasm.exec.js": "old loader", "ispx.wasm": "old wasm", "ispx.wasm.br": "old compressed wasm",
			}
			switch tt.name {
			case "failed build":
				t.Setenv("FAKE_BUILD_EXIT", "23")
			case "empty source":
				writeToolFixture(t, filepath.Join(repo, "cmd/ispx/web/capture.js"), "", 0o644)
			case "missing source":
				if err := os.Remove(filepath.Join(repo, "cmd/ispx/web/capture.js")); err != nil {
					t.Fatal(err)
				}
			case "ambiguous directory":
				delete(want, "ispx/go.wasm.exec.js")
			case "compressed destination directory":
				delete(want, "ispx.wasm.br")
				want["ispx.wasm.br/keep"] = "user data"
			case "unrelated file":
				want["ispx/user.txt"] = "user data"
			}
			for name, data := range want {
				writeToolFixture(t, filepath.Join(bin, name), data, 0o644)
			}

			err := InstallWeb(repo)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				delete(want, "ispx.wasm.br")
				want["ispx.wasm"] = "wasm"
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
