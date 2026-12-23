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
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/goplus/spx/v4/cmd/spx/internal/runtimeasset"
	"github.com/goplus/spx/v4/cmd/spx/internal/util"
	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/interpsession"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/webserver"
)

func (cmd *CmdTool) RunPackMode(pargs ...string) error {
	return cmd.runInterpretedEngine(cmd.RuntimePath, cmd.LibPath, "native", pargs...)
}

// RunInterpreted runs the project with a prebuilt runtime.
func (cmd *CmdTool) RunInterpreted(pargs ...string) error {
	assets, err := cmd.resolveInterpretedRuntimeAssets()
	if err != nil {
		return err
	}
	cmd.RuntimePath = assets.EnginePath
	return cmd.runInterpretedEngine(assets.EnginePath, assets.BridgePath, "interpreted", pargs...)
}

func (cmd *CmdTool) RunWeb() error {
	if err := cmd.ensureWebRuntime(); err != nil {
		return err
	}
	port, err := cmd.publishPreview()
	if err != nil {
		return err
	}
	url := "http://127.0.0.1:" + strconv.Itoa(port)
	if !cmd.Args.NoBrowser {
		if err := openBrowser(url); err != nil {
			logWarnf("Failed to open browser automatically: %v", err)
		}
	}
	logInfof("Web server running at %s", url)
	if cmd.Args.Watch {
		logInfof("Watching %s for script and asset changes", cmd.TargetDir)
	}
	return nil
}

