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

package workflow

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/fileutil"
)

func goDigest(t *testing.T, root, pkg string, recipes ...string) string {
	t.Helper()
	digest, err := goInputs(root, pkg, recipes...)
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func TestGoInputsTracksWorkspaceVersion(t *testing.T) {
	root := t.TempDir()
	proxy := filepath.ToSlash(filepath.Join(root, "proxy"))
	proxyURL := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(proxy, "/")}
	t.Setenv("GOWORK", filepath.Join(root, "go.work"))
	t.Setenv("GOPROXY", proxyURL.String())
	t.Setenv("GONOPROXY", "none")
	t.Setenv("GOSUMDB", "off")
	t.Setenv("GOMODCACHE", filepath.Join(root, "cache"))
	t.Setenv("GOFLAGS", "-modcacherw")
	write := func(name, content string) { mustWriteFile(t, filepath.Join(root, name), []byte(content)) }
	write("go.work", "go 1.24\nuse (\n ./app\n ./sibling\n)\n")
	write("app/go.mod", "module example.org/app\ngo 1.24\nrequire example.org/lib v1.0.0\n")
	write("app/app.go", "package app\nimport _ \"example.org/lib\"\n")
	write("lib.go", "package lib")
	// Only the sibling's requirement changes. Neither the sources nor the
	// manifests in the app directory reflect the selected module version.
	digest := func(version string) string {
		prefix := "proxy/example.org/lib/@v/" + version
		write(prefix+".info", `{"Version":"`+version+`"}`)
		write(prefix+".mod", "module example.org/lib\ngo 1.24\n")
		if err := fileutil.WriteNamedZip(filepath.Join(root, prefix+".zip"), map[string]string{
			"example.org/lib@" + version + "/lib.go": filepath.Join(root, "lib.go"),
		}); err != nil {
			t.Fatal(err)
		}
		write("sibling/go.mod", "module example.org/sibling\ngo 1.24\nrequire example.org/lib "+version+"\n")
		return goDigest(t, filepath.Join(root, "app"), ".")
	}
	if digest("v1.0.0") == digest("v1.1.0") {
		t.Fatal("workspace dependency upgrade did not invalidate the build")
	}
}

func TestGoInputsTracksTargetTuning(t *testing.T) {
	root := t.TempDir()
	goenv := filepath.Join(root, "goenv")
	t.Setenv("GOENV", goenv)
	t.Setenv("GOWASM", "")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	mustWriteFile(t, filepath.Join(root, "go.mod"), []byte("module example.org/app\ngo 1.24\n"))
	for _, pkg := range []string{"cmd/spx", "cmd/ispx"} {
		mustWriteFile(t, filepath.Join(root, pkg, "main.go"), []byte("package main\nfunc main() {}"))
	}
	t.Setenv("GOAMD64", "v3")
	native := goDigest(t, root, "./cmd/spx")
	wasm := goDigest(t, root, "./cmd/ispx")
	t.Setenv("GOAMD64", "v1")
	if goDigest(t, root, "./cmd/spx") == native {
		t.Error("GOAMD64 change did not invalidate the native build")
	}
	if goDigest(t, root, "./cmd/ispx") != wasm {
		t.Error("GOAMD64 invalidated the Web interpreter")
	}
	mustWriteFile(t, goenv, []byte("GOWASM=satconv\n"))
	if goDigest(t, root, "./cmd/ispx") == wasm {
		t.Error("GOWASM change did not invalidate the Web interpreter")
	}
}

func TestGoInputsSelectsBuildFiles(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOFLAGS", "")
	root := t.TempDir()
	write := func(path, content string) { mustWriteFile(t, filepath.Join(root, path), []byte(content)) }
	write("go.mod", "module example.org/game\n\ngo 1.24\nrequire example.org/local v0.0.0\nreplace example.org/local => ./lib\n")
	write("lib/go.mod", "module example.org/local\n\ngo 1.24\n")
	write("lib/lib.go", "package local")
	write("cmd/ispx/main_js.go", `package main
import _ "embed"
import _ "example.org/local"
//go:embed scene.txt
var scene string
func main() {}
`)
	write("cmd/ispx/scene.txt", "first")
	write("recipe/export.go", "package recipe")
	digest := func() string { return goDigest(t, root, "./cmd/ispx", "recipe/*.go") }
	before := digest()
	write("cmd/ispx/native_linux.go", "package main")
	write("recipe/export_test.go", "package recipe")
	if digest() != before {
		t.Fatal("unselected platform and test files invalidated the Web interpreter")
	}
	for _, name := range []string{"cmd/ispx/scene.txt", "lib/lib.go", "recipe/export.go"} {
		path := filepath.Join(root, name)
		write(name, readBuildFile(t, path)+"\n")
		after := digest()
		if after == before {
			t.Fatalf("change to %s did not invalidate the Web interpreter", name)
		}
		before = after
	}
	t.Setenv("GOFLAGS", "-tags=preview")
	if digest() == before {
		t.Fatal("changed build flags did not invalidate the interpreter")
	}
}

func TestTemplateInputsRejectsInvalidResources(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires symbolic links")
	}
	root := t.TempDir()
	project := filepath.Join(root, defaultTemplateProjectDir)
	mustMkdirAll(t, project)
	// Walking a symlink as a file must not silently omit a whole resource tree.
	for _, target := range []string{".", "loop"} {
		link := filepath.Join(project, "loop")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if _, err := templateInputs(root); err == nil {
			t.Fatalf("accepted resource link to %s", target)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
}
