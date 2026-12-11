// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin || windows

package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/adapter"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

// Control actions and acknowledgments for the debugbridge test game.
const (
	releaseGame         = 'G'
	exitWith23          = 'F'
	resetAndFail        = 'R'
	resetAndExit        = 'Z'
	loseBridge          = 'L'
	malformedOnExit     = 'M'
	writeOutput         = 'O'
	holdOutputAndExit   = 'P'
	holdOutputAndFail   = 'Q'
	sendSIGTERM         = 'T'
	interruptTerminal   = 'I'
	detachedBeforeHello = 'E'
	resumedAfterDetach  = 'R'
)

func TestTerminalDebugLifecycle(t *testing.T) {
	t.Run("cancel after wait", func(t *testing.T) {
		engine := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$")
		if err := startEngineProcess(engine); err != nil {
			t.Fatal(err)
		}
		if err := engine.Wait(); err != nil {
			t.Fatal(err)
		}
		if err := engine.Cancel(); !errors.Is(err, os.ErrProcessDone) {
			t.Fatalf("canceling a reaped engine: got %v, want %v", err, os.ErrProcessDone)
		}
	})

	const version = "test-debug-lifecycle"
	bin := t.TempDir()
	names, err := launchpack.RuntimeNamesFor(version, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{names.Bridge, names.Pack} {
		writeCommandTestFile(t, filepath.Join(bin, name), "fixture")
	}
	build := exec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"+executableSuffix(runtime.GOOS)), "build", "-o", filepath.Join(bin, names.Engine), "./testdata/debugbridge.go")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build game fixture: %v\n%s", err, out)
	}
	// These games exit while the editor is still connected.
	for _, tc := range []struct {
		name, request         string
		gameCommand           byte
		dapCode, terminalCode int
	}{
		{"attach exit", "attach", exitWith23, 23, 23},
		{"launch exit", "launch", exitWith23, 23, 0},
		{"reset then failure", "attach", resetAndFail, 23, 23},
		{"reset then success", "attach", resetAndExit, 0, 0},
		{"lost bridge", "launch", loseBridge, 1, 0},
		{"malformed event before exit", "attach", malformedOnExit, 1, 1},
		{"engine output", "launch", writeOutput, 0, 0},
		{"inherited output after success", "attach", holdOutputAndExit, 0, 0},
		{"inherited output after failure", "attach", holdOutputAndFail, 23, 23},
		{"direct SIGTERM", "attach", sendSIGTERM, 143, 143},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.gameCommand == sendSIGTERM && runtime.GOOS == "windows" {
				t.Skip("POSIX signal exit status")
			}
			game := startLifecycleGame(t, bin, version, tc.request, nil, true)
			game.Send("continue", dap.ContinueArguments{ThreadId: 1})
			_ = game.ReadSuccess().(*dap.ContinueResponse)
			if tc.gameCommand == sendSIGTERM {
				engine, err := os.FindProcess(game.pid)
				if err != nil {
					t.Fatal(err)
				}
				defer engine.Release()
				if err := engine.Signal(syscall.SIGTERM); err != nil {
					t.Fatal(err)
				}
			} else {
				game.command(tc.gameCommand)
			}
			if tc.gameCommand == holdOutputAndExit || tc.gameCommand == holdOutputAndFail {
				holder, err := game.games.Accept()
				if err != nil {
					t.Fatal(err)
				}
				defer holder.Close()
			}
			output := make(map[string]string)
			msg := game.ReadSuccess()
			for {
				event, ok := msg.(*dap.OutputEvent)
				if !ok {
					break
				}
				output[event.Body.Category] += event.Body.Output
				msg = game.ReadSuccess()
			}
			if code := msg.(*dap.ExitedEvent).Body.ExitCode; code != tc.dapCode {
				t.Fatalf("DAP exit code = %d, want %d (output %q)", code, tc.dapCode, output)
			}
			_ = game.ReadSuccess().(*dap.TerminatedEvent)
			lostBridge := strings.Contains(output["stderr"], "lost connection to the script debugger")
			if lostBridge != (tc.gameCommand == loseBridge) {
				t.Fatalf("unexpected bridge diagnostic: %q", output)
			}
			if tc.gameCommand == malformedOnExit && !strings.Contains(output["stderr"], "unexpected script debugger event") {
				t.Fatalf("missing final bridge diagnostic: %q", output)
			}
			if tc.gameCommand == writeOutput && (output["stdout"] != "game stdout\uFFFD" || output["stderr"] != "game stderr") {
				t.Fatalf("engine output categories: %q", output)
			}
			game.Send("disconnect", nil)
			_ = game.ReadSuccess().(*dap.DisconnectResponse)
			game.expectExit(tc.terminalCode)
		})
	}

	t.Run("engine exits before bridge hello", func(t *testing.T) {
		game := startLifecycleGame(t, bin, version, "attach", nil, false)
		game.command(exitWith23)
		output := game.ReadSuccess().(*dap.OutputEvent).Body
		if output.Category != "stderr" || !strings.Contains(output.Output, "engine exited before connecting the script debugger") {
			t.Fatalf("missing bridge startup diagnostic: %+v", output)
		}
		if code := game.ReadSuccess().(*dap.ExitedEvent).Body.ExitCode; code != 23 {
			t.Fatalf("engine exit = %d, want 23", code)
		}
		_ = game.ReadSuccess().(*dap.TerminatedEvent)
		game.Send("disconnect", nil)
		_ = game.ReadSuccess().(*dap.DisconnectResponse)
		game.expectExit(23)
	})

	t.Run("detach after bridge EOF", func(t *testing.T) {
		game := startLifecycleGame(t, bin, version, "attach", nil, true)
		game.Send("continue", dap.ContinueArguments{ThreadId: 1})
		_ = game.ReadSuccess().(*dap.ContinueResponse)
		game.command(loseBridge)
		// The probe resumed, then received EOF back from the adapter.
		var ack [2]byte
		if _, err := io.ReadFull(game.control, ack[:]); err != nil || ack != [2]byte{resumedAfterDetach, loseBridge} {
			t.Fatalf("bridge shutdown: %q, %v", ack, err)
		}
		game.Send("disconnect", nil)
		_ = game.ReadSuccess().(*dap.DisconnectResponse)
		if _, err := game.ReadByte(); !errors.Is(err, io.EOF) {
			t.Fatalf("editor output after detach: %v", err)
		}
		game.command(exitWith23)
		game.expectExit(23)
	})

	t.Run("run without debugging", func(t *testing.T) {
		// Nested invocations can inherit a different game's debugger environment.
		t.Setenv(spxdebug.AddrEnv, "127.0.0.1:1")
		t.Setenv(spxdebug.TokenEnv, "outer-game")
		g := startLifecycleGame(t, bin, version, "launch", map[string]bool{"noDebug": true}, false)
		for run := 0; run < 2; run++ {
			if run == 1 {
				g.Send("restart", nil) // Inherit noDebug.
				_ = g.ReadSuccess().(*dap.RestartResponse)
				g.readProcess()
			}
			g.command(releaseGame)
			text := make(map[string]string)
			for !strings.Contains(text["stdout"], "\n") || !strings.Contains(text["stderr"], "\n") {
				msg := g.ReadSuccess()
				output, ok := msg.(*dap.OutputEvent)
				if !ok {
					t.Fatalf("run without debugging produced %T while waiting for engine output", msg)
				}
				text[output.Body.Category] += output.Body.Output
			}
			if text["stdout"] != fmt.Sprintln(g.pid) || text["stderr"] != "plain game\n" {
				t.Fatalf("plain engine PID %d, output %q", g.pid, text)
			}
			if run == 0 {
				g.command(exitWith23)
				_ = g.ReadSuccess().(*dap.OutputEvent) // The exit-status diagnostic.
				if code := g.ReadSuccess().(*dap.ExitedEvent).Body.ExitCode; code != 23 {
					t.Fatalf("plain engine exit = %d, want 23", code)
				}
				_ = g.ReadSuccess().(*dap.TerminatedEvent)
			}
		}
		// Cancel the live plain game and explicitly re-enable debugging.
		dir := g.dir
		g.Send("restart", map[string]any{"arguments": map[string]bool{"noDebug": false}})
		_ = g.ReadSuccess().(*dap.RestartResponse)
		g.readProcess()
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("restarted before the old game was cleaned up: %s (%v)", dir, err)
		}
		g.command(releaseGame)
		_ = g.ReadSuccess().(*dap.StoppedEvent)
		g.Send("disconnect", nil)
		_ = g.ReadSuccess().(*dap.DisconnectResponse)
		g.expectExit(0)
	})

	killedCode := 137 // os/exec kills a canceled child with SIGKILL.
	if runtime.GOOS == "windows" {
		killedCode = 1 // os.Process.Kill uses TerminateProcess with exit code 1.
	}
	// The editor leaves first. A nonzero marker means the game must survive
	// and acknowledge the detach over its independent control connection.
	for _, tc := range []struct {
		name, request, action string
		args                  map[string]bool
		marker, finish        byte
		terminalCode          int
	}{
		{"disconnect", "attach", "disconnect", nil, resumedAfterDetach, releaseGame, 0},
		{"editor EOF", "attach", "EOF", nil, resumedAfterDetach, releaseGame, 0},
		{"before hello", "attach", "disconnect", nil, detachedBeforeHello, releaseGame, 0},
		{"terminal interrupt", "attach", "disconnect", nil, resumedAfterDetach, interruptTerminal, killedCode},
		{"terminateDebuggee", "attach", "disconnect", map[string]bool{"terminateDebuggee": true}, 0, 0, 0},
		{"terminate", "attach", "terminate", nil, 0, 0, 0},
		{"launch", "launch", "disconnect", nil, 0, 0, 0},
		{"launch detach", "launch", "disconnect", map[string]bool{"terminateDebuggee": false}, resumedAfterDetach, releaseGame, 0},
		{"detach then exit", "attach", "disconnect", nil, resumedAfterDetach, exitWith23, 23},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := startLifecycleGame(t, bin, version, tc.request, nil, tc.marker != detachedBeforeHello)
			if tc.action == "EOF" {
				game.editor.Close()
			} else {
				if tc.action == "terminate" {
					game.Send("terminate", nil)
					_ = game.ReadSuccess().(*dap.TerminateResponse)
					for {
						if _, ended := game.ReadSuccess().(*dap.TerminatedEvent); ended {
							break
						}
					}
				}
				game.Send("disconnect", tc.args)
				_ = game.ReadSuccess().(*dap.DisconnectResponse)
			}
			if tc.marker != 0 {
				game.expectDetached(tc.marker)
				if tc.finish == interruptTerminal {
					game.interrupt()
				} else {
					game.command(tc.finish)
				}
			}
			game.expectExit(tc.terminalCode)
		})
	}

	t.Run("overlapping games use independent bridges", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Chdir(t.TempDir())
			t.Setenv("TMPDIR", "./.")
		}
		game := startLifecycleGame(t, bin, version, "attach", nil, true)
		game.Send("disconnect", nil)
		_ = game.ReadSuccess().(*dap.DisconnectResponse)
		game.expectDetached(resumedAfterDetach)
		game.testOverlappingGame(names.Bridge)
		game.command(releaseGame)
		game.expectExit(0)
	})
}

