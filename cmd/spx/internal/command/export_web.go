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

package command

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/goplus/spx/v4/cmd/spx/internal/pack"
	"github.com/goplus/spx/v4/cmd/spx/internal/util"
	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
)

const (
	webExportPresetName = "Web"
	webPlatformTemplate = "template/platform/web"
)

// webRuntime describes the installed inputs shared by runweb and Web exports.
type webRuntime struct {
	mode           string
	templateDir    string
	interpreterDir string
	wasmPath       string
}

func (cmd *CmdTool) webRuntime(mode string) webRuntime {
	return webRuntime{
		mode:           mode,
		templateDir:    spxpath.WebRuntimeDir(cmd.BinDir, cmd.Version, mode),
		interpreterDir: filepath.Join(cmd.BinDir, "ispx"),
		wasmPath:       filepath.Join(cmd.BinDir, "ispx.wasm"),
	}
}

func (r webRuntime) checkEngine() error {
	return spxpath.CheckWebRuntime(r.templateDir)
}

func (r webRuntime) checkInterpreter() error {
	files := spxpath.BrowserFiles(r.interpreterDir, r.mode)
	return spxpath.CheckRuntimeFiles(append([]string{r.wasmPath}, files...)...)
}

type minigamePaths struct {
	engineDir string
	jsDir     string
	rawWebDir string
}

// ExportTemplateWeb exports the web template project.
func (cmd *CmdTool) ExportTemplateWeb() error {
	if err := cmd.configureWebTemplate(); err != nil {
		return err
	}
	targetDir := filepath.Join(cmd.ProjectDir, ".builds", "webi")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}
	targetPath := filepath.Join(targetDir, "engine.html")
	os.Remove(filepath.Join(cmd.ProjectDir, "gdspx.gdextension"))
	os.Remove(filepath.Join(cmd.ProjectDir, ".godot", "extension_list.cfg"))
	return util.RunCommandInDir(cmd.ProjectDir, cmd.EditorPath, "--headless", "--quit", "--recovery-mode", "--path", cmd.ProjectDir, "--export-debug", webExportPresetName, targetPath)
}

// Pin the generated preset to this installation before Godot can select a
// different worktree's template from the user-wide export directory.
func (cmd *CmdTool) configureWebTemplate() error {
	mode := cmd.Args.Mode
	if mode == "" || mode == "none" {
		mode = webmode.Normal
	}
	spec, err := webmode.Lookup(mode)
	if err != nil {
		return err
	}
	template := spec.TemplatePath(cmd.BinDir, cmd.Version)
	if err := spxpath.CheckRuntimeFiles(template); err != nil {
		return fmt.Errorf("check Web template (run 'make setup-web MODE=%s'): %w", mode, err)
	}

	path := filepath.Join(cmd.ProjectDir, "export_presets.cfg")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	content := string(data)
	const key = "custom_template/debug"
	option, ok := findExportPresetOption(content, webExportPresetName, key)
	if !ok {
		return fmt.Errorf("%s: missing Web preset option %s", path, key)
	}
	value := strconv.Quote(filepath.ToSlash(template))
	content = content[:option.start] + value + content[option.start+len(option.value):]
	return os.WriteFile(path, []byte(content), 0o644)
}

// ExportWeb exports the project for the standard web runtime.
func (cmd *CmdTool) ExportWeb() error {
	return cmd.exportWebMode(webmode.Normal)
}

// ExportMinigame exports the project for the minigame runtime.
func (cmd *CmdTool) ExportMinigame() error {
	if err := cmd.exportWebMode(webmode.Minigame); err != nil {
		return err
	}
	cmd.openWeChatDevTools(cmd.WebDir)
	return nil
}

func (cmd *CmdTool) prepareMinigame() error {
	buildMode := cmd.Args.Build
	paths, err := cmd.prepareMinigameWorkspace()
	if err != nil {
		return err
	}
	if err := cmd.prepareMinigameEngineAssets(paths, buildMode); err != nil {
		return err
	}
	return cmd.finalizeMinigameJS(paths, buildMode != "fast")
}

// ExportMiniprogram exports the project for the mini program runtime.
func (cmd *CmdTool) ExportMiniprogram() error {
	return cmd.exportWebMode(webmode.Miniprogram)
}

