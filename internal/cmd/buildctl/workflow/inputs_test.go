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
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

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
	digest := func() string {
		t.Helper()
		value, err := goInputs(root, "./cmd/ispx", "recipe/*.go")
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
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