type lifecycleGame struct {
	*debugtest.DAPClient
	t         *testing.T
	editor    net.Conn
	cmd       *CmdTool
	games     *net.TCPListener
	control   net.Conn
	pid       int
	dir       string
	interrupt context.CancelFunc
	done      chan error
}

func startLifecycleGame(t *testing.T, bin, version, request string, args any, pause bool) *lifecycleGame {
	t.Helper()
	games, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { games.Close() })
	deadline := time.Now().Add(10 * time.Second)
	games.SetDeadline(deadline)
	t.Setenv("SPX_TEST_GAME_CONTROL", games.Addr().String())
	root := t.TempDir()
	mustWriteAssetIndex(t, root)
	cmd := &CmdTool{GoBinPath: bin, TargetDir: root, Version: version, Args: ExtraArgs{ScriptDebug: request == "attach"}}
	// Stdio launch and terminal attach must both close editor output while
	// the detached session is still waiting for the game.
	in, editorWrite := net.Pipe()
	out, editorRead := net.Pipe()
	t.Cleanup(func() { editorWrite.Close(); editorRead.Close() })
	editorWrite.SetDeadline(deadline)
	editorRead.SetDeadline(deadline)
	ctx, interrupt := context.WithDeadline(t.Context(), deadline)
	t.Cleanup(interrupt)
	g := &lifecycleGame{
		DAPClient: debugtest.NewDAPClient(t, editorWrite, editorRead),
		t:         t, editor: editorWrite, cmd: cmd, games: games,
		interrupt: interrupt, done: make(chan error, 1),
	}
	go func() { g.done <- adapter.Serve(ctx, in, out, root, &debugSession{cmd: cmd}) }()
	g.Send("initialize", dap.InitializeRequestArguments{AdapterID: "spx", LinesStartAt1: true})
	caps := g.ReadSuccess().(*dap.InitializeResponse).Body
	if !caps.SupportsTerminateRequest || !caps.SupportTerminateDebuggee {
		t.Fatal("missing termination capabilities")
	}
	g.Send(request, args)
	_ = g.ReadSuccess().(*dap.InitializedEvent)
	g.Send("setBreakpoints", dap.SetBreakpointsArguments{Source: dap.Source{Path: filepath.Join(root, "Calf.spx")}, Lines: []int{2}})
	_ = g.ReadSuccess().(*dap.SetBreakpointsResponse)
	g.Send("configurationDone", nil)
	_ = g.ReadSuccess().(*dap.ConfigurationDoneResponse)
	response := g.ReadSuccess().(dap.ResponseMessage).GetResponse()
	if response.Command != request {
		t.Fatalf("got response to %q, want %q", response.Command, request)
	}
	g.readProcess()
	if pause {
		g.command(releaseGame)
		_ = g.ReadSuccess().(*dap.StoppedEvent)
	}
	return g
}

