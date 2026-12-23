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

package workflow

import (
	"cmp"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/engine"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/runtimecmd"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/tool"
	"github.com/goplus/spx/v4/internal/release"
	"github.com/goplus/spx/v4/internal/webserver"
)

type BuildConfig struct {
	Target          string
	Mode            string
	WebLinkOptimize *bool // nil inherits the SPX module profile.
}

type demoOptions struct {
	demoIndex int
	mode      string
	port      int
	watch     bool
	movie     string
}

const (
	defaultAPKProjectDir      = "tutorial/00-Hello"
	defaultTemplateProjectDir = "cmd/spx/template/project"
)

func Run(args []string) error {
	run, err := parseCommand(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}
	return run(shared.CommandRunner{RepoRoot: root})
}

func parseCommand(args []string) (func(shared.WorkflowRunner) error, error) {
	if len(args) == 0 {
		printWorkflowUsage()
		return nil, shared.ErrUsage
	}
	name, args := args[0], args[1:]
	command := "workflow " + name
	switch name {
	case "install-apk":
		dir, err := parseProjectDir(command, args, "project-dir", defaultAPKProjectDir, "project directory used for exportapk --install")
		return dir.installAPK, err
	case "open-template-editor":
		dir, err := parseProjectDir(command, args, "template-dir", defaultTemplateProjectDir, "template project directory to open in the editor")
		return dir.openTemplateEditor, err
	case "run-demo":
		demo, err := parseDemoArgs(args)
		return demo.run, err
	case "list-demos":
		return listDemos, shared.ParseNoArgs(command, args, os.Stderr)
	case "stop-web":
		fs := flag.NewFlagSet(command, flag.ContinueOnError)
		all := fs.Bool("all", false, "stop Web previews across all worktrees")
		return func(r shared.WorkflowRunner) error { return r.StopWebServers(*all) }, shared.ParseFlags(fs, args)
	case "help", "-h", "--help":
		printWorkflowUsage()
		return nil, flag.ErrHelp
	default:
		printWorkflowUsage()
		return nil, fmt.Errorf("unknown workflow command %q", name)
	}
}

func Build(cfg BuildConfig, runner shared.ScriptRunner) error {
	cfg, err := NormalizeBuildConfig(cfg)
	if err != nil {
		return err
	}
	switch cfg.Target {
	case "dev":
		return buildDev(cfg, runner)
	case "editor":
		return engine.BuildEngine(engine.BuildConfig{Target: "editor"}, runner.RepoRootDir())
	case "android", "ios":
		return engine.BuildEngine(engine.BuildConfig{Target: "template", Platform: cfg.Target}, runner.RepoRootDir())
	case "desktop", "web":
		if err := tool.InstallTools(tool.InstallConfig{}, runner); err != nil {
			return err
		}
		if cfg.Target == "web" {
			return buildWeb(cfg, runner)
		}
		return buildHostRuntime(runner)
	default:
		return fmt.Errorf("unsupported build target: %s", cfg.Target)
	}
}

// NormalizeBuildConfig validates build options and supplies the default Web mode.
func NormalizeBuildConfig(cfg BuildConfig) (BuildConfig, error) {
	switch cfg.Target {
	case "dev", "web":
		cfg.Mode = cmp.Or(cfg.Mode, webmode.Normal)
		if err := webmode.Validate(cfg.Mode); err != nil {
			return BuildConfig{}, err
		}
	case "editor", "desktop", "android", "ios":
		if cfg.WebLinkOptimize != nil {
			return BuildConfig{}, errors.New("--web-link-optimize is only supported by build dev and build web")
		}
		if cfg.Mode != "" {
			return BuildConfig{}, errors.New("--mode is only supported by build dev and build web")
		}
	default:
		return BuildConfig{}, fmt.Errorf("unsupported build target: %s", cfg.Target)
	}
	return cfg, nil
}

func printWorkflowUsage() {
	fmt.Fprintln(os.Stderr, `Usage: buildctl workflow <install-apk|list-demos|open-template-editor|run-demo|stop-web> [options]

Commands:
  install-apk           Export and install an Android APK for a project
  list-demos            Print tutorial demo directories with their indexes
  open-template-editor  Open the template project directly in the Godot editor
  run-demo              Run a tutorial demo in local/native/web modes
  stop-web              Stop Web previews in this worktree (--all for every worktree)`)
}

type projectDir string

func parseProjectDir(command string, args []string, option, defaultDir, description string) (projectDir, error) {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	dir := fs.String(option, defaultDir, description)
	if err := shared.ParseFlags(fs, args); err != nil {
		return "", err
	}
	if *dir == "" {
		return "", fmt.Errorf("--%s must not be empty", option)
	}
	return projectDir(*dir), nil
}

