// SPDX-License-Identifier: Apache-2.0

// Package adapter exposes native SPX script breakpoints over the Debug Adapter Protocol.
package adapter

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/spxdebug"
)

// RunConfig describes the game selected for a DAP launch or attach.
type RunConfig struct {
	Mode     string // "launch" or "attach"
	Project  string
	Headless bool
	NoDebug  bool
}

// Backend connects the adapter to an SPX engine session. SetBreakpoints replaces
// the list for one absolute source path. Canceling game stops and reaps the engine.
// Canceling only editor releases a suspended script while Run waits for the game.
// Run reports ProcessStarted once the engine starts and finishes delivering events
// before it returns.
type Backend interface {
	Run(game, editor context.Context, config RunConfig, events Events) error
	SetBreakpoints(path string, lines []int)
	Resume(action string) error
}

// Events includes the game PID and optional local debugger socket, supplied
// by the launcher independently of the interpreted script connection.
type Events interface {
	spxdebug.Events
	ProcessStarted(name string, pid int, goHostSocket string)
}

type session struct {
	backend                 Backend
	write                   func(dap.Message) error
	run                     *engineRun
	seq                     int
	writeErr                error
	config                  RunConfig
	editorProject           string
	defaultProject          string
	pendingStart            *dap.Request // launch, attach or restart awaiting a process
	initialized             bool
	lineOffset, firstColumn int
	nextBreakpoint          int
	breakpoints             map[string]fileBreakpoints // keyed by engine path
	locations               executableLines            // nil until the current program is bound
	nextHandle              int
	stopped                 *inspection
}

// Each run owns its event queue. Cancellation may produce final output and an
// exit, both of which belong to the old process when restarting a session.
type engineRun struct {
	queue      <-chan any
	terminate  context.CancelFunc
	detach     context.CancelFunc
	exitErr    error
	terminated bool
}

type executableLines map[string][]int // sorted executable lines from one program binding

type engineEvents struct {
	ctx   context.Context
	queue chan<- any
}

// goHostProcessEvent tells the editor whether this run supports Go host attach
// and supplies the Linux supervisor socket when available.
type goHostProcessEvent struct {
	dap.Event
	Body struct {
		dap.ProcessEventBody
		GoHostDebuggable bool   `json:"spxGoHostDebuggable"`
		GoHostSocket     string `json:"spxGoHostSocket,omitempty"`
	} `json:"body"`
}

// Serve runs one DAP session. defaultProject supplies the project root for
// attach, or the default for launch. On editor disconnect, attached games
// resume and run to completion unless termination was requested.
// Closable transports are closed before waiting for a detached game to exit.
func Serve(ctx context.Context, in io.Reader, out io.Writer, defaultProject string, backend Backend) error {
	return serve(ctx, in, out, defaultProject, backend, nil)
}

// ExitCode reports the game status to both DAP and the terminal that launched it.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ProcessState != nil {
		if code := exit.ExitCode(); code >= 0 {
			return code
		}
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
	}
	return 1
}

func serve(ctx context.Context, in io.Reader, out io.Writer, defaultProject string, backend Backend, claim func(string) bool) (result error) {
	project, err := fileutil.AbsFrom("", defaultProject)
	if err != nil {
		return err
	}
	transport, cancel := context.WithCancelCause(ctx)
	write, finishWrites := messageWriter(transport, out)
	s := session{backend: backend, write: write, run: &engineRun{}, defaultProject: project, firstColumn: 1, breakpoints: make(map[string]fileBreakpoints)}
	s.setProject(project)
	var terminateOnDisconnect *bool
	var disconnectTimer *time.Timer
	// A client that stops reading can leave a response blocked in Write.
	// Interrupt both sides of a closable transport on external cancellation.
	closeTransport := func() {
		if c, ok := in.(io.Closer); ok {
			_ = c.Close()
		}
		if c, ok := out.(io.Closer); ok {
			_ = c.Close()
		}
	}
	unblock := context.AfterFunc(ctx, closeTransport)
	defer func() {
		if disconnectTimer != nil {
			disconnectTimer.Stop()
		}
		unblock()
		if cause := context.Cause(transport); cause != nil {
			result = cause
			if errors.Is(cause, io.EOF) {
				result = nil
			}
		}
		cancel(nil)
		terminate := s.config.Mode != "attach"
		if terminateOnDisconnect != nil {
			terminate = *terminateOnDisconnect
		}
		s.run.disconnect(terminate)
		closeTransport()
		finishWrites()
		err := s.run.wait()
		if s.config.Mode == "attach" && !s.run.terminated {
			result = errors.Join(result, err)
		}
	}()

	// Retain the original transport in closeTransport even when pairing has
	// already buffered part of the next request.
	stream := in
	if claim != nil {
		stream, err = s.pair(in, claim)
		if err != nil {
			return err
		}
	}
	requests := make(chan incoming)
	go readRequests(transport, cancel, stream, requests)

	for s.writeErr == nil {
		select {
		case <-transport.Done():
			return context.Cause(transport)
		case input := <-requests:
			if errors.Is(input.err, io.EOF) {
				return nil
			}
			if input.err != nil {
				return input.err
			}
			if q, ok := input.request.(*dap.DisconnectRequest); ok {
				terminateOnDisconnect = input.terminateDebuggee
				defer cancelAfterGrace(cancel, io.EOF).Stop()
				if s.pendingStart != nil {
					s.reject(s.pendingStart, "Disconnected before the engine started")
				}
				s.respond(q, &dap.DisconnectResponse{})
				return s.writeErr
			}
			s.handleRequest(ctx, input.request)
			if disconnectTimer != nil && s.run.queue != nil {
				// A restart accepted during the post-exit grace period owns a new run.
				disconnectTimer.Stop()
				disconnectTimer = nil
			}
		case msg, open := <-s.run.queue:
			if open {
				s.handleEngineEvent(msg)
				continue
			}
			s.run.queue = nil
			// Allow final events, including their writes, to drain before disconnect.
			disconnectTimer = cancelAfterGrace(cancel, io.EOF)
			s.reportExit()
		}
	}
	return s.writeErr
}

