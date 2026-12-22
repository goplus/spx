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

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

func TestLinkRegistersInstallation(t *testing.T) {
	root, err := filepath.EvalSymlinks(newBuildctlFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("GOWORK", "off")
	global := filepath.Join(root, "global bin")
	t.Setenv("GOBIN", global)
	dispatcher := spxpath.Executable(global, "spx")
	bin := filepath.Join(root, "custom bin")
	t.Setenv("SPX_BIN", bin)
	cli := spxpath.Executable(bin, "spx")
	writeBuildctlTool(t, cli, "exit 0")

	// Build a minimal Go command with the same module identity as the dispatcher.
	mustWriteFile(t, filepath.Join(root, "go.mod"), []byte("module github.com/goplus/spx/v4\n"))
	source := filepath.Join(root, "internal/cmd/spxlink/main.go")
	mustWriteFile(t, source, []byte("package main\nfunc main() {}\n"))
	link := func() error { return run([]string{"link"}) }
	// A failed registration must be retryable after fixing the config directory.
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(config, "spx")
	mustWriteFile(t, blocked, []byte("keep"))
	if err := link(); err == nil || !strings.Contains(err.Error(), blocked) {
		t.Fatalf("blocked registry: %v", err)
	}
	if err := os.Remove(blocked); err != nil {
		t.Fatal(err)
	}
	out, err := captureBuildctlOutput(t, link)
	if err != nil || !strings.Contains(out, cli) || !strings.Contains(out, "first on PATH") || !shared.IsDispatcher(dispatcher) {
		t.Fatalf("link: %q, %v", out, err)
	}
	registry, err := spxlink.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SPX_BIN", "")
	if got, err := registry.Resolve("", root, ""); err != nil || got != cli {
		t.Fatalf("linked CLI = %q, %v, want %q", got, err, cli)
	}

	t.Setenv("SPX_BIN", global)
	if err := link(); err == nil || !strings.Contains(err.Error(), "dispatcher") {
		t.Fatalf("linked the dispatcher to itself: %v", err)
	}

	// Re-linking must keep the previous dispatcher usable if compilation fails.
	t.Setenv("SPX_BIN", bin)
	t.Setenv("PATH", global+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := captureBuildctlOutput(t, link); err != nil || strings.Contains(out, "first on PATH") {
		t.Fatalf("relink: %q, %v", out, err)
	}
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	if err := link(); err == nil || !shared.IsDispatcher(dispatcher) {
		t.Fatalf("failed build did not preserve dispatcher: %v", err)
	}
	if entries, err := os.ReadDir(global); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected files after failed build: %v, %v", entries, err)
	}
}

func TestLinkRejectsInvalidInstallation(t *testing.T) {
	root := newBuildctlFixture(t)
	t.Setenv("GOBIN", filepath.Join(root, "global"))
	if err := runLink(nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("uninstalled CLI: %v", err)
	}
	t.Setenv("SPX_BIN", "relative")
	for _, args := range [][]string{
		{"link"}, {"install", "--web=normal"}, {"setup", "web"}, {"setup", "preview"},
	} {
		if err := run(args); err == nil || !strings.Contains(err.Error(), "absolute") {
			t.Fatalf("%v with relative SPX_BIN: %v", args, err)
		}
	}
	t.Setenv("SPX_BIN", "")
	writeBuildctlTool(t, spxpath.Executable(spxpath.WorktreeBin(root), "spx"), "exit 0")
	t.Run("unavailable configuration", func(t *testing.T) {
		for _, key := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
			t.Setenv(key, "")
		}
		t.Setenv("GOPATH", root)
		_, configErr := os.UserConfigDir()
		if err := runLink(nil); configErr == nil || err == nil || err.Error() != configErr.Error() {
			t.Fatalf("missing config directory: %v", err)
		}
	})
	t.Setenv("PATH", t.TempDir())
	if err := runLink(nil); err == nil || !strings.Contains(err.Error(), "Go installation") {
		t.Fatalf("missing Go: %v", err)
	}
	if _, err := os.Stat(os.Getenv("GOBIN")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid link touched global directory: %v", err)
	}
}

func TestLinkPreservesUnmanagedCommands(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "spx")
	if err := os.WriteFile(dst, []byte("existing"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := installDispatcher(root, filepath.Join(dst, "spx")); err == nil {
		t.Fatal("accepted a file as the Go bin directory")
	}
	if err := installDispatcher(root, dst); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing CLI: %v", err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(dst, link); err != nil {
		t.Skip(err)
	}
	if err := installDispatcher(root, link); err == nil {
		t.Fatal("replaced a symlink")
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "existing" {
		t.Fatalf("modified command: %q, %v", data, err)
	}
}