func (g *lifecycleGame) readProcess() {
	g.t.Helper()
	g.pid = g.ReadSuccess().(*dap.ProcessEvent).Body.SystemProcessId
	control, err := g.games.Accept()
	if err != nil {
		g.t.Fatal(err)
	}
	g.t.Cleanup(func() { control.Close() })
	g.control = control
	control.SetDeadline(time.Now().Add(10 * time.Second))
	if err := json.NewDecoder(control).Decode(&g.dir); err != nil {
		g.t.Fatal(err)
	}
}

func (g *lifecycleGame) command(c byte) {
	g.t.Helper()
	if _, err := g.control.Write([]byte{c}); err != nil {
		g.t.Fatal(err)
	}
}

func (g *lifecycleGame) expectDetached(want byte) {
	g.t.Helper()
	if _, err := g.ReadByte(); !errors.Is(err, io.EOF) {
		g.t.Fatalf("editor output did not close on detach: %v", err)
	}
	if want == detachedBeforeHello {
		g.command(releaseGame) // Let a game that has not sent hello discover the detach.
	}
	var marker [1]byte
	if _, err := io.ReadFull(g.control, marker[:]); err != nil || marker[0] != want {
		g.t.Fatalf("game failed to resume after detach: %q, %v", marker, err)
	}
	select {
	case err := <-g.done:
		g.t.Fatalf("terminal returned before game finished: %v", err)
	default:
	}
}

