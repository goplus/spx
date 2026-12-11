// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/goplus/spx/v4/internal/interpsession"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/adapter"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
)

const (
	debugConnectNotice = 20 * time.Second
	debugExitGrace     = 3 * time.Second
)

// Each editor session owns a controller across successive engine runs.
type debugSession struct {
	spxdebug.Controller
	cmd *CmdTool
}

type debugOutput struct {
	spxdebug.Events
	editor   context.Context
	category string
}

func (cmd *CmdTool) runDebugAdapter() error {
	ctx, stop := debugSignalContext()
	defer stop()
	if cmd.Args.ScriptDebug {
		return cmd.serveDebugAttach(ctx, os.Stderr)
	}
	return adapter.Serve(ctx, os.Stdin, os.Stdout, cmd.Args.Path, &debugSession{cmd: cmd})
}

func (cmd *CmdTool) serveDebugAttach(ctx context.Context, status io.Writer) error {
	listener, err := listenLoopback(cmd.Args.DebugPort)
	if err != nil {
		return err
	}
	token := rand.Text()
	if _, err := fmt.Fprintf(status, "Waiting for an SPX debugger at %s (project %s)\nPairing code: %d/%s\n",
		listener.Addr(), cmd.TargetDir, listener.Addr().(*net.TCPAddr).Port, token); err != nil {
		listener.Close()
		return fmt.Errorf("write debugger pairing code: %w", err)
	}
	return adapter.ServePaired(ctx, listener, token, cmd.TargetDir, &debugSession{cmd: cmd})
}

func (cmd *CmdTool) selectDebugProject(config adapter.RunConfig) error {
	project := config.Project
	if cmd.Args.ScriptDebug {
		// A terminal-initiated session can only run the project selected by its user.
		if config.Mode != "attach" {
			return errors.New("use an attach request with spx run --debug")
		}
		project = cmd.TargetDir
	} else if config.Mode != "launch" {
		return errors.New("use a launch request with spx debug, or attach to spx run --debug")
	}
	return cmd.resolveProjectPaths(project, "project")
}

func (s *debugSession) Run(ctx, editor context.Context, config adapter.RunConfig, events adapter.Events) error {
	cmd := *s.cmd
	if err := cmd.selectDebugProject(config); err != nil {
		return err
	}
	assets, err := cmd.resolveInterpretedRuntimeAssets(true)
	if err != nil {
		return err
	}
	// A second run replaces the shared bridge, and an export clears the
	// project's .temp. Keep the mapped image private until this engine exits.
	sessionDir, err := newDebugSessionDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(sessionDir)
	cmd.Args.HeadlessMode = cmd.Args.HeadlessMode || config.Headless
	engineCtx, stopEngine := context.WithCancel(ctx)
	defer stopEngine()
	stdout := newDebugOutput(events, editor, "stdout")
	stderr := newDebugOutput(events, editor, "stderr")
	defer stdout.Close()
	defer stderr.Close()
	cfg := interpsession.CommandConfig{
		Roots: cmd.interpretedRoots(sessionDir), Executable: assets.EnginePath, Args: cmd.checkMovieArgs(cmd.runtimeTempDir()),
		Stdout: stdout, Stderr: stderr,
	}
	if cmd.Args.ScriptDebug {
		cfg.Stdin = os.Stdin
		cfg.Stdout, cfg.Stderr = io.MultiWriter(os.Stdout, cfg.Stdout), io.MultiWriter(os.Stderr, cfg.Stderr)
	}
	engine, err := prepareEngineCommand(engineCtx, assets.BridgePath, cfg)
	if err != nil {
		return err
	}
	name := filepath.Base(engine.Path)
	if config.NoDebug {
		// An outer debug session may have passed its probe settings to this CLI.
		engine.Env = append(engine.Env, spxdebug.AddrEnv+"=", spxdebug.TokenEnv+"=")
		if err := startEngineProcess(engine); err != nil {
			return err
		}
		events.ProcessStarted(name, engine.Process.Pid, "")
		return waitEngine(engine)
	}
	listener, err := listenLoopback(0)
	if err != nil {
		return err
	}
	defer listener.Close()
	token := rand.Text()
	engine.Env = append(engine.Env, spxdebug.AddrEnv+"="+listener.Addr().String(), spxdebug.TokenEnv+"="+token)
	pid, goHostSocket, err := startDebugEngine(engine)
	if err != nil {
		return err
	}
	if goHostSocket != "" {
		defer os.RemoveAll(filepath.Dir(goHostSocket))
	}
	events.ProcessStarted(name, pid, goHostSocket)
	// Remind the editor when startup is slow. The game may be stopped in Go
	// before its interpreter can connect.
	_ = listener.SetDeadline(time.Now().Add(debugConnectNotice))
	// Wait and the bridge can finish in either order. Closing the listener
	// wakes Accept without discarding messages queued on an authenticated socket.
	exited := make(chan error)
	go func() {
		err := waitEngine(engine)
		listener.Close()
		// Bound the drain even if another process inherited the bridge socket.
		drain := time.AfterFunc(debugExitGrace, stopEngine)
		exited <- err
		drain.Stop()
	}()
	connected, wireErr := s.Serve(engineCtx, editor, listener, token, cmd.TargetDir, events)
	if editor.Err() != nil {
		return <-exited // The terminal still owns the detached game.
	}
	if !connected {
		stopEngine()
	}
	var exitErr error
	select {
	case exitErr = <-exited:
	case <-editor.Done():
		return <-exited
	case <-time.After(debugExitGrace):
		// Wait may still be draining output from an already exited engine.
		if !errors.Is(engine.Cancel(), os.ErrProcessDone) {
			stopEngine()
			<-exited
			return errors.Join(errors.New("lost connection to the script debugger"), wireErr)
		}
		exitErr = <-exited
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return debugExitError(connected, wireErr, exitErr)
}

func (w debugOutput) Write(p []byte) (int, error) {
	if len(p) != 0 && w.editor.Err() == nil {
		w.Output(w.category, string(p))
	}
	return len(p), nil
}

func newDebugOutput(events spxdebug.Events, editor context.Context, category string) io.WriteCloser {
	// A pipe read may end in the middle of a rune. Emit only complete UTF-8 in each DAP event.
	return transform.NewWriter(debugOutput{events, editor, category}, runes.ReplaceIllFormed())
}

// Keep SIGPIPE subscribed through the CLI's final stderr diagnostic so broken
// pipes return write errors. The signal handler is cleared when executing a child.
var debugPipeSignals = make(chan os.Signal, 1)

func debugSignalContext() (context.Context, context.CancelFunc) {
	signal.Notify(debugPipeSignals, syscall.SIGPIPE)
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

func listenLoopback(port int) (*net.TCPListener, error) {
	return net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
}

func newDebugSessionDir() (string, error) {
	tmp := os.TempDir()
	dir, err := resolveDirectory(tmp)
	if err != nil {
		return "", &os.PathError{Op: "resolve temporary directory", Path: tmp, Err: err}
	}
	return os.MkdirTemp(dir, "spx-debug-*")
}

// Closing the socket is part of normal process cleanup. A malformed event is
// still an error if the engine exited successfully at the same time.
func debugExitError(connected bool, wireErr, exitErr error) error {
	var netErr *net.OpError
	if errors.Is(wireErr, net.ErrClosed) || errors.Is(wireErr, context.Canceled) || connected && errors.As(wireErr, &netErr) {
		wireErr = nil
	}
	if !connected && wireErr == nil {
		wireErr = errors.New("engine exited before connecting the script debugger. Use a matching native runtime bridge")
	}
	return errors.Join(exitErr, wireErr)
}
