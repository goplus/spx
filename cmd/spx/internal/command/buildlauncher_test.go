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

package command

import (
	"context"
	"embed"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/release"
)

const (
	launcherTestProject  = "project main.spx Game " + spxModulePath + " math\n"
	launcherTestPack     = "pack assets index.json\n"
	launcherTestMetadata = launcherTestProject + "class -embed *.spx SpriteImpl\n" + launcherTestPack
)

func TestBuildLauncherDispatchesBeforeLegacySetup(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	moduleDir := t.TempDir()
	projectDir := filepath.Join(moduleDir, "game")
	otherModule := t.TempDir()
	repoRoot := findSPXRoot(t)
	writeCommandTestFile(t, filepath.Join(moduleDir, "go.mod"), "module example.com/game\n\ngo 1.25.0\n\nrequire github.com/goplus/spx/v4 v4.0.0\n\nreplace github.com/goplus/spx/v4 => "+filepath.ToSlash(repoRoot)+"\n")
	writeCommandTestFile(t, filepath.Join(otherModule, "go.mod"), "module example.com/other\n\ngo 1.25.0\n")
	goWork := filepath.Join(t.TempDir(), "go.work")
	writeCommandTestFile(t, goWork, "go 1.25.0\n\nuse (\n\t"+filepath.ToSlash(moduleDir)+"\n\t"+filepath.ToSlash(otherModule)+"\n)\n")
	t.Setenv("GOWORK", goWork)
	const metadata = `xgo 1.8.0

project main.spx Game github.com/goplus/spx/v4 math

class -embed *.actor SpriteImpl
import scratchcompat github.com/goplus/spx/v4/pkg/scratchcompat

pack assets index.json
`
	writeCommandTestFile(t, filepath.Join(moduleDir, "gox.mod"), metadata)
	writeCommandTestFile(t, filepath.Join(moduleDir, "gop.mod"), "unknown directive\n")
	writeCommandTestFile(t, filepath.Join(projectDir, "main.spx"), "onStart => {}\n")
	writeCommandTestFile(t, filepath.Join(projectDir, "Hero.actor"), "onStart => {}\n")
	writeCommandTestFile(t, filepath.Join(projectDir, "assets", "index.json"), "{}\n")
	writeCommandTestFile(t, filepath.Join(projectDir, "assets", "hero.png"), "asset")
	output := filepath.Join(projectDir, "bin", "game"+executableSuffix(runtime.GOOS))

	setTestCommandLine(t, "spx", "buildlauncher", "--path", projectDir, "-o", output, "-v")

	canonicalProjectDir, err := canonicalDirectory(projectDir)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	cmd := &CmdTool{launcherBuilder: func(_ context.Context, cfg launchpack.Config) (launchpack.Result, error) {
		called = true
		if cfg.ProjectDir != canonicalProjectDir || cfg.ProjectFile != filepath.Join(canonicalProjectDir, "main.spx") || cfg.PackDir != "assets" || cfg.PackIndex != "index.json" {
			t.Fatalf("launcher config = %#v", cfg)
		}
		if want := []string{filepath.Join(canonicalProjectDir, "Hero.actor"), cfg.ProjectFile}; !slices.Equal(cfg.SourceFiles, want) {
			t.Fatalf("launcher source files = %q, want %q", cfg.SourceFiles, want)
		}
		if cfg.Metadata == nil {
			t.Fatal("launcher metadata is nil")
		}
		if cfg.Metadata.Name != "gox.mod" || string(cfg.Metadata.Data) != metadata {
			t.Fatalf("launcher metadata = %q with contents %q", cfg.Metadata.Name, cfg.Metadata.Data)
		}
		if len(cfg.BuildFlags) != 1 || cfg.BuildFlags[0] != "-v=true" {
			t.Fatalf("launcher build flags = %#v, want [-v=true]", cfg.BuildFlags)
		}
		if cfg.VerifyGraph == nil {
			t.Fatal("launcher graph verifier is nil")
		}
		if err := cfg.VerifyGraph(context.Background()); err != nil {
			t.Fatalf("verify launcher graph: %v", err)
		}
		if cfg.Output == output || !strings.Contains(filepath.Base(cfg.Output), "spx-launchpack") {
			t.Fatalf("launcher staging output = %q", cfg.Output)
		}
		if err := os.MkdirAll(filepath.Dir(cfg.Output), 0o755); err != nil {
			return launchpack.Result{}, err
		}
		if err := os.WriteFile(cfg.Output, []byte("launcher"), 0o755); err != nil {
			return launchpack.Result{}, err
		}
		return launchpack.Result{Output: cfg.Output}, nil
	}}
	if err := cmd.RunCmd("spx", ".spx", "test", embed.FS{}, "", "project"); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("injected launcher builder was not called")
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "launcher" {
		t.Fatalf("output = %q, err = %v", got, err)
	}
	if cmd.ProjectDir != "" || cmd.EditorPath != "" || cmd.LibPath != "" {
		t.Fatalf("legacy setup ran: project=%q cmd=%q lib=%q", cmd.ProjectDir, cmd.EditorPath, cmd.LibPath)
	}
}

