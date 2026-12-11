// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

type testBackend struct {
	pid        int
	file       string
	resume     chan string
	updates    chan []int
	launch     chan RunConfig
	finish     chan error
	failResume error
}

func (b *testBackend) Run(ctx, editor context.Context, config RunConfig, events Events) error {
	b.launch <- config
	b.pid++
	events.ProcessStarted("test-engine", b.pid, "")
	events.Loaded(map[string][]int{b.file: {5}})
	events.Stopped(spxdebug.Stop{Reason: "breakpoint", Frames: []spxdebug.Frame{{Source: b.file, Line: 5, Function: "Calf.Main", Variables: []spxdebug.Variable{{Name: "data", Value: "7", Type: "int"}}}}})
	for {
		select {
		case action := <-b.resume:
			events.Output("stdout", action+"\n")
			if action != "continue" {
				events.Stopped(spxdebug.Stop{Reason: "step", Frames: []spxdebug.Frame{{Source: b.file, Line: 5, Function: "Calf.Main"}}})
			}
		case err := <-b.finish:
			return err
		case <-ctx.Done():
			// Simulate buffered output and a stop racing with restart.
			events.Output("stderr", "from old engine\n")
			events.Stopped(spxdebug.Stop{Reason: "step", Frames: []spxdebug.Frame{{Source: b.file, Line: 99, Function: "old engine"}}})
			return ctx.Err()
		}
	}
}
func (b *testBackend) SetBreakpoints(path string, lines []int) {
	if path == b.file {
		b.updates <- slices.Clone(lines)
	}
}
func (b *testBackend) Resume(action string) error {
	if b.failResume != nil {
		return b.failResume
	}
	b.resume <- action
	return nil
}

func TestRequestsBeforeLaunch(t *testing.T) {
	requests := []struct {
		command string
		args    any
		reject  string
	}{
		{"launch", nil, "initialized"},
		{"initialize", map[string]string{"pathFormat": "uri"}, "native file paths"},
		{"initialize", map[string]string{"adapterID": "spx"}, ""},
		{"initialize", nil, "already initialized"},
		{"launch", map[string]string{"headless": "invalid"}, "cannot unmarshal"},
		{"setBreakpoints", nil, "launched or attached project"},
		{"configurationDone", nil, "awaiting configuration"},
		{"terminate", nil, "No active script"},
		{"restart", nil, "No active script"},
		{"evaluate", nil, "No suspended script"},
		{"stackTrace", nil, ""},
		{"clientExtension", nil, "Unsupported request: clientExtension"},
		{"setExceptionBreakpoints", nil, ""},
	}
	var in, out bytes.Buffer
	// Clients can echo an event. Only requests should get a response.
	if err := dap.WriteBaseMessage(&in, []byte(`{"type":"event","seq":1,"event":"initialized"}`)); err != nil {
		t.Fatal(err)
	}
	client := debugtest.NewDAPClient(t, &in, &out)
	for _, q := range requests {
		client.Send(q.command, q.args)
	}
	if err := Serve(t.Context(), &in, &out, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
	for i, q := range requests {
		msg := client.ReadMessage()
		response := msg.(dap.ResponseMessage).GetResponse()
		if response.RequestSeq != i+1 || response.Command != q.command || response.Success != (q.reject == "") || !strings.Contains(response.Message, q.reject) {
			t.Errorf("%s: unexpected response %+v", q.command, response)
		}
	}
	if _, err := dap.ReadProtocolMessage(client.Reader); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected trailing response: %v", err)
	}
}

func TestTransportErrorsReachCaller(t *testing.T) {
	root := t.TempDir()
	truncated := strings.NewReader("Content-Length: 10\r\n\r\n{}")
	if err := Serve(t.Context(), truncated, io.Discard, root, nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated request: %v", err)
	}

	var input bytes.Buffer
	r, out := io.Pipe()
	r.Close()
	debugtest.NewDAPClient(t, &input, r).Send("initialize", nil)
	if err := Serve(t.Context(), &input, out, root, nil); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("closed editor output: %v", err)
	}
}

