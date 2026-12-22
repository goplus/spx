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
	"path/filepath"
	"runtime"
	"strconv"
	"testing"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
)

func TestDesktopReleasePresetFollowsRuntimeRebuild(t *testing.T) {
	presets := readTestFile(t, filepath.Join("..", "..", "template", "project", "export_presets.cfg"))
	for _, tt := range []struct{ platform, preset, template string }{
		{"linux", "Linux", "linux_release."},
		{"windows", "Win", "windows_release_"},
	} {
		t.Run(tt.platform, func(t *testing.T) {
			root := t.TempDir()
			for _, key := range []string{"HOME", "USERPROFILE", "APPDATA"} {
				t.Setenv(key, root)
			}
			t.Setenv("SPX_PREPARE_FORCE_REFRESH", "0")
			t.Setenv("SPX_BIN", filepath.Join(root, "spx bin"))
			t.Setenv("SPX_MODULE_SRC", "")
			env, err := shared.ResolveBuildEnvironment(root, tt.platform)
			if err != nil {
				t.Fatal(err)
			}
			ext := executableSuffix(tt.platform)
			cmd := &CmdTool{
				ProjectDir:  filepath.Join(root, "project"),
				RuntimePath: filepath.Join(env.BinDir, "gdspxrt"+env.Version+ext),
			}
			writeCommandTestFile(t, cmd.RuntimePath, "installed")
			writeCommandTestFile(t, filepath.Join(env.BinDir, "gdspxrtdbg"+env.Version+ext), "debug")

			// Exercise setup's real shared hard link (or copy) with an isolated HOME.
			cfg := engine.DownloadConfig{Platform: tt.platform, AssetDir: root, SameRunArtifacts: true}
			if err := engine.DownloadEngineAssets(cfg, root); err != nil {
				t.Fatal(err)
			}
			sharedTemplate := filepath.Join(env.TemplateDir, tt.template+env.Arch+ext)
			path := filepath.Join(cmd.ProjectDir, "export_presets.cfg")
			writeCommandTestFile(t, path, presets)
			if err := cmd.configureDesktopTemplate(tt.platform, runtime.GOARCH); err != nil {
				t.Fatal(err)
			}

			// Publish a new template while the project is open, as build-engine does.
			next := cmd.RuntimePath + ".new"
			writeCommandTestFile(t, next, "rebuilt")
			if err := fileutil.ReplaceFile(next, cmd.RuntimePath); err != nil {
				t.Fatal(err)
			}
			if got := readTestFile(t, sharedTemplate); got != "installed" {
				t.Fatalf("modified shared template: %q", got)
			}
			option, ok := findExportPresetOption(readTestFile(t, path), tt.preset, "custom_template/release")
			if !ok {
				t.Fatalf("missing %s release preset", tt.preset)
			}
			template, err := strconv.Unquote(option.value)
			if err != nil {
				t.Fatal(err)
			}
			if template == "" {
				template = sharedTemplate
			}
			if got := readTestFile(t, template); got != "rebuilt" {
				t.Fatalf("release export uses %q from %q, want rebuilt runtime", got, template)
			}
		})
	}
}

func TestDesktopReleasePresetOnlyUpdatesInstalledHost(t *testing.T) {
	const linux = "[preset.2]\nname=\"Linux\"\n[preset.2.options]\ncustom_template/debug=\"debug\"\n"
	const options = "custom_template/release=\"\"\nbinary_format/architecture=\"x86_64\"\n"
	const mac = "[preset.5]\nname=\"Mac\"\n[preset.5.options]\ncustom_template/release=\"macos.zip\"\n"
	const original = linux + options + mac
	cmd := &CmdTool{ProjectDir: t.TempDir(), RuntimePath: filepath.Join(t.TempDir(), "gdspxrt")}
	path := filepath.Join(cmd.ProjectDir, "export_presets.cfg")
	writeCommandTestFile(t, path, original)
	check := func(goos, want string) {
		t.Helper()
		if err := cmd.configureDesktopTemplate(goos, "arm64"); err != nil {
			t.Fatal(err)
		}
		if got := readTestFile(t, path); got != want {
			t.Fatalf("updated %s preset = %q, want %q", goos, got, want)
		}
	}
	check("linux", original)
	writeCommandTestFile(t, cmd.RuntimePath, "runtime")
	check("darwin", original)
	check("linux", linux+"custom_template/release="+strconv.Quote(filepath.ToSlash(cmd.RuntimePath))+
		"\nbinary_format/architecture=\"arm64\"\n"+mac)
}

func TestDesktopReleasePresetRejectsIncompleteTemplate(t *testing.T) {
	cmd := &CmdTool{ProjectDir: t.TempDir(), RuntimePath: filepath.Join(t.TempDir(), "gdspxrt")}
	writeCommandTestFile(t, cmd.RuntimePath, "runtime")
	if err := cmd.configureDesktopTemplate("linux", "amd64"); err == nil {
		t.Fatal("missing export presets accepted")
	}
	const incomplete = "[preset.2]\nname=\"Linux\"\n[preset.2.options]\ncustom_template/release=\"\"\n"
	path := filepath.Join(cmd.ProjectDir, "export_presets.cfg")
	writeCommandTestFile(t, path, incomplete)
	if err := cmd.configureDesktopTemplate("linux", "amd64"); err == nil {
		t.Fatal("missing template architecture accepted")
	}
	if got := readTestFile(t, path); got != incomplete {
		t.Fatalf("partially updated preset: %q", got)
	}
}