func TestValidateBuildLauncherArgs(t *testing.T) {
	if err := validateBuildLauncherArgs(ExtraArgs{Build: "normal", Mode: "none", Target: "esp32"}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		args ExtraArgs
	}{
		{name: "arch", args: ExtraArgs{Arch: "arm64"}},
		{name: "tags", args: ExtraArgs{Tags: "custom_tag"}},
		{name: "servermode", args: ExtraArgs{ServerMode: true}},
		{name: "build", args: ExtraArgs{Build: "fast"}},
		{name: "mode", args: ExtraArgs{Mode: "minigame"}},
		{name: "target", args: ExtraArgs{Target: "web"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateBuildLauncherArgs(test.args)
			if err == nil || !strings.Contains(err.Error(), "not supported") || !strings.Contains(err.Error(), "-"+test.name) {
				t.Fatalf("validateBuildLauncherArgs(%s) error = %v", test.name, err)
			}
		})
	}
}

func TestBuildLauncherRejectsPositionalArgs(t *testing.T) {
	setTestCommandLine(t, "spx", "buildlauncher", "extra")

	err := (&CmdTool{}).RunCmd("spx", ".spx", "test", embed.FS{}, "", "project")
	if err == nil || !strings.Contains(err.Error(), "unexpected positional arguments") {
		t.Fatalf("positional argument error = %v", err)
	}
}

func TestBuildLauncherBuildFlags(t *testing.T) {
	if got := buildLauncherBuildFlags(ExtraArgs{Verbose: true}); len(got) != 1 || got[0] != "-v=true" {
		t.Fatalf("verbose build flags = %#v", got)
	}
	if got := buildLauncherBuildFlags(ExtraArgs{}); got != nil {
		t.Fatalf("default build flags = %#v, want nil", got)
	}
}

