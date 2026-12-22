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
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

type toolRecordedCall struct {
	path string
	args []string
}

type toolRecordingRunner struct {
	calls []toolRecordedCall
	err   error
}

func TestToolDispatchAndInstallArguments(t *testing.T) {
	for _, test := range []struct {
		name     string
		args     []string
		wantErr  error
		contains string
	}{
		{name: "missing command", wantErr: shared.ErrUsage},
		{name: "help", args: []string{"help"}},
		{name: "clean help", args: []string{"clean-assets", "--help"}},
		{name: "install help", args: []string{"install", "--help"}},
		{name: "unknown", args: []string{"unknown"}, contains: `unknown tool command "unknown"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := Run(test.args)
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("Run(%q) error = %v, want %v", test.args, err, test.wantErr)
				}
				return
			}
			if test.contains == "" {
				if err != nil {
					t.Fatalf("Run(%q) returned error: %v", test.args, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.contains) {
				t.Fatalf("Run(%q) error = %v, want substring %q", test.args, err, test.contains)
			}
		})
	}

	for _, test := range []struct {
		name string
		cfg  InstallConfig
		args []string
	}{
		{name: "default", args: nil},
		{name: "web without embed", cfg: InstallConfig{Web: true, NoEmbedRuntime: true}, args: []string{"--web", "--no-embed-runtime"}},
	} {
		t.Run("install/"+test.name, func(t *testing.T) {
			runner := &toolRecordingRunner{}
			if err := InstallTools(test.cfg, runner); err != nil {
				t.Fatalf("InstallTools returned error: %v", err)
			}
			want := []toolRecordedCall{{path: "cmd/spx/install.sh", args: test.args}}
			if !reflect.DeepEqual(runner.calls, want) {
				t.Fatalf("recorded calls = %#v, want %#v", runner.calls, want)
			}
		})
	}

	sentinel := errors.New("runner failed")
	runner := &toolRecordingRunner{err: sentinel}
	if err := InstallTools(InstallConfig{}, runner); !errors.Is(err, sentinel) {
		t.Fatalf("InstallTools error = %v, want runner error", err)
	}
}

func TestParseToolInstallArgsDefault(t *testing.T) {
	cfg, err := parseToolInstallArgs(nil)
	if err != nil {
		t.Fatalf("parseToolInstallArgs returned error: %v", err)
	}
	if cfg.Web || cfg.NoEmbedRuntime {
		t.Fatalf("unexpected tool install flags: %#v", cfg)
	}
}

func TestParseToolInstallArgsNoEmbedRuntime(t *testing.T) {
	cfg, err := parseToolInstallArgs([]string{"--no-embed-runtime"})
	if err != nil {
		t.Fatalf("parseToolInstallArgs returned error: %v", err)
	}
	if !cfg.NoEmbedRuntime || cfg.Web {
		t.Fatalf("unexpected tool install flags: %#v", cfg)
	}
}

func TestToolCommandArgumentValidation(t *testing.T) {
	for _, command := range []string{"clean-assets", "install", "setup-emsdk", "setup-jdk", "setup-ndk", "setup-scons"} {
		t.Run(command, func(t *testing.T) {
			if err := Run([]string{command, "--help"}); err != nil {
				t.Fatalf("help: %v", err)
			}
			if err := Run([]string{command, "unexpected"}); !errors.Is(err, shared.ErrUsage) {
				t.Fatalf("positional argument error = %v, want usage error", err)
			}
			if err := Run([]string{command, "--unknown-flag"}); err == nil {
				t.Fatal("unknown flag was accepted")
			}
		})
	}

}

func TestToolInstallFindsRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("installation script uses bash")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("installation fixture requires bash")
	}
	root := t.TempDir()
	// Keep Darwin environment normalization independent of installed SDKs.
	compiler := filepath.Join(root, "compiler")
	writeToolFixture(t, compiler, "#!/bin/sh\nexit 0\n", 0o755)
	t.Setenv("SDKROOT", root)
	t.Setenv("CC", compiler)
	t.Setenv("CXX", compiler)
	for _, key := range []string{"CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS"} {
		t.Setenv(key, "")
	}
	t.Chdir(root)
	t.Setenv("SPX_BIN", "")
	if err := Run([]string{"install"}); err == nil || !strings.Contains(err.Error(), "repository root") {
		t.Fatalf("missing repository error = %v", err)
	}
	writeToolFixture(t, filepath.Join(root, "go.mod"), "module fixture\n", 0o644)
	writeToolFixture(t, filepath.Join(root, "internal", "cmd", "buildctl", "fixture"), "", 0o644)
	log := filepath.Join(root, "install-args")
	t.Setenv("TOOL_LOG", log)
	writeToolFixture(t, filepath.Join(root, "cmd", "spx", "install.sh"), "printf '%s\\n' \"$@\" > \"$TOOL_LOG\"\n", 0o644)
	if err := Run([]string{"install", "--web", "--no-embed-runtime"}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(log); err != nil || string(data) != "--web\n--no-embed-runtime\n" {
		t.Fatalf("install arguments = %q, %v", data, err)
	}
}

func TestCleanInstalledAssetsRemovesOnlyLocalArtifacts(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("SPX_BIN", "")
	t.Setenv("GOPATH", filepath.Join(root, "go"))
	writeToolFixture(t, "go.mod", "module fixture", 0o644)
	writeToolFixture(t, "cmd/spx/install.sh", "", 0o644)
	writeToolFixture(t, "internal/cmd/buildctl/main.go", "", 0o644)
	bin := filepath.Join(root, ".spx", "bin")
	global := filepath.Join(os.Getenv("GOPATH"), "bin", "spx")
	writeToolFixture(t, global, "keep", 0o644)
	clean := func() {
		t.Helper()
		if err := Run([]string{"clean-assets"}); err != nil {
			t.Fatal(err)
		}
	}
	clean() // No local installation yet.
	version := release.DefaultRuntimeLock().RuntimeVersion
	for _, name := range []string{
		"spx", "spx.exe", "ispx/game.js", "ispx/runner.html", "ispx.wasm", "ispx.wasm.br",
		"runtime.gdextension", release.RuntimeAssetZipName, ".spx-runtime/manifest.json",
		"gdspx" + version, "gdspx" + version + "_webpack.zip", "gdspxrt" + version,
		"gdspxrt" + version + ".pck", "gdspxrt" + version + "_webnormal/engine.js",
		"gdspx4.0.1.exe", "gdspxrtdbg4.0.4", "gdspx4.0.4_webminigame.zip", "gdspx4.0.5_webminiprogram.zip",
		"gdspxrt4.0.4_webminigame/engine.js", "gdspxrt4.0.5_webminiprogram/engine.js",
		"gdspx-darwin-amd64.dylib", "gdspx-linux-386.so", "gdspx-windows-amd64.dll",
	} {
		writeToolFixture(t, filepath.Join(bin, name), "data", 0o644)
	}
	writeToolFixture(t, filepath.Join(bin, "xgo"), "keep", 0o644)
	clean()
	clean()
	entries, err := os.ReadDir(bin)
	if err != nil || len(entries) != 1 || entries[0].Name() != "xgo" || !shared.FileExists(global) {
		t.Fatalf("after cleanup: %v, %v, global exists = %v", entries, err, shared.FileExists(global))
	}
	t.Setenv("SPX_BIN", "relative")
	if err := Run([]string{"clean-assets"}); err == nil {
		t.Fatal("relative SPX_BIN accepted")
	}
}

func TestCleanInstalledAssetsPreservesUnrelatedFiles(t *testing.T) {
	bin := t.TempDir()
	keep := []string{
		"gdspx-backups/data", "gdspxnotes.txt", "gdspx4.0.5.backup", "gdspxrt4.0.5_webdebug/project",
		"spx/config", "ispx/user-project", "ispx/game.js", "ispx/go.wasm.exec.js", "ispx.wasm/keep", "gdspxrt4.0.5.pck/keep", "gdspx4.0.5.exe/keep",
	}
	for _, name := range keep {
		writeToolFixture(t, filepath.Join(bin, name), "user data", 0o644)
	}
	if err := cleanInstalledAssets(bin); err != nil {
		t.Fatal(err)
	}
	for _, name := range keep {
		if data, err := os.ReadFile(filepath.Join(bin, name)); err != nil || string(data) != "user data" {
			t.Errorf("unrelated %s changed: %q, %v", name, data, err)
		}
	}
}

func TestCleanInstalledAssetsReportsFailures(t *testing.T) {
	bin := t.TempDir()
	cli := filepath.Join(bin, "spx")
	writeToolFixture(t, cli, "original", 0o644)
	if err := cleanInstalledAssets(cli); err == nil {
		t.Fatal("accepted a file as the installation directory")
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return // POSIX directory permissions are required below.
	}
	if err := os.Chmod(bin, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(bin, 0o755)
	if err := cleanInstalledAssets(bin); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("cleanup in read-only bin: %v", err)
	}
}

func TestCleanInstalledAssetsTreatsPathLiterally(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "tree[1]")
	sibling := filepath.Join(root, "tree1", "spx")
	writeToolFixture(t, sibling, "keep", 0o644)
	writeToolFixture(t, filepath.Join(bin, "spx"), "remove", 0o644)
	if err := cleanInstalledAssets(bin); err != nil {
		t.Fatal(err)
	}
	if shared.FileExists(filepath.Join(bin, "spx")) || !shared.FileExists(sibling) {
		t.Fatal("cleaned the wrong worktree")
	}
}

func (r *toolRecordingRunner) RunScript(path string, args ...string) error {
	r.calls = append(r.calls, toolRecordedCall{path: path, args: append([]string(nil), args...)})
	return r.err
}

func (r *toolRecordingRunner) RunCommand(string, string, ...string) error { return nil }

func (r *toolRecordingRunner) RepoRootDir() string { return "." }

func writeToolFixture(t *testing.T, path, content string, mode fs.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}