func (cmd *CmdTool) copyWebOverlay(mode, destination string) error {
	source := webPlatformTemplate + mode
	if err := util.CopyDir(cmd.PlatformFS, source, destination, true); err != nil {
		return fmt.Errorf("failed to copy web overlay %s: %w", source, err)
	}
	return nil
}

func (r webRuntime) validate() error {
	if err := r.checkEngine(); err != nil {
		return fmt.Errorf("check Web engine (run 'make setup-web MODE=%s'): %w", r.mode, err)
	}
	if err := r.checkInterpreter(); err != nil {
		return fmt.Errorf("check Web interpreter (run 'make build-wasm'): %w", err)
	}
	return nil
}

func (cmd *CmdTool) buildWebBundle(mode string) error {
	assets := cmd.webRuntime(mode)
	if err := assets.validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(cmd.WebDir, 0o755); err != nil {
		return fmt.Errorf("failed to create web export directory: %w", err)
	}
	if err := fileutil.CopyDir(assets.templateDir, cmd.WebDir); err != nil {
		return fmt.Errorf("copy Web engine: %w", err)
	}
	if err := os.Rename(filepath.Join(cmd.WebDir, "engine.html"), filepath.Join(cmd.WebDir, "index.html")); err != nil {
		return fmt.Errorf("failed to rename web entry page: %w", err)
	}
	if err := fileutil.CopyDir(assets.interpreterDir, cmd.WebDir); err != nil {
		return fmt.Errorf("failed to copy interpreter web runtime from %s: %w", assets.interpreterDir, err)
	}

	if err := cmd.copyWebOverlay("", cmd.WebDir); err != nil {
		return err
	}

	if err := pack.PackProject(cmd.TargetDir, filepath.Join(cmd.WebDir, "game.zip")); err != nil {
		return err
	}
	if err := assets.copyWasm(cmd.WebDir); err != nil {
		return err
	}
	if mode == webmode.Minigame {
		return cmd.prepareMinigame()
	}
	if err := cmd.copyWebOverlay(mode, cmd.WebDir); err != nil {
		return err
	}
	if mode == webmode.Miniprogram {
		return os.RemoveAll(filepath.Join(cmd.WebDir, "lab"))
	}
	return nil
}

func (r webRuntime) copyWasm(dir string) error {
	dst := filepath.Join(dir, "ispx.wasm")
	if err := fileutil.CopyFile(r.wasmPath, dst); err != nil {
		return fmt.Errorf("failed to copy interpreter wasm from %s: %w", r.wasmPath, err)
	}
	// Minigames either use raw WASM or recompress it during preparation.
	if src := r.wasmPath + ".br"; r.mode != webmode.Minigame && util.IsFileExist(src) {
		if err := fileutil.CopyFile(src, dst+".br"); err != nil {
			return fmt.Errorf("failed to copy compressed ispx wasm from %s: %w", src, err)
		}
	} else if err := os.Remove(dst + ".br"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove stale compressed wasm: %w", err)
	}
	return nil
}

func (cmd *CmdTool) prepareMinigameWorkspace() (minigamePaths, error) {
	paths := minigamePaths{
		engineDir: filepath.Join(cmd.WebDir, "engine"),
		jsDir:     filepath.Join(cmd.WebDir, "js"),
		rawWebDir: cmd.WebDir + "_bck",
	}
	if err := os.Rename(cmd.WebDir, paths.rawWebDir); err != nil {
		return minigamePaths{}, fmt.Errorf("failed to backup web directory: %w", err)
	}

	if err := cmd.copyWebOverlay(webmode.Minigame, cmd.WebDir); err != nil {
		return minigamePaths{}, err
	}
	for _, dir := range []string{paths.engineDir, paths.jsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return minigamePaths{}, fmt.Errorf("failed to create %s: %w", dir, err)
		}
	}
	return paths, nil
}