func TestDefaultProjectAfterWorkingDirectoryRemoved(t *testing.T) {
	project := t.TempDir()
	work := t.TempDir()
	t.Chdir(work)
	if err := os.Remove(work); err != nil {
		t.Skipf("cannot remove the active working directory: %v", err)
	}
	if _, err := os.Getwd(); err == nil {
		t.Skip("system can still resolve the removed working directory")
	}
	if err := Serve(t.Context(), strings.NewReader(""), io.Discard, ".", nil); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("relative project: got %v, want missing working directory", err)
	}
	if err := Serve(t.Context(), strings.NewReader(""), io.Discard, project, nil); err != nil {
		t.Fatalf("absolute project: %v", err)
	}
}

// An editor can half-close its input and leave an unread response on stdout.
func TestHalfClosedDAPInput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var in bytes.Buffer
		debugtest.NewDAPClient(t, &in, nil).Send("initialize", nil)
		reader, writer := io.Pipe()
		defer reader.Close()
		// Like inherited stdout, the session cannot interrupt this writer.
		out := struct{ io.Writer }{writer}
		defer writer.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 3*disconnectGrace)
		defer cancel()
		if err := Serve(ctx, &in, out, ".", nil); err != nil || ctx.Err() != nil {
			t.Fatalf("blocked after EOF: %v (parent context: %v)", err, ctx.Err())
		}
	})
}

func TestCanceledSessionReleasesOpenTransport(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	in, peer := io.Pipe()
	defer peer.Close()
	if err := Serve(ctx, in, io.Discard, t.TempDir(), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled session: %v", err)
	}
}

func TestEditorDisconnectDuringLaunch(t *testing.T) {
	var input bytes.Buffer
	editor, out := io.Pipe()
	defer editor.Close()
	client := debugtest.NewDAPClient(t, &input, editor)
	for _, cmd := range []string{"initialize", "launch", "configurationDone"} {
		client.Send(cmd, nil)
	}
	b := &testBackend{launch: make(chan RunConfig, 1)}
	root := t.TempDir()
	done := make(chan error, 1)
	go func() { done <- Serve(t.Context(), &input, out, root, b) }()
	_ = client.ReadSuccess().(*dap.InitializeResponse)
	_ = client.ReadSuccess().(*dap.InitializedEvent)
	editor.Close() // The client never receives the launch acknowledgment.
	if err := <-done; !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("disconnect during launch: %v", err)
	}
	if len(b.launch) != 0 {
		t.Fatal("started a game after losing the editor")
	}
}

func TestDefaultProjectThroughDirectoryLink(t *testing.T) {
	root := realDir(t.TempDir())
	nested := filepath.Join(root, "game", "nested")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(nested, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	t.Chdir(root)
	project := filepath.FromSlash("link/..")
	var input, output bytes.Buffer
	client := debugtest.NewDAPClient(t, &input, &output)
	for _, command := range []string{"initialize", "launch", "configurationDone", "disconnect"} {
		client.Send(command, nil)
	}
	b := &testBackend{launch: make(chan RunConfig, 1)}
	if err := Serve(t.Context(), &input, &output, project, b); err != nil {
		t.Fatal(err)
	}
	select {
	case config := <-b.launch:
		if config.Project != filepath.Dir(nested) {
			t.Errorf("launched project %q, want %q", config.Project, filepath.Dir(nested))
		}
	default:
		t.Fatal("game did not launch")
	}
}

func TestTerminateWithoutFinalDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var requests, output bytes.Buffer
		client := debugtest.NewDAPClient(t, &requests, &output)
		for _, cmd := range []string{"initialize", "attach", "configurationDone", "terminate"} {
			client.Send(cmd, nil)
		}
		in, editor := io.Pipe()
		defer editor.Close()
		go io.Copy(editor, &requests) // Keep stdin open after the terminate request.
		b := &testBackend{file: filepath.Join(t.TempDir(), "Game.spx"), launch: make(chan RunConfig, 1)}
		if err := Serve(t.Context(), in, &output, filepath.Dir(b.file), b); err != nil {
			t.Fatal(err)
		}
		var acknowledged, exited, terminated bool
		for client.Buffered() > 0 || output.Len() > 0 {
			msg := client.ReadMessage()
			switch v := msg.(type) {
			case *dap.TerminateResponse:
				acknowledged = v.Success
			case *dap.ExitedEvent:
				exited = acknowledged
			case *dap.TerminatedEvent:
				terminated = exited
			}
		}
		if !terminated {
			t.Fatal("expected a successful terminate response followed by exited and terminated")
		}
	})
}