func (cmd *CmdTool) StopWeb() error {
	project := webserver.Project(cmd.TargetDir)
	lease, err := acquireProjectLock(context.Background(), project)
	if err != nil {
		return err
	}
	defer lease.Close()
	prev, err := cmd.previewState()
	if err != nil {
		return err
	}
	if _, err := webserver.New(runtime.GOOS).For(project).Stop(prev.pid); err != nil {
		return err
	}
	if err := os.Remove(cmd.webServerPIDPath()); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (cmd *CmdTool) runInterpretedEngine(runtimePath, bridgePath, engineKind string, pargs ...string) error {
	roots := cmd.interpretedRoots()
	if err := interpsession.PrepareSession(interpsession.SessionConfig{
		Roots: roots, BridgePath: bridgePath,
	}); err != nil {
		return err
	}

	engineCmd, err := interpsession.PrepareCommand(context.Background(), interpsession.CommandConfig{
		Roots: roots, Executable: runtimePath, Args: pargs, Env: os.Environ(),
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr, PathPolicy: interpsession.ReplacePath,
	})
	if err != nil {
		return err
	}
	if err := engineCmd.Run(); err != nil {
		return fmt.Errorf("%s Engine failed: %w", engineKind, err)
	}
	return nil
}

func (cmd *CmdTool) runtimeNames() (launchpack.RuntimeNames, error) {
	return launchpack.RuntimeNamesFor(cmd.Version, runtime.GOOS, runtime.GOARCH)
}

func (cmd *CmdTool) resolveInterpretedRuntimeAssets() (launchpack.Assets, error) {
	names, err := cmd.runtimeNames()
	if err != nil {
		return launchpack.Assets{}, err
	}
	dir, embedded, err := runtimeasset.Prepare(cmd.Version, names.Engine, names.Pack, names.Bridge)
	if err != nil {
		return launchpack.Assets{}, fmt.Errorf("prepare embedded runtime assets: %w", err)
	}
	if !embedded {
		dir = cmd.BinDir
	}
	assets, err := launchpack.ResolveInstalledRuntime(dir, names)
	if err != nil {
		return launchpack.Assets{}, fmt.Errorf("interpreted runtime assets not available: %w", err)
	}
	return assets, nil
}

func (cmd *CmdTool) runtimeTempDir() string {
	return filepath.Join(cmd.TargetDir, ".temp")
}

func (cmd *CmdTool) interpretedRoots() interpsession.Roots {
	return interpsession.Roots{
		ProjectDir: cmd.TargetDir,
		AssetDir:   filepath.Join(cmd.TargetDir, "assets"),
		SessionDir: cmd.runtimeTempDir(),
	}
}

func (cmd *CmdTool) ensureWebRuntime() error {
	missing := cmd.webRuntime(webmode.Normal).validate()
	if missing == nil {
		return nil
	}
	root := cmd.webSetupRoot()
	if root == "" {
		return missing
	}
	opts := util.CommandOptions{Dir: root, Env: []string{"SPX_BIN=" + cmd.BinDir, "GOWORK=off"}}
	if err := util.ExecCommand(opts, "go", "run", "./internal/cmd/buildctl", "setup", "preview"); err != nil {
		return fmt.Errorf("prepare Web preview in %s: %w (%w)", root, err, missing)
	}
	return nil
}

// Only the installed CLI's checkout can supply build code. An external game
// can use that checkout, but another SPX worktree owns its own installation.
func (cmd *CmdTool) webSetupRoot() string {
	root := spxpath.CheckoutRoot(cmd.BinDir)
	if root == "" || cmd.BinDir != spxpath.WorktreeBin(root) {
		return ""
	}
	if project := cmd.spxRoot(); project != "" && project != root {
		return ""
	}
	// resolveBinDir normally follows the executable. SPX_BIN can override it.
	if os.Getenv("SPX_BIN") != "" {
		cli, err := cliPath()
		if err != nil || filepath.Dir(cli) != cmd.BinDir {
			return ""
		}
	}
	return root
}

// Serialize publication and PID replacement with watch exports and stopweb.
// Browser launchers can block, so open the URL after releasing the lock.
func (cmd *CmdTool) publishPreview() (int, error) {
	lease, err := acquireProjectLock(context.Background(), webserver.Project(cmd.TargetDir))
	if err != nil {
		return 0, err
	}
	defer lease.Close()
	var watchSince int64
	if cmd.Args.Watch {
		// Creating the generated directory changes the project's own timestamp.
		if err := ensureWebDirectory(cmd.ProjectDir); err != nil {
			return 0, err
		}
		watchSince = time.Now().UnixNano()
	}
	if err := cmd.ExportWeb(); err != nil {
		return 0, err
	}
	return cmd.ensureWebServer(watchSince)
}

// The caller holds the project lock through publication and PID replacement.
// A zero start time requests a plain preview.
func (cmd *CmdTool) ensureWebServer(watchSince int64) (int, error) {
	project := webserver.Project(cmd.TargetDir)
	prev, err := cmd.previewState()
	if err != nil {
		return 0, err
	}
	watch := watchSince != 0
	samePort := prev.port != 0 && (cmd.ServerPort == 0 || cmd.ServerPort == prev.port)
	if samePort && prev.watch == watch && prev.belongsTo(project, cmd.BinDir) {
		return prev.port, nil
	}
	server, err := cmd.previewCommand(project, watchSince)
	if err != nil {
		return 0, err
	}
	owner := webserver.New(runtime.GOOS).For(project)
	// Only an explicit port requires stopping the old server before binding.
	if samePort && cmd.ServerPort != 0 {
		if _, err := owner.Stop(prev.pid); err != nil {
			return 0, err
		}
		prev.pid = 0
	}
	port, err := startPreview(server)
	if err != nil {
		return 0, err
	}

	// Leave the running preview in place if the requested port was busy.
	if prev.pid != server.Process.Pid {
		if _, err := owner.Stop(prev.pid); err != nil {
			server.Process.Kill()
			return 0, err
		}
	}
	err = fileutil.WriteFileAtomic(cmd.webServerPIDPath(), func(f *os.File) error {
		_, err := fmt.Fprintln(f, server.Process.Pid, port, watch)
		return err
	}, nil)
	if err != nil {
		server.Process.Kill()
		return 0, fmt.Errorf("failed to record web server pid: %w", err)
	}
	return port, nil
}

func (cmd *CmdTool) previewCommand(project string, watchSince int64) (*exec.Cmd, error) {
	python, err := exec.LookPath("python3")
	if err != nil {
		python, err = exec.LookPath("python")
		if err != nil {
			return nil, errors.New("neither python nor python3 command found in PATH")
		}
	}
	script := filepath.Join(cmd.ProjectDir, ".godot", "gdspx_web_server.py")
	server := exec.Command(python, script, "-r", cmd.WebDir, "-p", strconv.Itoa(cmd.ServerPort))
	if watchSince != 0 {
		cli, err := cmd.watchCLI()
		if err != nil {
			return nil, err
		}
		server.Dir = cmd.TargetDir
		server.Env = append(server.Environ(), "SPX_BIN="+cmd.BinDir)
		server.Args = append(server.Args, "--watch", cli, strconv.FormatInt(watchSince, 10))
	}
	server.Args = append(server.Args, project, webserver.Worktree(cmd.BinDir))
	return server, nil
}

// With SPX_BIN set, go run can start a preview from a temporary executable.
// Keep that exact exporter alongside the Web output, outside the served tree.
func (cmd *CmdTool) watchCLI() (string, error) {
	cli, err := cliPath()
	if err != nil || filepath.Dir(cli) == cmd.BinDir {
		return cli, err
	}
	// A failed switch to another worktree must not replace the active exporter.
	name := fmt.Sprintf("spx-watch-%.8x", sha256.Sum256([]byte(cmd.BinDir)))
	dst := spxpath.Executable(filepath.Dir(cmd.WebDir), name)
	return dst, fileutil.WriteFileAtomic(dst, func(f *os.File) error {
		_, err := (fileutil.StableReader{}).Copy(cli, f)
		return errors.Join(err, f.Chmod(0o700))
	}, nil)
}

type webPreview struct {
	pid, port int
	watch     bool
}

// Reusing a preview or publishing a watch export requires both owners.
// Stopping a preview only requires ownership of the project.
func (p webPreview) belongsTo(project, binDir string) bool {
	return webserver.New(runtime.GOOS).For(project, webserver.Worktree(binDir)).Matches(p.pid)
}

func (cmd *CmdTool) previewState() (webPreview, error) {
	data, err := os.ReadFile(cmd.webServerPIDPath())
	if errors.Is(err, os.ErrNotExist) {
		return webPreview{}, nil
	}
	if err != nil {
		return webPreview{}, fmt.Errorf("failed to read web server pid: %w", err)
	}
	var prev webPreview
	n, err := fmt.Sscan(string(data), &prev.pid, &prev.port, &prev.watch)
	if n == 2 && err == io.EOF {
		err = nil // Pre-watch previews recorded only the PID and port.
	}
	if err != nil || prev.pid <= 0 || prev.port <= 0 || prev.port > 65535 {
		return webPreview{}, nil
	}
	return prev, nil
}

// The server reports its bound port after listen succeeds. Choosing a free
// port in the parent would introduce a race with other concurrent previews.
func startPreview(server *exec.Cmd) (int, error) {
	pipe, err := server.StdoutPipe()
	if err != nil {
		return 0, err
	}
	defer pipe.Close()
	server.Stderr = server.Stdout
	if err := server.Start(); err != nil {
		return 0, fmt.Errorf("error starting server: %w", err)
	}
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(io.LimitReader(pipe, 4096)).ReadString('\n')
		ready <- line
	}()
	return waitForPreview(server, ready, 30*time.Second)
}