func TestLoadLauncherProject(t *testing.T) {
	const (
		sprite   = "class -embed *.spx SpriteImpl\n" + launcherTestPack
		actor    = "class -embed *.actor SpriteImpl\n" + launcherTestPack
		wildcard = "project *.spx Game " + spxModulePath + " math\n"
		world    = "project main.world Game " + spxModulePath + " math\n"
		tagged   = "project main_game.gox Game " + spxModulePath + " math\n"
		other    = "project *.gmx App example.com/other\n"
	)
	for _, tt := range []struct {
		name, metadata      string
		sources             []string
		wantFile, wantError string
	}{
		{"ExplicitEntry", launcherTestMetadata, []string{"Hero.spx", "main.spx"}, "main.spx", ""},
		{"WildcardEntry", wildcard + actor, []string{"Game.spx", "Hero.actor"}, "Game.spx", ""},
		{"SharedExtension", wildcard + sprite, []string{"Hero.spx", "main.spx"}, "main.spx", ""},
		{"SpxWorkClass", world + sprite, []string{"Hero.spx", "main.world"}, "main.world", ""},
		{"TaggedEntry", tagged + sprite, []string{"Hero.spx", "main_game.gox"}, "main_game.gox", ""},
		{"SourceExtensions", launcherTestProject + actor, []string{"Hero.actor", "Info.gox", "Other_tool.gox", "helper.gop", "helper.xgo", "main.spx"}, "main.spx", ""},
		{"OtherProject", other + launcherTestMetadata, []string{"main.spx"}, "main.spx", ""},
		{"LastProjectWins", launcherTestMetadata + wildcard + actor, []string{"Game.spx"}, "Game.spx", ""},
		{"UnknownDirective", launcherTestMetadata + "unknown directive\n", []string{"main.spx"}, "main.spx", ""},

		{"InvalidMetadata", "class\n", nil, "", "parse project metadata"},
		{"InvalidAutoLambda", launcherTestMetadata + "autolambda (\n\tonStart(\n)\n", nil, "", "parse project metadata"},
		{"NoSpxProject", "xgo 1.8.0\n", nil, "", "no .spx project"},
		{"ReassignedEntry", tagged + sprite + other + "class *_game.gox Other\n", []string{"main_game.gox"}, "", "no .spx project"},
		{"MissingPack", launcherTestProject + "class -embed *.spx SpriteImpl\n", []string{"main.spx"}, "", "must declare 'pack <directory> <indexfile>'"},

		{"MissingEntry", launcherTestMetadata, nil, "", "no project file matching"},
		{"MissingExplicitEntry", launcherTestProject + actor, []string{"Game.spx"}, "", "no project file matching \"main.spx\""},
		{"IgnoredEntry", wildcard + actor, []string{"_ignored.spx"}, "", "no project file matching"},
		{"WorkClassOnly", launcherTestMetadata, []string{"Hero.spx"}, "", "no project file matching"},
		{"MultipleEntries", wildcard + actor, []string{"First.spx", "Second.spx"}, "", "multiple project files"},
		{"MultipleWithMain", wildcard + actor, []string{"Extra.spx", "main.spx"}, "", "multiple project files"},
		{"MultipleWithExplicitEntry", launcherTestProject + actor, []string{"Extra.spx", "main.spx"}, "", "multiple project files"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			metadataFile := filepath.Join(root, "gox.mod")
			writeCommandTestFile(t, metadataFile, tt.metadata)
			writeCommandTestFile(t, filepath.Join(root, "notes.txt"), "notes")
			writeCommandTestFile(t, filepath.Join(root, "Other.gmx"), "other framework")
			var wantSources []string
			for _, name := range tt.sources {
				path := filepath.Join(root, name)
				writeCommandTestFile(t, path, "onStart => {}\n")
				wantSources = append(wantSources, path)
			}
			got, err := loadLauncherProject(root, root)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("loadLauncherProject error = %v, want %q", err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.dir != root || got.file != filepath.Join(root, tt.wantFile) || got.metadataFile != metadataFile ||
				got.packDir != "assets" || got.packIndex != "index.json" {
				t.Fatalf("launcher project = %+v", got)
			}
			if !slices.Equal(got.sourceFiles, wantSources) {
				t.Fatalf("source files = %q, want %q", got.sourceFiles, wantSources)
			}
		})
	}
}

func TestLoadLauncherProjectRejectsInvalidFiles(t *testing.T) {
	for _, kind := range []string{
		"MissingMetadata",
		"InvalidPreferredMetadata",
		"MetadataDirectory",
		"MetadataSymlink",
		"SourceDirectory",
		"SourceSymlink",
		"MissingSourceDirectory",
	} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			projectDir := root
			metaPath := filepath.Join(root, "gox.mod")
			writeCommandTestFile(t, metaPath, launcherTestMetadata)
			writeCommandTestFile(t, filepath.Join(root, "main.spx"), "onStart => {}\n")
			want := "not a regular non-symlink file"
			switch kind {
			case "MissingMetadata":
				if err := os.Remove(metaPath); err != nil {
					t.Fatal(err)
				}
				want = "no gox.mod or gop.mod"
			case "InvalidPreferredMetadata":
				writeCommandTestFile(t, metaPath, "class\n")
				writeCommandTestFile(t, filepath.Join(root, "gop.mod"), launcherTestMetadata)
				want = "parse project metadata"
			case "MetadataDirectory", "MetadataSymlink":
				if err := os.Remove(metaPath); err != nil {
					t.Fatal(err)
				}
				if kind == "MetadataDirectory" {
					if err := os.Mkdir(metaPath, 0o755); err != nil {
						t.Fatal(err)
					}
				} else {
					writeCommandTestFile(t, filepath.Join(root, "metadata"), launcherTestMetadata)
					if err := os.Symlink("metadata", metaPath); err != nil {
						t.Skipf("symlinks unavailable: %v", err)
					}
				}
			case "SourceDirectory":
				if err := os.Mkdir(filepath.Join(root, "Hero.spx"), 0o755); err != nil {
					t.Fatal(err)
				}
			case "SourceSymlink":
				if err := os.Symlink("main.spx", filepath.Join(root, "Hero.spx")); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			case "MissingSourceDirectory":
				projectDir = filepath.Join(root, "missing")
				want = "read project directory"
			}
			if _, err := loadLauncherProject(root, projectDir); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("loadLauncherProject error = %v, want %q", err, want)
			}
		})
	}
}