func TestDebugSession(t *testing.T) {
	for _, tt := range []struct {
		name, mode, initialize string
		line, column           int // client coordinates of the stop at script line 5
		paired                 bool
		exitErr                error
	}{
		{"launch", "launch", `{"adapterID":"spx"}`, 5, 1, false, nil},
		{"attach", "attach", `{"adapterID":"spx","linesStartAt1":false,"columnsStartAt1":false}`, 4, 0, false, nil},
		{"paired coordinate defaults", "attach", `{"adapterID":"spx"}`, 5, 1, true, nil},
		{"paired zero-based coordinates", "attach", `{"adapterID":"spx","linesStartAt1":false,"columnsStartAt1":false}`, 4, 0, true, nil},
		{"restart after natural failure", "attach", `{"adapterID":"spx","linesStartAt1":false}`, 4, 1, false, nil},
		{"replacement engine fails", "launch", `{"adapterID":"spx","linesStartAt1":true,"columnsStartAt1":false}`, 5, 0, false, errors.New("engine failed")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mode := tt.mode
			root := realDir(t.TempDir())
			project := root
			if mode == "launch" {
				project = filepath.Join(root, "demo")
			}
			b := &testBackend{
				file: filepath.Join(project, "Calf.spx"), resume: make(chan string, 1),
				updates: make(chan []int, 4), launch: make(chan RunConfig, 1), finish: make(chan error, 1),
			}
			server, client := net.Pipe()
			defer client.Close()
			if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			args := map[string]any{"projectDir": "demo", "headless": true}
			var claim func(string) bool
			if tt.paired {
				args["pairingToken"] = "test-code"
				claim = func(token string) bool { return token == "test-code" }
			}
			go func() { done <- serve(t.Context(), server, server, root, b, claim) }()
			driver := debugtest.NewDAPClient(t, client, client)
			send, read := driver.Send, driver.ReadSuccess
			send("initialize", json.RawMessage(tt.initialize))
			caps := read().(*dap.InitializeResponse).Body
			if !caps.SupportsConfigurationDoneRequest || !caps.SupportsRestartRequest {
				t.Fatal("missing configuration or restart capability")
			}
			send(mode, args)
			_ = read().(*dap.InitializedEvent)
			send("setBreakpoints", dap.SetBreakpointsArguments{Source: dap.Source{Path: "Calf.spx"}, Breakpoints: []dap.SourceBreakpoint{{Line: tt.line}}})
			bp := read().(*dap.SetBreakpointsResponse).Body.Breakpoints[0]
			if bp.Verified || bp.Id < 1 || bp.Source.Path != b.file || bp.Line != tt.line {
				t.Fatalf("pending breakpoint: %+v", bp)
			}
			if got := <-b.updates; !slices.Equal(got, []int{5}) {
				t.Fatalf("initial breakpoints %v", got)
			}
			send("setBreakpoints", dap.SetBreakpointsArguments{Source: dap.Source{Path: "sprite_clone.go"}, Breakpoints: []dap.SourceBreakpoint{{Line: 52}}})
			native := read().(*dap.SetBreakpointsResponse).Body.Breakpoints[0]
			if native.Verified || native.Id != 0 || !strings.Contains(native.Message, "Go Host") {
				t.Fatalf("native breakpoint in script session: %+v", native)
			}
			send("configurationDone", nil)
			_ = read().(*dap.ConfigurationDoneResponse)
			if read().(dap.ResponseMessage).GetResponse().Command != mode {
				t.Fatal("missing launch/attach acknowledgment")
			}
			if got := read().(*dap.ProcessEvent).Body; got.SystemProcessId != 1 || !got.IsLocalProcess || got.Name != "test-engine" || got.StartMethod != "launch" {
				t.Fatalf("engine process: %+v", got)
			}
			verify := read().(*dap.BreakpointEvent).Body.Breakpoint
			if !verify.Verified || verify.Id != bp.Id || verify.Line != tt.line {
				t.Fatalf("verified breakpoint: %+v", verify)
			}
			want := RunConfig{Mode: mode, Project: project, Headless: true}
			if got := <-b.launch; got != want {
				t.Fatalf("project %+v", got)
			}
			stopped := read().(*dap.StoppedEvent)
			if stopped.Body.Reason != "breakpoint" || !slices.Equal(stopped.Body.HitBreakpointIds, []int{bp.Id}) {
				t.Fatalf("stopped: %+v", stopped)
			}
			send("threads", nil)
			threads := read().(*dap.ThreadsResponse).Body.Threads
			send("stackTrace", dap.StackTraceArguments{ThreadId: threads[0].Id})
			frame := read().(*dap.StackTraceResponse).Body.StackFrames[0]
			if frame.Source.Path != b.file || frame.Line != tt.line || frame.Column != tt.column {
				t.Fatalf("wrong editor location: %+v", frame)
			}
			send("scopes", dap.ScopesArguments{FrameId: frame.Id})
			ref := read().(*dap.ScopesResponse).Body.Scopes[0].VariablesReference
			send("variables", dap.VariablesArguments{VariablesReference: ref})
			v := read().(*dap.VariablesResponse).Body.Variables[0]
			if v.Name != "data" || v.Value != "7" || v.Type != "int" {
				t.Fatalf("variable: %+v", v)
			}
			for _, action := range []string{"next", "stepIn", "stepOut"} {
				send(action, map[string]int{"threadId": 1})
				if res := read().(dap.ResponseMessage).GetResponse(); res.Command != action {
					t.Fatalf("step acknowledgment: %+v", res)
				}
				if output := read().(*dap.OutputEvent).Body.Output; output != action+"\n" {
					t.Fatalf("engine received %q for %s", output, action)
				}
				body := read().(*dap.StoppedEvent).Body
				if body.Reason != "step" || len(body.HitBreakpointIds) != 0 {
					t.Fatalf("step stop: %+v", body)
				}
			}
			if mode == "attach" {
				// Exercise restart while the game is executing. Launch restarts
				// while suspended at the last step.
				send("continue", dap.ContinueArguments{ThreadId: 1})
				_ = read().(*dap.ContinueResponse)
				_ = read().(*dap.OutputEvent)
			}
			if tt.name == "restart after natural failure" {
				b.finish <- errors.New("old engine failed")
				_ = read().(*dap.OutputEvent)
				if got := read().(*dap.ExitedEvent).Body.ExitCode; got != 1 {
					t.Fatalf("old engine exit = %d, want 1", got)
				}
				_ = read().(*dap.TerminatedEvent)
			} else if mode == "launch" {
				for _, args := range []any{"invalid", map[string]any{"arguments": map[string]any{"headless": "invalid"}}} {
					send("restart", args)
					msg := driver.ReadMessage()
					if res := msg.(dap.ResponseMessage).GetResponse(); res.Command != "restart" || res.Success {
						t.Fatalf("invalid restart: %+v", res)
					}
				}
			}
			var restart any
			if mode == "attach" {
				restart = map[string]any{"arguments": map[string]any{"headless": false, "projectDir": "another-project", "request": "launch"}}
				want.Headless = false
			} else if tt.exitErr != nil {
				// The replacement selects the launcher's original working directory,
				// which also contains the first project's breakpoint.
				restart = map[string]any{"arguments": map[string]any{"projectDir": "."}}
				want.Project = root
			}
			send("restart", restart)
			if pending := read().(*dap.BreakpointEvent).Body.Breakpoint; pending.Id != bp.Id || pending.Verified {
				t.Fatalf("breakpoint pending restart: %+v", pending)
			}
			_ = read().(*dap.RestartResponse)
			if got := read().(*dap.ProcessEvent).Body; got.SystemProcessId != 2 {
				t.Fatalf("replacement engine process: %+v", got)
			}
			if rebound := read().(*dap.BreakpointEvent).Body.Breakpoint; rebound.Id != bp.Id || !rebound.Verified {
				t.Fatalf("breakpoint in replacement engine: %+v", rebound)
			}
			if got := <-b.launch; got != want {
				t.Fatalf("restarted with %+v, want %+v", got, want)
			}
			newStop := read().(*dap.StoppedEvent).Body
			if newStop.Reason != "breakpoint" || !slices.Equal(newStop.HitBreakpointIds, []int{bp.Id}) {
				t.Fatalf("replacement engine stop: %+v", newStop)
			}
			send("setBreakpoints", dap.SetBreakpointsArguments{Source: dap.Source{Path: b.file}, Breakpoints: []dap.SourceBreakpoint{}})
			if len(read().(*dap.SetBreakpointsResponse).Body.Breakpoints) != 0 || len(<-b.updates) != 0 {
				t.Fatal("breakpoints weren't cleared")
			}
			if mode == "launch" {
				send("continue", dap.ContinueArguments{ThreadId: threads[0].Id})
				_ = read().(*dap.ContinueResponse)
				if read().(*dap.OutputEvent).Body.Output != "continue\n" {
					t.Fatal("missing output")
				}
				b.finish <- tt.exitErr
				exitCode := 0
				if tt.exitErr != nil {
					exitCode = 1
					out := read().(*dap.OutputEvent).Body
					if out.Category != "stderr" || out.Output != tt.exitErr.Error()+"\n" {
						t.Fatalf("engine failure output: %+v", out)
					}
				}
				if read().(*dap.ExitedEvent).Body.ExitCode != exitCode {
					t.Fatal("bad exit")
				}
				_ = read().(*dap.TerminatedEvent)
			}
			// Attach disconnects while suspended. On natural launch exit VS Code
			// sends this request after receiving the terminated event.
			send("disconnect", nil)
			_ = read().(*dap.DisconnectResponse)
			if mode == "attach" {
				b.finish <- nil
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("session did not stop")
			}
		})
	}
}