func waitForPreview(server *exec.Cmd, ready <-chan string, timeout time.Duration) (int, error) {
	select {
	case line := <-ready:
		msg := strings.TrimSpace(line)
		if port, err := webserver.ParsePort(msg); err == nil {
			go server.Wait()
			return port, nil
		}
		server.Process.Kill()
		err := server.Wait()
		if msg != "" {
			return 0, fmt.Errorf("web server exited early: %s", msg)
		}
		if err != nil {
			return 0, fmt.Errorf("web server exited early: %w", err)
		}
		return 0, errors.New("web server exited unexpectedly without an error")
	case <-time.After(timeout):
		server.Process.Kill()
		server.Wait()
		return 0, fmt.Errorf("web server did not report a listening port within %s", timeout)
	}
}

func (cmd *CmdTool) webServerPIDPath() string {
	return filepath.Join(cmd.TargetDir, ".gdspx_web_server.pid")
}

func openBrowser(url string) error {
	var errs []error
	for _, args := range browserCommands(runtime.GOOS, url) {
		err := exec.Command(args[0], args[1:]...).Run()
		if err == nil {
			return nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", strings.Join(args, " "), err))
	}
	return errors.Join(errs...)
}

func browserCommands(goos, url string) [][]string {
	switch goos {
	case "darwin":
		return [][]string{{"open", "-a", "Google Chrome", url}, {"open", url}}
	case "windows":
		return [][]string{{"rundll32", "url.dll,FileProtocolHandler", url}}
	default:
		return [][]string{{"xdg-open", url}}
	}
}