func parseDemoArgs(args []string) (demoOptions, error) {
	var cfg demoOptions

	fs := flag.NewFlagSet("workflow run-demo", flag.ContinueOnError)
	fs.IntVar(&cfg.demoIndex, "demo-index", 0, "1-based index under tutorial/")
	fs.StringVar(&cfg.mode, "mode", "run", "demo mode: editor, run, runnative, rune, or web")
	webserver.RegisterPort(fs, &cfg.port)
	fs.BoolVar(&cfg.watch, "watch", false, "reload the Web preview after edits")
	fs.StringVar(&cfg.movie, "movie", "false", "movie flag passed through to spx native/editor modes")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "Usage: buildctl workflow run-demo --demo-index N [--mode editor|run|runnative|rune|web] [--port 8106] [--watch] [--movie false]")
	}

	if err := shared.ParseFlags(fs, args); err != nil {
		return demoOptions{}, err
	}
	if cfg.demoIndex <= 0 {
		return demoOptions{}, errors.New("--demo-index must be greater than 0")
	}
	if cfg.watch && cfg.mode != "web" {
		return demoOptions{}, errors.New("--watch requires --mode web")
	}
	switch cfg.mode {
	case "editor", "run", "runnative", "rune", "web":
	default:
		return demoOptions{}, fmt.Errorf("unsupported demo mode: %s", cfg.mode)
	}
	return cfg, nil
}

func buildWeb(cfg BuildConfig, runner shared.ScriptRunner) error {
	if err := engine.BuildEngine(engine.BuildConfig{
		Target:          "template",
		Platform:        "web",
		Mode:            cfg.Mode,
		WebLinkOptimize: cfg.WebLinkOptimize,
	}, runner.RepoRootDir()); err != nil {
		return err
	}
	return runtimecmd.ExportWebTemplate(cfg.Mode, runner)
}

func buildHostRuntime(runner shared.ScriptRunner) error {
	if err := engine.BuildEngine(engine.BuildConfig{Target: "template"}, runner.RepoRootDir()); err != nil {
		return err
	}
	return runtimecmd.ExportPack(runner)
}

func buildDev(cfg BuildConfig, runner shared.ScriptRunner) error {
	printWorkflowStep(1, "Build host editor and test SPX module")
	if err := engine.BuildEngine(engine.BuildConfig{Target: "editor", TestModule: true}, runner.RepoRootDir()); err != nil {
		return err
	}

	printWorkflowStep(2, "Build host runtime template and export pack")
	if err := buildHostRuntime(runner); err != nil {
		return err
	}

	printWorkflowStep(3, "Build web template and export assets")
	if err := buildWeb(cfg, runner); err != nil {
		return err
	}

	printWorkflowStep(4, "Install spx toolchain and web runtime")
	if err := tool.InstallTools(tool.InstallConfig{Web: true}, runner); err != nil {
		return err
	}

	fmt.Println("Build complete. Run a demo with: make run DEMO_INDEX=N")
	return nil
}

func listDemos(runner shared.WorkflowRunner) error {
	demos, err := runner.ListDemoDirs()
	if err != nil {
		return err
	}
	for i, demo := range demos {
		fmt.Printf("%d: %s\n", i+1, demo)
	}
	return nil
}

func (cfg demoOptions) run(runner shared.WorkflowRunner) error {
	demos, err := runner.ListDemoDirs()
	if err != nil {
		return err
	}
	if cfg.demoIndex < 1 || cfg.demoIndex > len(demos) {
		return fmt.Errorf("demo-index %d out of range (have %d demos)", cfg.demoIndex, len(demos))
	}

	demo := demos[cfg.demoIndex-1]
	fmt.Printf("Demo #%d (%s): %s\n", cfg.demoIndex, cfg.mode, demo)
	args := []string{cfg.mode, "-movie=" + cfg.movie}
	if cfg.mode == "web" {
		args = []string{"runweb"}
		if cfg.watch {
			args = append(args, "--watch")
		}
		if cfg.port != 0 {
			args = append(args, "--port", strconv.Itoa(cfg.port))
		}
	}
	return runInstalled(runner, demo, "spx", args...)
}

// Installed tools must never fall through to a different worktree on PATH.
func runInstalled(runner shared.ScriptRunner, dir, name string, args ...string) error {
	bin, err := shared.ResolveBinDir(runner.RepoRootDir())
	if err != nil {
		return err
	}
	err = runner.RunCommand(dir, spxpath.Executable(bin, name), args...)
	if errors.Is(err, os.ErrNotExist) {
		target := "setup"
		if len(args) > 0 && args[0] == "runweb" {
			target = "setup-web"
		}
		return fmt.Errorf("%w (run make %s)", err, target)
	}
	return err
}

func (dir projectDir) resolve(root string) (string, error) {
	path := string(dir)
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("project directory %s: %w", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("project directory is not a directory: %s", path)
	}
	return path, nil
}

func (dir projectDir) installAPK(runner shared.WorkflowRunner) error {
	project, err := dir.resolve(runner.RepoRootDir())
	if err != nil {
		return err
	}
	return runner.RunCommand(filepath.Join("cmd", "spx"), "go", "run", ".", "exportapk", "--install", "--path", project)
}

func (dir projectDir) openTemplateEditor(runner shared.WorkflowRunner) error {
	root := runner.RepoRootDir()
	project, err := dir.resolve(root)
	if err != nil {
		return fmt.Errorf("template %w", err)
	}
	path := filepath.Join(project, "project.godot")
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("template project directory must contain project.godot: %w", err)
	}
	if info.IsDir() {
		return fmt.Errorf("template project path contains a directory named project.godot: %s", path)
	}
	fmt.Println("Opening template project directly:", project)
	return runInstalled(runner, root, "gdspx"+release.DefaultRuntimeLock().RuntimeVersion, "--path", project, "--editor", "--recovery-mode")
}

func printWorkflowStep(step int, label string) {
	fmt.Printf("Step %d/4: %s\n", step, label)
}