func requestResponse(t *testing.T, s *session, req dap.RequestMessage) dap.ResponseMessage {
	t.Helper()
	var out bytes.Buffer
	previous := s.write
	s.write = recordMessages(&out)
	s.handleRequest(t.Context(), req)
	s.write = previous
	msg, err := dap.ReadProtocolMessage(bufio.NewReader(&out))
	if err != nil {
		t.Fatal(err)
	}
	return msg.(dap.ResponseMessage)
}

func TestRejectedStepKeepsStop(t *testing.T) {
	b := &testBackend{failResume: errors.New("runtime upgrade required")}
	loc := &inspection{}
	for _, tc := range []struct {
		thread  int
		stop    *inspection
		message string
	}{
		{1, loc, b.failResume.Error()},
		{2, loc, "No suspended script on this thread"},
		{1, nil, "No suspended script on this thread"},
	} {
		s := session{backend: b, stopped: tc.stop}
		msg := requestResponse(t, &s, &dap.NextRequest{Request: dap.Request{Command: "next"}, Arguments: dap.NextArguments{ThreadId: tc.thread}})
		if res := msg.GetResponse(); res.Success || res.Message != tc.message || s.stopped != tc.stop {
			t.Fatalf("thread %d: response %+v, stop %+v", tc.thread, res, s.stopped)
		}
	}
}

