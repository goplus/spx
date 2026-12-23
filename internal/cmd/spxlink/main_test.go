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
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/base/spxpath"
)

func TestProjectPath(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"init", "--", "-game"}, "-game"},
		{[]string{"init", "-v=false", "new"}, "new"},
		{[]string{"init", "--controller", "Other", "--path=game"}, "game"},
		{[]string{"runweb", "--path", "--path=no"}, "--path=no"},
		{[]string{"init", "new/game"}, "new/game"},
		{[]string{"runweb", "./a game", "--no-browser"}, "./a game"},
		{[]string{"stopweb", "../demo"}, "../demo"},
		{[]string{"run", "--path", "hello world"}, "hello world"},
		{[]string{"which", "-path=/a/game"}, "/a/game"},
		{[]string{"runweb", "--port", "8107", "--path=demo"}, "demo"},
		{[]string{"run", "--", "--path=project"}, ""},
	} {
		if got := projectPath(tc.args); got != tc.want {
			t.Errorf("projectPath(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestDispatchRegisteredInstallations(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, home)
	}
	t.Setenv("SPX_BIN", "")
	t.Chdir(home)
	registry, err := spxlink.Open()
	if err != nil {
		t.Fatal(err)
	}
	register := func() (root, cli string) {
		t.Helper()
		root, err := fileutil.CanonicalPath(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(root, "custom bin")
		cli = spxpath.Executable(bin, "spx")
		if err := os.CopyFS(root, fstest.MapFS{
			"go.mod":                           {Data: []byte("module github.com/goplus/spx/v4")},
			"cmd/spx/install.sh":               {},
			"custom bin/" + filepath.Base(cli): {Mode: 0o755, Data: []byte("invalid executable")},
		}); err != nil {
			t.Fatal(err)
		}
		if err := registry.Register(root, bin); err != nil {
			t.Fatal(err)
		}
		return root, cli
	}
	check := func(cli string, args ...string) {
		t.Helper()
		cmd, err := dispatch(args)
		if err != nil || cmd == nil {
			t.Fatalf("dispatch(%q): %v, %v", args, cmd, err)
		}
		if cmd.Path != cli || !slices.Equal(cmd.Args, append([]string{cli}, args...)) {
			t.Fatalf("dispatch(%q) = %q, want %q", args, cmd.Args, cli)
		}
		if cmd.Stdin != os.Stdin || cmd.Stdout != os.Stdout || cmd.Stderr != os.Stderr {
			t.Fatal("did not inherit standard streams")
		}
	}
	if _, err := dispatch(nil); err == nil || !strings.Contains(err.Error(), "make install") {
		t.Fatalf("no default: %v", err)
	}
	a, cliA := register()
	b, cliB := register()
	for _, args := range [][]string{{"use"}, {"use", "a", "b"}, {"use", "missing"}, {"init", "\x00"}} {
		if _, err := dispatch(args); err == nil {
			t.Errorf("dispatch(%q) succeeded", args)
		}
	}
	check(cliA, "runweb", "a game", "--no-browser")
	if code := run([]string{"use", filepath.Join(b, "cmd")}); code != 0 {
		t.Fatalf("use path exited with %d", code)
	}
	check(cliB, "which")
	t.Chdir(a)
	check(cliA, "which")
	check(cliB, "init", filepath.Join(b, "new game", "subdir"))
	if code := run([]string{"use"}); code != 0 {
		t.Fatalf("use exited with %d", code)
	}
	t.Chdir(home)
	check(cliA, "which")
	t.Setenv("SPX_BIN", filepath.Dir(cliB))
	check(cliB, "buildlauncher", "--path", a)
	if code := run([]string{"which"}); code != 1 {
		t.Fatalf("invalid executable exited with %d", code)
	}
}

func TestDispatchRejectsItself(t *testing.T) {
	bin := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Link(self, spxpath.Executable(bin, "spx")); err != nil {
		t.Skip(err)
	}
	t.Setenv("SPX_BIN", bin)
	if _, err := dispatch([]string{"which"}); err == nil || !strings.Contains(err.Error(), "dispatcher") {
		t.Fatalf("self dispatch: %v", err)
	}
}

func TestExitCodePreservesChildStatus(t *testing.T) {
	if flag.Arg(0) == "exit-37" {
		os.Exit(37)
	}
	err := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestExitCodePreservesChildStatus$", "--", "exit-37").Run()
	if got := exitCode(err); got != 37 {
		t.Fatalf("child status = %d, err = %v", got, err)
	}
}

func TestDispatchUnavailableConfig(t *testing.T) {
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, "")
	}
	if _, err := dispatch([]string{"which"}); err == nil {
		t.Fatal("dispatched without a configuration directory")
	}
}

func TestDispatchDeletedWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Remove(dir); err != nil {
		t.Skipf("cannot remove active working directory: %v", err)
	}
	if _, err := dispatch([]string{"which"}); err == nil {
		t.Fatal("dispatched with a deleted working directory")
	}
	// Some systems still report the old absolute path after removal.
	if _, err := os.Getwd(); err != nil {
		if _, err := projectDir("game"); err == nil {
			t.Fatal("resolved a relative project without a working directory")
		}
	}
}

func TestCheckDispatchTargetDisappeared(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	for _, paths := range [][2]string{{self, missing}, {missing, self}} {
		if err := checkDispatchTarget(paths[0], paths[1]); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("missing dispatcher or CLI: %v", err)
		}
	}
}