func TestLauncherProjectVerifyMetadata(t *testing.T) {
	root := t.TempDir()
	legacy := filepath.Join(root, "gop.mod")
	writeCommandTestFile(t, legacy, launcherTestMetadata)
	writeCommandTestFile(t, filepath.Join(root, "main.spx"), "onStart => {}\n")
	project, err := loadLauncherProject(root, root)
	if err != nil {
		t.Fatal(err)
	}
	if project.metadataFile != legacy {
		t.Fatalf("metadata file = %q, want %q", project.metadataFile, legacy)
	}
	if err := project.verifyMetadata(); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(legacy); err != nil {
		t.Fatal(err)
	}
	if err := project.verifyMetadata(); err == nil || !strings.Contains(err.Error(), "no gox.mod or gop.mod") {
		t.Fatalf("verifyMetadata after gop.mod disappeared = %v, want missing metadata", err)
	}

	// Identical contents isolate the change in file precedence.
	writeCommandTestFile(t, legacy, launcherTestMetadata)
	writeCommandTestFile(t, filepath.Join(root, "gox.mod"), launcherTestMetadata)
	if err := project.verifyMetadata(); err == nil || !strings.Contains(err.Error(), "project metadata changed") {
		t.Fatalf("verifyMetadata after gox.mod appeared = %v, want metadata change", err)
	}
}

func TestBuildLauncherFailureDoesNotPublishOutput(t *testing.T) {
	for _, scenario := range []string{
		"BuilderFailure",
		"MetadataChanged",
		"MissingStage",
		"PortableConfig",
		"ProtectedOutput",
		"ProtectedLegacyMetadata",
		"InvalidProject",
		"MissingGo",
	} {
		t.Run(scenario, func(t *testing.T) {
			root := t.TempDir()
			writeCommandTestFile(t, filepath.Join(root, "go.mod"), "module example.com/game\n\ngo 1.25.0\n\nrequire github.com/goplus/spx/v4 v4.0.0\nreplace github.com/goplus/spx/v4 => "+filepath.ToSlash(findSPXRoot(t))+"\n")
			writeCommandTestFile(t, filepath.Join(root, "gox.mod"), launcherTestMetadata)
			writeCommandTestFile(t, filepath.Join(root, "main.spx"), "onStart => {}\n")
			output := filepath.Join(root, "launcher")
			writeCommandTestFile(t, output, "old launcher")
			t.Setenv("GOWORK", "off")
			t.Setenv("GOFLAGS", "-mod=mod")
			setTestCommandLine(t, "spx", "buildlauncher")
			if err := flag.CommandLine.Parse(nil); err != nil {
				t.Fatal(err)
			}
			cmd := &CmdTool{}
			called := false
			cmd.launcherBuilder = func(ctx context.Context, cfg launchpack.Config) (launchpack.Result, error) {
				called = true
				switch scenario {
				case "BuilderFailure":
					return launchpack.Result{}, errors.New("compiler failed")
				case "MetadataChanged":
					writeCommandTestFile(t, filepath.Join(root, "gox.mod"), launcherTestMetadata+"import words strings\n")
					return launchpack.Result{}, cfg.VerifyGraph(ctx)
				}
				return launchpack.Result{}, nil
			}
			want := ""
			switch scenario {
			case "BuilderFailure":
				want = "compiler failed"
			case "MetadataChanged":
				want = "project metadata changed"
			case "MissingStage":
				want = "inspect staged output"
			case "PortableConfig":
				writeCommandTestFile(t, filepath.Join(root, ".config"), "{")
				want = "portable config"
			case "ProtectedOutput":
				output = filepath.Join(root, "main.spx")
				want = "source extension"
			case "ProtectedLegacyMetadata":
				output = filepath.Join(root, "gop.mod")
				writeCommandTestFile(t, output, "legacy metadata")
				want = "must not overwrite build input"
			case "InvalidProject":
				root = filepath.Join(root, "missing")
				want = "project path"
			case "MissingGo":
				t.Setenv("PATH", t.TempDir())
				want = "Go command"
			}
			cmd.Args = ExtraArgs{Path: root, Output: output}
			before := readTestFile(t, output)
			if err := cmd.runBuildLauncher(); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("buildlauncher error = %v, want %q", err, want)
			}
			if called != (scenario == "BuilderFailure" || scenario == "MetadataChanged" || scenario == "MissingStage") {
				t.Fatalf("builder called = %v for %s", called, scenario)
			}
			if got := readTestFile(t, output); got != before {
				t.Fatalf("failure replaced output: %q, want %q", got, before)
			}
			entries, err := filepath.Glob(filepath.Join(filepath.Dir(output), ".*.spx-launchpack-*"))
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Fatalf("failed build retained staging paths: %q", entries)
			}
		})
	}
}

func findSPXRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "cmd", "ispxnative", "main.go")); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("SPX source root not found")
		}
		dir = parent
	}
}

func TestBuildLauncherSelectsRegisteredSourceRuntime(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, home)
	}
	for _, key := range []string{"SPX_BIN", "SPX_RUNTIME_LOCAL_MANIFEST", "SPX_RUNTIME_ASSET_DIR"} {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOWORK", "off")
	t.Setenv("SPX_RUNTIME_OFFLINE", "1")
	setTestCommandLine(t, "spx", "buildlauncher")

	root, err := canonicalDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, "source")
	writeCommandTestFile(t, filepath.Join(source, "go.mod"), "module "+spxModulePath+"\n")
	writeCommandTestFile(t, filepath.Join(source, "cmd/ispxnative/main.go"), "package main\n")
	game := t.TempDir()
	writeCommandTestFile(t, filepath.Join(game, "go.mod"), "module example.com/game\n\ngo 1.25.0\nrequire "+spxModulePath+" v4.0.0\nreplace "+spxModulePath+" => \""+filepath.ToSlash(source)+"\"\n")
	writeCommandTestFile(t, filepath.Join(game, "gox.mod"), launcherTestMetadata)
	writeCommandTestFile(t, filepath.Join(game, "main.spx"), "onStart => {}\n")

	spec, err := release.HostRuntimeSpecFor(release.DefaultRuntimeLock(), runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	custom := filepath.Join(root, "custom bin")
	other := filepath.Join(root, "other")
	for bin, label := range map[string]string{spxpath.WorktreeBin(source): "source", custom: "custom", other: "other"} {
		writeCommandTestFile(t, filepath.Join(bin, spec.RuntimeName), label+" engine")
		writeCommandTestFile(t, filepath.Join(bin, spec.PackName), label+" pack")
	}
	cli := spxpath.Executable(custom, "spx")
	if err := os.WriteFile(cli, []byte("spx"), 0o755); err != nil {
		t.Fatal(err)
	}
	registry, err := spxlink.Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(source, custom); err != nil {
		t.Fatal(err)
	}
	selected, err := registry.Resolve(game, game, os.Getenv("SPX_BIN"))
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Dir(selected)
	for _, tc := range []struct {
		name, bin string
		override  *string
		want      string
	}{
		{"matched registration", bin, nil, "custom"},
		{"empty SPX_BIN", bin, new(""), "custom"},
		{"different installation", other, nil, "source"},
		{"explicit SPX_BIN", bin, new(other), "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.override != nil {
				t.Setenv("SPX_BIN", *tc.override)
			}
			before, present := os.LookupEnv("SPX_BIN")
			cmd := &CmdTool{BinDir: tc.bin, Args: ExtraArgs{Path: game, Output: filepath.Join(t.TempDir(), "game")}}
			cmd.launcherBuilder = func(ctx context.Context, cfg launchpack.Config) (launchpack.Result, error) {
				cfg.RuntimeCacheRoot = t.TempDir()
				assets, err := launchpack.AcquireRuntimeAssets(ctx, cfg)
				if err != nil {
					t.Fatal(err)
				}
				defer assets.Cleanup()
				if got := readTestFile(t, assets.EnginePath); got != tc.want+" engine" {
					t.Fatalf("engine = %q", got)
				}
				if got := readTestFile(t, assets.PackPath); got != tc.want+" pack" {
					t.Fatalf("pack = %q", got)
				}
				return launchpack.Result{}, os.WriteFile(cfg.Output, []byte("launcher"), 0o755)
			}
			if err := cmd.runBuildLauncher(); err != nil {
				t.Fatal(err)
			}
			if got, set := os.LookupEnv("SPX_BIN"); set != present || got != before {
				t.Fatalf("changed process SPX_BIN to %q", got)
			}
		})
	}
}