func TestEngineExitBeforeProcessStarted(t *testing.T) {
	var out bytes.Buffer
	s := session{initialized: true, run: &engineRun{}, write: recordMessages(&out)}
	client := debugtest.NewDAPClient(t, nil, &out)
	// Launch with no arguments uses the default project. Its response remains
	// pending until the engine reports a process or exits.
	s.handleRequest(t.Context(), &dap.LaunchRequest{Request: dap.Request{Command: "launch"}})
	_ = client.ReadSuccess().(*dap.InitializedEvent)
	s.reportExit()
	const want = "engine exited before reporting its process"
	if res := client.ReadMessage().(*dap.ErrorResponse); res.Command != "launch" || res.Message != want {
		t.Fatalf("launch response: %+v", res)
	}
	if msg := client.ReadSuccess().(*dap.OutputEvent); msg.Body.Category != "stderr" || msg.Body.Output != want+"\n" {
		t.Fatalf("startup diagnostic: %+v", msg.Body)
	}
	if msg := client.ReadSuccess().(*dap.ExitedEvent); msg.Body.ExitCode != 1 {
		t.Fatalf("startup exit code = %d, want 1", msg.Body.ExitCode)
	}
	_ = client.ReadSuccess().(*dap.TerminatedEvent)
}

func TestSourceIdentityThroughDirectorySymlink(t *testing.T) {
	root := realDir(t.TempDir())
	link := filepath.Join(t.TempDir(), "editor")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("directory symlink unavailable: %v", err)
	}
	realFile := filepath.Join(root, "Game.spx")
	editorFile := filepath.Join(link, "Game.spx")
	b := &testBackend{file: realFile, updates: make(chan []int, 1)}
	s := &session{write: recordMessages(io.Discard), backend: b, config: RunConfig{Mode: "launch"}, breakpoints: make(map[string]fileBreakpoints)}
	s.setProject(root)
	s.setLocations(executableLines{realFile: {4}})
	bp := setEditorBreakpoints(t, s, editorFile, 4)[0]
	if !bp.Verified || bp.Source.Path != editorFile {
		t.Fatalf("editor/source mismatch: %+v", bp)
	}
	// Stepping to another line in the same file should focus the open editor.
	s.stopped = s.inspect([]spxdebug.Frame{{Source: realFile, Line: 5}})
	msg := requestResponse(t, s, &dap.StackTraceRequest{Request: dap.Request{Command: "stackTrace"}, Arguments: dap.StackTraceArguments{ThreadId: 1}})
	frame := msg.(*dap.StackTraceResponse).Body.StackFrames[0]
	if frame.Source.Path != editorFile || frame.Line != 5 {
		t.Fatalf("stepped to %+v", frame)
	}
}