func (g *lifecycleGame) expectExit(want int) {
	g.t.Helper()
	select {
	case err := <-g.done:
		if code := adapter.ExitCode(err); code != want {
			g.t.Fatalf("terminal exit code = %d (%v), want %d", code, err, want)
		}
	case <-time.After(5 * time.Second):
		g.t.Fatal("terminal did not reap game")
	}
	if _, err := os.Stat(g.dir); !errors.Is(err, os.ErrNotExist) {
		g.t.Fatalf("game session still present after exit: %s (%v)", g.dir, err)
	}
}

// While the first detached game is still running, update the installed bridge
// and launch a second instance of the same project. Let it exit first.
func (g *lifecycleGame) testOverlappingGame(bridge string) {
	t := g.t
	t.Helper()
	first := filepath.Join(g.dir, "lib", bridge)
	info, err := os.Stat(first)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a newly installed bridge with different symbols.
	installed := filepath.Join(g.cmd.GoBinPath, bridge)
	writeCommandTestFile(t, installed, "new bridge")
	defer writeCommandTestFile(t, installed, "fixture")
	editor, detach := context.WithCancel(t.Context())
	detach()
	done := make(chan error, 1)
	go func() {
		done <- (&debugSession{cmd: g.cmd}).Run(t.Context(), editor, adapter.RunConfig{Mode: "attach", Headless: true}, quietGameEvents{})
	}()
	game, err := g.games.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	game.SetDeadline(time.Now().Add(5 * time.Second))
	var secondDir string
	if err := json.NewDecoder(game).Decode(&secondDir); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(secondDir, "lib", bridge)
	other, err := os.Stat(second)
	if err != nil || os.SameFile(info, other) || g.dir == secondDir {
		t.Fatalf("games share a bridge: %s, %s (%v)", first, second, err)
	}
	if data := readTestFile(t, second); data != "new bridge" {
		t.Fatalf("second bridge = %q", data)
	}
	// Exporting this project clears its shared runtime staging directory.
	if err := g.cmd.Clear(); err != nil {
		t.Fatal(err)
	}
	if current, err := os.Stat(second); err != nil || !os.SameFile(other, current) {
		t.Fatalf("export removed the second game's bridge: %s (%v)", second, err)
	}
	if _, err := game.Write([]byte("GG")); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(secondDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second game session still present after exit: %s (%v)", secondDir, err)
	}
	if current, err := os.Stat(first); err != nil || !os.SameFile(info, current) {
		t.Fatalf("first game lost its loaded bridge: %s (%v)", first, err)
	}
	if data := readTestFile(t, first); data != "fixture" {
		t.Fatalf("first bridge changed to %q", data)
	}
}