func (s *session) startEngine(ctx context.Context) {
	if ctx.Err() != nil || s.writeErr != nil {
		return
	}
	game, terminate := context.WithCancel(ctx)
	editor, detach := context.WithCancel(ctx)
	queue := make(chan any, 16)
	run := &engineRun{queue: queue, terminate: terminate, detach: detach}
	events := engineEvents{editor, queue}
	config := s.config
	go func() {
		defer terminate()
		defer detach()
		run.exitErr = s.backend.Run(game, editor, config, events)
		close(queue) // A receiver sees all earlier events before it observes the exit.
	}()
	s.run = run
}

func (s *session) handleEngineEvent(msg any) {
	switch msg := msg.(type) {
	case *goHostProcessEvent:
		msg.Body.GoHostDebuggable = !s.config.NoDebug
		s.respond(s.pendingStart, &dap.Response{})
		s.pendingStart = nil
		s.event("process", msg)
	case executableLines:
		s.setLocations(msg)
	case spxdebug.Stop:
		s.reportStop(msg)
	case *dap.OutputEvent:
		s.event("output", msg)
	}
}

func (s *session) reportExit() {
	err := s.run.exitErr
	if s.pendingStart != nil {
		if err == nil {
			err = errors.New("engine exited before reporting its process")
			s.run.exitErr = err
		}
		s.reject(s.pendingStart, err.Error())
		s.pendingStart = nil
	}
	s.stopped = nil
	if err != nil {
		s.event("output", outputEvent("stderr", err.Error()+"\n"))
	}
	s.event("exited", &dap.ExitedEvent{Body: dap.ExitedEventBody{ExitCode: ExitCode(err)}})
	s.event("terminated", &dap.TerminatedEvent{})
}

func (run *engineRun) stop() {
	run.terminated = true
	run.terminate()
}

func (run *engineRun) disconnect(terminate bool) {
	if run.queue == nil {
		return
	}
	if terminate {
		run.stop()
	}
	run.detach()
}

func (run *engineRun) wait() error {
	if run.queue != nil {
		for range run.queue {
		}
	}
	return run.exitErr
}

func (e engineEvents) ProcessStarted(name string, pid int, goHostSocket string) {
	ev := &goHostProcessEvent{}
	ev.Body.ProcessEventBody = dap.ProcessEventBody{Name: name, SystemProcessId: pid, IsLocalProcess: true, StartMethod: "launch"}
	ev.Body.GoHostSocket = goHostSocket
	e.send(ev)
}

func (e engineEvents) Stopped(stop spxdebug.Stop) {
	stop.Frames = slices.Clone(stop.Frames)
	for i := range stop.Frames {
		frame := &stop.Frames[i]
		frame.Source = filepath.Clean(frame.Source)
		frame.Variables = cloneVariables(frame.Variables)
		if frame.Receiver != nil {
			receiver := *frame.Receiver
			receiver.Children = cloneVariables(receiver.Children)
			frame.Receiver = &receiver
		}
	}
	if stop.Reason == "" {
		stop.Reason = "breakpoint"
	}
	e.send(stop)
}

func (e engineEvents) Loaded(files map[string][]int) {
	locations := make(executableLines, len(files))
	for path, executable := range files {
		lines := slices.Clone(executable)
		slices.Sort(lines)
		locations[filepath.Clean(path)] = lines
	}
	e.send(locations)
}

func (e engineEvents) Output(category, text string) { e.send(outputEvent(category, text)) }

func (e engineEvents) send(event any) {
	select {
	case e.queue <- event:
	case <-e.ctx.Done():
	}
}

func cloneVariables(vars []spxdebug.Variable) []spxdebug.Variable {
	vars = slices.Clone(vars)
	for i := range vars {
		vars[i].Children = cloneVariables(vars[i].Children)
	}
	return vars
}
