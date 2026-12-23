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
	"runtime"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/launchpack"
)

func TestInstallRegistersWorktree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell installer")
	}
	root, err := filepath.EvalSymlinks(newBuildctlFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("GOWORK", "off")
	t.Setenv("SPX_EMBED_RUNTIME", "0")
	global := filepath.Join(root, "global bin")
	t.Setenv("GOBIN", global)
	dispatcher := spxpath.Executable(global, "spx")
	bin := filepath.Join(root, "custom bin")
	t.Setenv("SPX_BIN", bin)
	cli := spxpath.Executable(bin, "spx")

	// Exercise the real install planner with tiny source packages and outputs.
	mustWriteFile(t, filepath.Join(root, "go.mod"), []byte("module github.com/goplus/spx/v4\n"))
	source := "internal/cmd/spxlink/main.go"
	for _, path := range []string{source, "cmd/spx/main.go", "cmd/ispxnative/main.go"} {
		mustWriteFile(t, filepath.Join(root, path), []byte("package main\nfunc main() {}\n"))
	}
	names, err := launchpack.RuntimeNamesFor("dev", runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	install := func() error { return run([]string{"install"}) }
	writeBuildctlTool(t, "cmd/spx/install.sh", "exit 1")
	if err := install(); err == nil {
		t.Fatal("failed installation reported success")
	}
	if _, err := os.Stat(global); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed installation touched global bin: %v", err)
	}
	writeBuildctlTool(t, "cmd/spx/install.sh", `set -eu
mkdir -p "$SPX_BIN"
printf 'standalone' > "$SPX_BIN/spx"
chmod +x "$SPX_BIN/spx"
printf 'bridge' > "$SPX_BIN/`+names.Bridge+`"`)
	if err := run([]string{"install", "--global"}); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("SPX_BIN"); got != bin {
		t.Fatalf("global install left SPX_BIN=%q, want %q", got, bin)
	}
	if _, err := os.Stat(cli); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("global install touched the worktree CLI: %v", err)
	}
	out, err := captureBuildctlOutput(t, func() error {
		stderr := os.Stderr
		os.Stderr = os.Stdout
		defer func() { os.Stderr = stderr }()
		return install()
	})
	if err != nil || !strings.Contains(out, "keeping existing command") || !strings.Contains(out, cli) {
		t.Fatalf("expected a warning and the local CLI path, got %q, %v", out, err)
	}
	if err := os.Remove(dispatcher); err != nil {
		t.Fatal(err)
	}
	out, err = captureBuildctlOutput(t, install)
	if err != nil || !strings.Contains(out, "up to date") || !strings.Contains(out, "first on PATH") || !shared.IsDispatcher(dispatcher) {
		t.Fatalf("cached install: %q, %v", out, err)
	}
	registry, err := spxlink.Open()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := registry.Resolve("", root, ""); err != nil || got != cli {
		t.Fatalf("registered CLI = %q, %v, want %q", got, err, cli)
	}

	// A cached install needs no launcher sources, but can repair its registration.
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	links := filepath.Join(config, "spx")
	if err := os.Rename(links, links+".old"); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, links, []byte("keep"))
	if err := registerWorktree(root, bin, global); err == nil || !strings.Contains(err.Error(), links) {
		t.Fatalf("blocked registry: %v", err)
	}
	if err := os.Remove(links); err != nil {
		t.Fatal(err)
	}
	// An equivalent directory on PATH must not trigger misleading setup advice.
	alias := filepath.Join(root, "bin alias")
	if err := os.Symlink(global, alias); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", alias+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := captureBuildctlOutput(t, install); err != nil || strings.Contains(out, "first on PATH") {
		t.Fatalf("reinstall: %q, %v", out, err)
	}
	if got, err := registry.Resolve("", root, ""); err != nil || got != cli {
		t.Fatalf("repaired CLI = %q, %v, want %q", got, err, cli)
	}
	if err := os.Unsetenv("SPX_BIN"); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"install", "--global"}); err == nil || !strings.Contains(err.Error(), "dispatcher") {
		t.Fatalf("tried to replace the launcher: %v", err)
	}
	if _, ok := os.LookupEnv("SPX_BIN"); ok {
		t.Fatal("failed global install left SPX_BIN set")
	}
}

func TestInstallRejectsSharedDestination(t *testing.T) {
	root := newBuildctlFixture(t)
	global := filepath.Join(root, "global")
	t.Setenv("GOBIN", global)
	t.Setenv("SPX_BIN", "relative")
	for _, args := range [][]string{
		{"install"}, {"install", "--web=normal"}, {"setup", "web"}, {"setup", "preview"},
	} {
		if err := run(args); err == nil || !strings.Contains(err.Error(), "absolute") {
			t.Fatalf("%v with relative SPX_BIN: %v", args, err)
		}
	}
	alias := filepath.Join(root, "alias")
	writeBuildctlTool(t, spxpath.Executable(global, "spx"), "exit 0")
	if err := os.Symlink(global, alias); err != nil {
		t.Skip(err)
	}
	for _, bin := range []string{global, alias} {
		t.Setenv("SPX_BIN", bin)
		if err := run([]string{"install"}); err == nil || !strings.Contains(err.Error(), "install-global") {
			t.Fatalf("install into global bin via %s: %v", bin, err)
		}
	}
	t.Setenv("PATH", t.TempDir())
	if err := run([]string{"install", "--global"}); err == nil || !strings.Contains(err.Error(), "resolve Go installation directory") {
		t.Fatalf("global install without Go: %v", err)
	}
}

func TestUnavailableRegistration(t *testing.T) {
	root := newBuildctlFixture(t)
	bin, global := spxpath.WorktreeBin(root), filepath.Join(root, "global")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("GOWORK", "off")
	writeBuildctlTool(t, spxpath.Executable(bin, "spx"), "exit 0")
	// A failed build leaves neither a partial command nor its staging directory.
	if err := registerWorktree(root, bin, global); err == nil {
		t.Fatal("installed a launcher without sources")
	}
	if files, err := os.ReadDir(global); err != nil || len(files) != 0 {
		t.Fatalf("unexpected launcher files: %v, %v", files, err)
	}
	for _, key := range []string{"HOME", "APPDATA", "XDG_CONFIG_HOME"} {
		t.Setenv(key, "")
	}
	if _, err := os.UserConfigDir(); err == nil {
		t.Skip("configuration directory available without environment")
	}
	if err := registerWorktree(root, bin, global); err == nil {
		t.Fatal("registered without a configuration directory")
	}
}

func TestDispatcherPreservesUnmanagedCommands(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "spx")
	if err := os.WriteFile(dst, []byte("existing"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := ensureDispatcher(root, filepath.Join(dst, "spx")); err == nil {
		t.Fatal("accepted a file as the Go bin directory")
	}
	if err := ensureDispatcher(root, dst); err == nil || !strings.Contains(err.Error(), "keeping existing command") {
		t.Fatalf("existing CLI: %v", err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(dst, link); err != nil {
		t.Skip(err)
	}
	if err := ensureDispatcher(root, link); err == nil {
		t.Fatal("replaced a symlink")
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "existing" {
		t.Fatalf("modified command: %q, %v", data, err)
	}
}