type quietGameEvents struct{}

func (quietGameEvents) Loaded(map[string][]int)            {}
func (quietGameEvents) Stopped(spxdebug.Stop)              {}
func (quietGameEvents) Output(string, string)              {}
func (quietGameEvents) ProcessStarted(string, int, string) {}

func TestDebugGameStartupErrors(t *testing.T) {
	project := t.TempDir()
	s := debugSession{cmd: &CmdTool{GoBinPath: t.TempDir(), Version: "test-missing"}}
	for _, tc := range []struct{ mode, path, want string }{
		{"attach", project, "use a launch request"},
		{"launch", filepath.Join(project, "missing"), "resolve target directory"},
		{"launch", project, "runtime assets not available"},
	} {
		if err := s.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: tc.mode, Project: tc.path, Headless: true}, quietGameEvents{}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("start project %q = %v, want %q", tc.path, err, tc.want)
		}
	}
	names, err := launchpack.RuntimeNamesFor(s.cmd.Version, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{names.Engine, names.Pack, names.Bridge} {
		if err := os.WriteFile(filepath.Join(s.cmd.GoBinPath, name), []byte("invalid executable"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: "launch", Project: project, Headless: true}, quietGameEvents{}); err == nil || !strings.Contains(err.Error(), "AssetDir") {
		t.Fatalf("start without assets = %v", err)
	}
	if runtime.GOOS != "windows" {
		t.Run("missing temporary directory", func(t *testing.T) {
			alias := filepath.Join(t.TempDir(), "tmp")
			if err := os.Symlink(project, alias); err != nil {
				t.Fatal(err)
			}
			missing := filepath.Join(alias, "missing-tmpdir")
			for _, dir := range []string{missing, missing + "/.."} {
				t.Setenv("TMPDIR", dir)
				err := s.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: "launch", Project: project, Headless: true}, quietGameEvents{})
				var pathErr *os.PathError
				if !errors.Is(err, os.ErrNotExist) || !errors.As(err, &pathErr) || pathErr.Path != dir {
					t.Errorf("missing TMPDIR %q: %v", dir, err)
				}
			}
		})
	}
	mustWriteAssetIndex(t, project)
	for _, noDebug := range []bool{false, true} {
		config := adapter.RunConfig{Mode: "launch", Project: project, Headless: true, NoDebug: noDebug}
		err := s.Run(t.Context(), t.Context(), config, quietGameEvents{})
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) || filepath.Base(pathErr.Path) != names.Engine {
			t.Fatalf("invalid engine with noDebug=%t: got %v, want an error starting %s", noDebug, err, names.Engine)
		}
	}
}