func (cmd *CmdTool) prepareMinigameEngineAssets(paths minigamePaths, buildMode string) error {
	wasmNames := []string{"engine.wasm", "ispx.wasm"}
	if buildMode == "fast" {
		for _, name := range wasmNames {
			source := filepath.Join(paths.rawWebDir, name)
			if err := os.Rename(source, filepath.Join(paths.engineDir, name)); err != nil {
				return fmt.Errorf("failed to move %s: %w", source, err)
			}
		}
	} else {
		if _, err := exec.LookPath("brotli"); err != nil {
			return fmt.Errorf("error: brotli is not installed")
		}

		for _, name := range wasmNames {
			source := filepath.Join(paths.rawWebDir, name)
			logInfof("Compressing %s", source)
			if err := exec.Command("brotli", "-f", "-q", "11", source).Run(); err != nil {
				return fmt.Errorf("failed to compress %s: %w", source, err)
			}
		}
		if err := cmd.moveFilesByPattern(paths.rawWebDir, paths.engineDir, "*.br"); err != nil {
			return fmt.Errorf("failed to move br files: %w", err)
		}
	}

	if err := cmd.moveFilesByPattern(paths.rawWebDir, paths.engineDir, "*.zip"); err != nil {
		return fmt.Errorf("failed to move zip files: %w", err)
	}
	return nil
}

func (cmd *CmdTool) finalizeMinigameJS(paths minigamePaths, isCompressed bool) error {
	if err := cmd.moveFilesByPattern(paths.rawWebDir, paths.jsDir, "*.js"); err != nil {
		return fmt.Errorf("failed to move js files: %w", err)
	}
	if err := cmd.mergeJSFiles(paths.jsDir, isCompressed); err != nil {
		return fmt.Errorf("failed to merge JS files: %w", err)
	}
	if err := os.RemoveAll(paths.rawWebDir); err != nil {
		return fmt.Errorf("failed to remove raw web directory: %w", err)
	}
	return nil
}

func (cmd *CmdTool) openWeChatDevTools(workDir string) {
	if wechatDevTools := os.Getenv("WECHAT_DEV_TOOLS"); wechatDevTools != "" {
		projectDir := cmd.TargetDir
		if !filepath.IsAbs(wechatDevTools) {
			wechatDevTools = filepath.Join(projectDir, wechatDevTools)
		}
		logInfof("Opening WeChat DevTools for %s", workDir)
		execCmd := exec.Command(filepath.Join(wechatDevTools, "cli"), "open", "--project", workDir, "-y")
		execCmd.Dir = projectDir
		execCmd.Run()
		return
	}
	logWarnf("WECHAT_DEV_TOOLS is not set; open the project manually: %s", workDir)
}

// moveFilesByPattern moves matching files.
func (cmd *CmdTool) moveFilesByPattern(srcDir, dstDir, pattern string) error {
	if _, err := filepath.Match(pattern, ""); err != nil {
		return err
	}
	entries, err := os.ReadDir(srcDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}

	for _, entry := range entries {
		matched, err := filepath.Match(pattern, entry.Name())
		if err != nil {
			return err
		}
		if !matched {
			continue
		}
		if err := os.Rename(filepath.Join(srcDir, entry.Name()), filepath.Join(dstDir, entry.Name())); err != nil {
			return err
		}
	}

	return nil
}

// mergeJSFiles merges JavaScript files.
func (cmd *CmdTool) mergeJSFiles(jsDir string, isCompressed bool) (err error) {
	jsFiles := []string{"header.js", "engine.js", "go.wasm.exec.js", "game.js"}
	outputFile := filepath.Join(jsDir, "engine_new.js")

	output, err := os.Create(outputFile)
	if err != nil {
		return err
	}
	defer func() {
		if output == nil {
			return
		}
		err = errors.Join(err, output.Close())
	}()

	if _, err := fmt.Fprintf(output, "globalThis['FFI'] = null;\nconst isWasmCompressed = %t;\n\n", isCompressed); err != nil {
		return fmt.Errorf("write merged JS output %s: %w", outputFile, err)
	}

	for _, jsFile := range jsFiles {
		filePath := filepath.Join(jsDir, jsFile)
		file, err := os.Open(filePath)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}

		_, copyErr := io.Copy(output, file)
		if err := errors.Join(copyErr, file.Close()); err != nil {
			return err
		}

		if err := os.Remove(filePath); err != nil {
			return err
		}
	}

	if err = output.Close(); err != nil {
		output = nil
		return fmt.Errorf("closing merged JS output: %w", err)
	}
	output = nil
	return os.Rename(outputFile, filepath.Join(jsDir, "engine.js"))
}
