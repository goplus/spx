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

package shared

import (
	"debug/buildinfo"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/release"
)

type BuildEnvironment struct {
	RepoRoot        string
	EngineDir       string
	SPXModuleSrc    string
	BinDir          string
	Version         string
	GodotRepository string
	GodotRef        string
	GodotCommit     string
	EngineVersion   string
	TemplateDir     string
	Platform        string
	Arch            string
}

func CurrentBinDir() (string, error) {
	root, err := FindRepoRoot()
	if err != nil {
		return "", err
	}
	return ResolveBinDir(root)
}

func ResolveBinDir(repoRoot string) (string, error) {
	override := os.Getenv("SPX_BIN")
	bin, err := spxpath.BinDir(repoRoot, override)
	if err == nil && override != "" && IsDispatcher(spxpath.Executable(bin, "spx")) {
		return "", fmt.Errorf("%s contains the global spx dispatcher; choose a worktree installation", bin)
	}
	return bin, err
}

// IsDispatcher identifies the shared spx launcher by its Go command path.
func IsDispatcher(path string) bool {
	stat, err := os.Lstat(path)
	if err != nil || !stat.Mode().IsRegular() {
		return false
	}
	info, err := buildinfo.ReadFile(path)
	return err == nil && info.Path == "github.com/goplus/spx/v4/internal/cmd/spxlink"
}

func ResolveBuildEnvironment(repoRoot string, requestedPlatform string) (BuildEnvironment, error) {
	runtimeLock := release.DefaultRuntimeLock()
	binDir, err := ResolveBinDir(repoRoot)
	if err != nil {
		return BuildEnvironment{}, err
	}
	engineDir := resolveGodotSrc(repoRoot)
	spxModuleSrc, err := ResolveSPXModuleSource(repoRoot)
	if err != nil {
		return BuildEnvironment{}, err
	}
	arch, err := detectBuildArch()
	if err != nil {
		return BuildEnvironment{}, err
	}

	platform := requestedPlatform
	if platform == "" {
		platform = strings.TrimSpace(os.Getenv("PLATFORM"))
	}
	if platform == "" {
		platform, err = HostPlatform()
		if err != nil {
			return BuildEnvironment{}, err
		}
	}
	if err := ValidateOptionalPlatform(platform); err != nil {
		return BuildEnvironment{}, err
	}

	// Web exports select their own ZIP and never use the user template directory.
	templateDir := binDir
	if platform != "web" {
		templateDir, err = detectGodotTemplateDir(runtimeLock.Godot.Version)
		if err != nil {
			return BuildEnvironment{}, err
		}
	}

	return BuildEnvironment{
		RepoRoot:        repoRoot,
		EngineDir:       engineDir,
		SPXModuleSrc:    spxModuleSrc,
		BinDir:          binDir,
		Version:         runtimeLock.RuntimeVersion,
		GodotRepository: runtimeLock.Godot.Repository,
		GodotRef:        runtimeLock.Godot.Ref,
		GodotCommit:     runtimeLock.Godot.Commit,
		EngineVersion:   runtimeLock.Godot.Version,
		TemplateDir:     templateDir,
		Platform:        platform,
		Arch:            arch,
	}, nil
}

func ShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
}

func (env BuildEnvironment) ShellExports() string {
	lines := []string{
		"export PROJ_DIR=" + ShellQuote(env.RepoRoot),
		"export ENGINE_DIR=" + ShellQuote(env.EngineDir),
		"export GODOT_SRC=" + ShellQuote(env.EngineDir),
		"export SPX_MODULE_SRC=" + ShellQuote(env.SPXModuleSrc),
		"export ENGINE_VERSION=" + ShellQuote(env.EngineVersion),
		"export SPX_BIN=" + ShellQuote(env.BinDir),
		"export VERSION=" + ShellQuote(env.Version),
		"export GODOT_REPOSITORY=" + ShellQuote(env.GodotRepository),
		"export GODOT_REF=" + ShellQuote(env.GodotRef),
		"export GODOT_COMMIT=" + ShellQuote(env.GodotCommit),
		"export TEMPLATE_DIR=" + ShellQuote(env.TemplateDir),
		"export PLATFORM=" + ShellQuote(env.Platform),
		"export ARCH=" + ShellQuote(env.Arch),
	}
	return strings.Join(lines, "\n") + "\n"
}

func resolveGodotSrc(repoRoot string) string {
	rawPath := strings.TrimSpace(os.Getenv("GODOT_SRC"))
	if rawPath == "" {
		rawPath = filepath.Join(repoRoot, "godot")
	}
	if !filepath.IsAbs(rawPath) {
		rawPath = filepath.Join(repoRoot, rawPath)
	}
	return filepath.Clean(rawPath)
}

// HostPlatform names the engine platform that can run tools on this host,
// independent of the requested export target.
func HostPlatform() (string, error) {
	switch runtime.GOOS {
	case "linux":
		return "linux", nil
	case "darwin":
		return "macos", nil
	case "windows":
		return "windows", nil
	default:
		return "", fmt.Errorf("unsupported host OS: %s", runtime.GOOS)
	}
}

func detectBuildArch() (string, error) {
	switch runtime.GOARCH {
	case "amd64":
		return "x86_64", nil
	case "386":
		return "x86_32", nil
	case "arm64":
		return "arm64", nil
	case "arm":
		return "arm32", nil
	default:
		return "", fmt.Errorf("unsupported host architecture: %s", runtime.GOARCH)
	}
}

func detectGodotTemplateDir(engineVersion string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}

	switch runtime.GOOS {
	case "linux":
		return filepath.Join(home, ".local", "share", "godot", "export_templates", engineVersion), nil
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Godot", "export_templates", engineVersion), nil
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData == "" {
			return "", fmt.Errorf("missing APPDATA")
		}
		return filepath.Join(appData, "Godot", "export_templates", engineVersion), nil
	default:
		return "", fmt.Errorf("unsupported host OS: %s", runtime.GOOS)
	}
}
