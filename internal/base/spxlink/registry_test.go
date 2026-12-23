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

package spxlink

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
)

func checkout(t *testing.T) (root, bin, cli string) {
	t.Helper()
	root, err := fileutil.CanonicalPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	bin = filepath.Join(root, "custom bin")
	cli = spxpath.Executable(bin, "spx")
	for file, data := range map[string]string{
		filepath.Join(root, "go.mod"):                   "module github.com/goplus/spx/v4",
		filepath.Join(root, "cmd", "spx", "install.sh"): "",
		filepath.Join(root, "game", "go.mod"):           "module example.org/game",
		cli:                                             "spx",
	} {
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(data), 0755); err != nil {
			t.Fatal(err)
		}
	}
	return root, bin, cli
}

func TestResolveInstallation(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, home)
	}
	r, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	a, abin, acli := checkout(t)
	b, bbin, bcli := checkout(t)
	outside := t.TempDir()
	if _, err := r.Resolve("", outside, ""); err == nil {
		t.Fatal("expected a missing default")
	}
	if err := r.Register(a, abin); err != nil {
		t.Fatal(err)
	}
	if IsRegisteredOverride(b, bbin) || IsRegisteredOverride(a, spxpath.WorktreeBin(a)) {
		t.Fatal("unregistered or default installation granted an override")
	}
	if _, err := r.Resolve(b, a, ""); err == nil || !strings.Contains(err.Error(), "make install") {
		t.Fatalf("unregistered project: %v", err)
	}
	if err := r.SetDefault(b); err == nil {
		t.Fatal("selected an unregistered checkout")
	}
	if err := r.Register(b, bbin); err != nil {
		t.Fatal(err)
	}
	if !IsRegisteredOverride(a, abin) || IsRegisteredOverride(b, abin) || IsRegisteredOverride(a, bbin) {
		t.Fatal("override must match both checkout and installation")
	}
	for _, tc := range []struct{ project, cwd, override, want string }{
		{"", outside, "", acli},
		{outside, b, "", bcli},
		{filepath.Join(b, "game"), a, "", bcli},
		{b, b, abin, acli},
	} {
		if got, err := r.Resolve(tc.project, tc.cwd, tc.override); err != nil || got != tc.want {
			t.Errorf("Resolve(%+v) = %q, %v", tc, got, err)
		}
	}
	if err := r.SetDefault(b); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(r.entry(a))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Register(a, abin); err != nil {
		t.Fatal(err)
	}
	if after, err := os.Stat(r.entry(a)); err != nil || !os.SameFile(before, after) {
		t.Fatalf("unchanged registration was rewritten: %v", err)
	}
	if got, err := r.Resolve("", outside, ""); err != nil || got != bcli {
		t.Fatalf("reinstall changed the chosen default: %q, %v", got, err)
	}
	if err := os.Remove(r.defaultPath()); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(a, abin); err != nil {
		t.Fatal(err)
	}
	if got, err := r.Resolve("", outside, ""); err != nil || got != acli {
		t.Fatalf("missing default was not restored: %q, %v", got, err)
	}
	if err := os.Remove(acli); err != nil {
		t.Fatal(err)
	}
	if IsRegisteredOverride(a, abin) {
		t.Fatal("stale installation granted an override")
	}
	if _, err := r.Resolve("", a, ""); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing CLI fell through: %v", err)
	}
	if _, err := r.Resolve("", outside, "relative"); err == nil {
		t.Fatal("accepted relative SPX_BIN")
	}
}

func TestRefuseRedirectedInstallation(t *testing.T) {
	r := Registry{dir: t.TempDir()}
	root, bin, cli := checkout(t)
	_, other, otherCLI := checkout(t)
	if err := r.Register(root, bin); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{cli, otherCLI}, {bin, other}} {
		if err := os.RemoveAll(pair[0]); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(pair[1], pair[0]); err != nil {
			t.Skip(err)
		}
		if _, err := r.Resolve("", root, ""); err == nil {
			t.Errorf("followed %q", pair[0])
		}
	}
}

func TestRegisterRejectsUnavailablePaths(t *testing.T) {
	r := Registry{dir: t.TempDir()}
	root, bin, cli := checkout(t)
	missing := filepath.Join(root, "missing")
	if err := r.Register(missing, bin); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing checkout: %v", err)
	}
	if err := r.Register(root, missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing bin: %v", err)
	}
	if err := os.Remove(cli); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(cli, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(root, bin); err == nil {
		t.Fatal("registered a directory as an executable")
	}
	if _, err := os.Stat(r.entry(root)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid registration left an entry: %v", err)
	}
	if err := r.SetDefault(""); err == nil {
		t.Fatal("selected an empty checkout")
	}
}

func TestUnavailableConfigDoesNotGrantOverride(t *testing.T) {
	root, bin, _ := checkout(t)
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, "")
	}
	if _, err := Open(); err == nil || IsRegisteredOverride(root, bin) {
		t.Fatal("accepted a link without a configuration directory")
	}
}

func TestRegistryRejectsDirectoriesAsEntries(t *testing.T) {
	r := Registry{dir: t.TempDir()}
	root, bin, _ := checkout(t)
	for _, path := range []string{r.entry(root), r.defaultPath()} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Register(root, bin); err == nil {
		t.Fatal("replaced a directory with a link")
	}
	for cwd, path := range map[string]string{root: r.entry(root), t.TempDir(): r.defaultPath()} {
		_, err := r.Resolve("", cwd, "")
		if pe, ok := errors.AsType[*os.PathError](err); !ok || pe.Path != path {
			t.Errorf("expected a read failure for %q: %v", path, err)
		}
	}
}