func TestStackSourcesAfterProjectAliasChanges(t *testing.T) {
	root, workspace := realDir(t.TempDir()), t.TempDir()
	frames := []spxdebug.Frame{
		{Source: filepath.Join(root, "Calf.spx"), Line: 3},
		{Source: filepath.Join(root, "Other.spx"), Line: 7},
	}
	s := session{config: RunConfig{Mode: "launch"}, backend: &breakpointBackend{lines: make(map[string][]int)}, breakpoints: make(map[string]fileBreakpoints)}
	var id int
	for _, name := range []string{"first", "second"} {
		link := filepath.Join(workspace, name)
		if err := os.Symlink(root, link); err != nil {
			t.Skipf("directory symlink unavailable: %v", err)
		}
		s.setProject(link)
		if name == "first" {
			id = setEditorBreakpoints(t, &s, "Calf.spx", 3)[0].Id
		}
		stack := s.inspect(frames).stackTrace(dap.StackTraceArguments{ThreadId: 1})
		for i, frame := range stack.StackFrames {
			want := filepath.Join(link, filepath.Base(frames[i].Source))
			if frame.Source.Path != want {
				t.Fatalf("stack source = %q, want %q", frame.Source.Path, want)
			}
		}
		if got := s.breakpoints[frames[0].Source].hitIDs(3); id == 0 || !slices.Equal(got, []int{id}) {
			t.Fatalf("breakpoint ID %d, hit IDs %v", id, got)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
}

func TestQueuedEventsOwnTheirSnapshots(t *testing.T) {
	queue := make(chan any, 2)
	sink := engineEvents{ctx: t.Context(), queue: queue}
	lines := []int{7}
	vars := []spxdebug.Variable{{Name: "count", Value: "1"}}
	files := map[string][]int{"Game.spx": lines}
	sink.Loaded(files)
	delete(files, "Game.spx")
	receiver := &spxdebug.Variable{Name: "this", Children: vars}
	frames := []spxdebug.Frame{{Source: "Game.spx", Line: 7, Variables: vars, Receiver: receiver}}
	sink.Stopped(spxdebug.Stop{Frames: frames})
	frames[0].Line = 9
	receiver.Name = "changed"
	lines[0], vars[0].Value = 8, "2" // backend reuses buffers before the editor reads
	if got := (<-queue).(executableLines)["Game.spx"]; !slices.Equal(got, []int{7}) {
		t.Fatalf("queued executable lines = %v", got)
	}
	if got := (<-queue).(spxdebug.Stop); got.Frames[0].Variables[0].Value != "1" || got.Frames[0].Receiver.Name != "this" || got.Frames[0].Receiver.Children[0].Value != "1" || got.Frames[0].Line != 7 || got.Reason != "breakpoint" {
		t.Fatalf("queued stop = %+v", got)
	}
}

func TestInspectSuspendedCalls(t *testing.T) {
	s := session{}
	values := []spxdebug.Variable{{Name: "id", Value: "99"}}
	fields := []spxdebug.Variable{
		{Name: "id", Value: "1"},
		{Name: "gid", Value: "2"},
		{Name: "scores", Type: "[]int", Indexed: true, Children: []spxdebug.Variable{{Name: "[0]", Value: "3"}, {Name: "[1]", Value: "7"}}},
	}
	calls := []spxdebug.Frame{
		{Source: "Calf.spx", Line: 5, Function: "score", Variables: values, Receiver: &spxdebug.Variable{Name: "this", Type: "*main.Calf", Value: "*main.Calf", Children: fields}},
		{Source: "main.spx", Line: 10, Function: "main", Variables: []spxdebug.Variable{{Name: "score", Value: "42"}}},
	}
	s.stopped = s.inspect(calls)
	// A stop without frames must leave the current stack and handles usable.
	s.reportStop(spxdebug.Stop{})
	stack := s.stopped.stackTrace(dap.StackTraceArguments{ThreadId: 1, StartFrame: 1, Levels: 1})
	if stack.TotalFrames != 2 || len(stack.StackFrames) != 1 || stack.StackFrames[0].Name != "main" || stack.StackFrames[0].Source.Name != "main.spx" {
		t.Fatalf("paged stack: %+v", stack)
	}
	top, caller := s.stopped.frames[0].Id, stack.StackFrames[0].Id
	evaluate := func(id int, expression string, wantOK bool) dap.EvaluateResponseBody {
		t.Helper()
		msg := requestResponse(t, &s, &dap.EvaluateRequest{Request: dap.Request{Command: "evaluate"}, Arguments: dap.EvaluateArguments{FrameId: id, Expression: expression}})
		if msg.GetResponse().Success != wantOK {
			t.Fatalf("evaluate %q: %+v", expression, msg)
		}
		if wantOK {
			return msg.(*dap.EvaluateResponse).Body
		}
		return dap.EvaluateResponseBody{}
	}
	ref := evaluate(top, "this.scores", true).VariablesReference
	scopes := requestResponse(t, &s, &dap.ScopesRequest{Request: dap.Request{Command: "scopes"}, Arguments: dap.ScopesArguments{FrameId: top}})
	root := scopes.(*dap.ScopesResponse).Body.Scopes[0]
	children := s.stopped.variables(dap.VariablesArguments{VariablesReference: root.VariablesReference}).Variables
	if root.Name != "Script variables" || root.PresentationHint != "locals" || root.NamedVariables != len(children) || len(children) != 4 {
		t.Fatalf("expected this, local id, gid and scores in scope: %+v", root)
	}
	for name, want := range map[string]string{"id": "99", "this.id": "1", "gid": "2", "this.gid": "2", "scores[1]": "7"} {
		if got := evaluate(top, name, true).Result; got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
	evaluate(caller, "gid", false)
	if ref == 0 || evaluate(0, "this.scores[1]", true).Result != "7" || evaluate(caller, "score", true).Result != "42" {
		t.Fatal("incorrect value or reference for the selected frame")
	}
	evaluate(caller, "this.scores", false)
	evaluate(top, "len(this.scores)", false)
	page := s.stopped.variables(dap.VariablesArguments{VariablesReference: ref, Start: 1, Count: 1, Filter: "indexed"})
	if len(page.Variables) != 1 || page.Variables[0].EvaluateName != "this.scores[1]" {
		t.Fatalf("paged indexed children: %+v", page)
	}
	if got := s.stopped.variables(dap.VariablesArguments{VariablesReference: ref, Filter: "named"}); len(got.Variables) != 0 {
		t.Fatalf("named filter returned indexed values: %+v", got)
	}
	calls[0].Variables = append(values, spxdebug.Variable{Name: "this", Value: "12"})
	s.stopped = s.inspect(calls)
	current := s.stopped.frames[0].Id
	if evaluate(current, "this", true).Result != "12" || evaluate(current, "gid", true).Result != "2" {
		t.Fatal("a local named this should shadow only the receiver")
	}
	evaluate(current, "this.id", false)
	evaluate(top, "this", false)
	if scopes := s.stopped.scopes(top).Scopes; scopes == nil || len(scopes) != 0 {
		t.Fatalf("stale frame returned scopes: %+v", scopes)
	}
	if got := s.stopped.variables(dap.VariablesArguments{VariablesReference: ref}); len(got.Variables) != 0 {
		t.Fatalf("stale reference returned new variables: %+v", got)
	}
}

func TestStructuredMapKeyHasNoEvaluateName(t *testing.T) {
	s := session{}
	stop := s.inspect([]spxdebug.Frame{{Variables: []spxdebug.Variable{{
		Name: "table", Children: []spxdebug.Variable{{
			Name: "entry 0", Children: []spxdebug.Variable{{Name: "key", Value: "complex key"}, {Name: "value", Value: "42"}},
		}},
	}}}})
	frame := stop.locals[stop.frames[0].Id]
	table := frame.expressions["table"]
	entry := stop.groups[table.VariablesReference].vars[0]
	pair := stop.groups[entry.VariablesReference].vars
	if entry.EvaluateName != "" || len(frame.expressions) != 1 || len(pair) != 2 || pair[1].EvaluateName != "" || pair[1].Value != "42" {
		t.Fatalf("map entry %+v, children %+v, captured paths %v", entry, pair, frame.expressions)
	}
}

func recordMessages(out io.Writer) func(dap.Message) error {
	return func(msg dap.Message) error { return dap.WriteProtocolMessage(out, msg) }
}
