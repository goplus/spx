// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"context"
	"encoding/json"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/base/fileutil"
)

type launchArguments struct {
	ProjectDir *string
	Headless   *bool
	NoDebug    *bool
}

func (s *session) handleRequest(ctx context.Context, req dap.RequestMessage) {
	switch q := req.(type) {
	case *dap.InitializeRequest:
		s.initialize(q)
	case dap.LaunchAttachRequest:
		if !s.initialized || s.config.Mode != "" {
			s.reject(q, "Launch or attach requires an initialized, unused session")
			return
		}
		var args launchArguments
		if err := decodeArguments(q.GetArguments(), &args); err != nil {
			s.reject(q, err.Error())
			return
		}
		s.begin(q, args)
	case *dap.ConfigurationDoneRequest:
		if s.pendingStart == nil || s.run.queue != nil {
			s.reject(q, "No launch or attach is awaiting configuration")
			return
		}
		s.respond(q, &dap.ConfigurationDoneResponse{})
		s.startEngine(ctx)
	case *dap.TerminateRequest:
		if s.run.queue == nil {
			s.reject(q, "No active script to terminate")
			return
		}
		s.respond(q, &dap.TerminateResponse{})
		s.run.stop()
	case *dap.RestartRequest:
		s.restart(ctx, q)
	case *dap.SetBreakpointsRequest:
		s.setBreakpoints(q)
	case *dap.SetExceptionBreakpointsRequest:
		s.respond(q, &dap.SetExceptionBreakpointsResponse{})
	case *dap.ThreadsRequest:
		s.respond(q, &dap.ThreadsResponse{Body: dap.ThreadsResponseBody{Threads: []dap.Thread{{Id: scriptThreadID, Name: "SPX script"}}}})
	case *dap.StackTraceRequest:
		s.respond(q, &dap.StackTraceResponse{Body: s.stopped.stackTrace(q.Arguments)})
	case *dap.ScopesRequest:
		s.respond(q, &dap.ScopesResponse{Body: s.stopped.scopes(q.Arguments.FrameId)})
	case *dap.VariablesRequest:
		s.respond(q, &dap.VariablesResponse{Body: s.stopped.variables(q.Arguments)})
	case *dap.EvaluateRequest:
		s.evaluate(q)
	case *dap.ContinueRequest:
		s.resume(q, q.Arguments.ThreadId, &dap.ContinueResponse{Body: dap.ContinueResponseBody{AllThreadsContinued: true}})
	case *dap.NextRequest:
		s.resume(q, q.Arguments.ThreadId, &dap.NextResponse{})
	case *dap.StepInRequest:
		s.resume(q, q.Arguments.ThreadId, &dap.StepInResponse{})
	case *dap.StepOutRequest:
		s.resume(q, q.Arguments.ThreadId, &dap.StepOutResponse{})
	default:
		s.reject(req, "Unsupported request: "+req.GetRequest().Command)
	}
}

func (s *session) initialize(q *dap.InitializeRequest) {
	if s.initialized {
		s.reject(q, "Session is already initialized")
		return
	}
	if format := q.Arguments.PathFormat; format != "" && format != "path" {
		s.reject(q, "SPX requires native file paths")
		return
	}
	s.initialized = true
	if !q.Arguments.LinesStartAt1 {
		s.lineOffset = 1
	}
	if !q.Arguments.ColumnsStartAt1 {
		s.firstColumn = 0
	}
	s.respond(q, &dap.InitializeResponse{Body: dap.Capabilities{
		SupportsConfigurationDoneRequest: true, SupportsRestartRequest: true, SupportsEvaluateForHovers: true,
		SupportsTerminateRequest: true, SupportTerminateDebuggee: true,
	}})
}

func (s *session) restart(ctx context.Context, q *dap.RestartRequest) {
	if s.config.Mode == "" || s.pendingStart != nil {
		s.reject(q, "No active script to restart")
		return
	}
	var restart struct{ Arguments launchArguments }
	if err := decodeArguments(q.Arguments, &restart); err != nil {
		s.reject(q, err.Error())
		return
	}
	if err := s.configure(s.config.Mode, restart.Arguments); err != nil {
		s.reject(q, err.Error())
		return
	}
	s.run.disconnect(true)
	s.run.wait()
	s.stopped = nil
	s.pendingStart = q.GetRequest()
	s.setLocations(nil)
	s.startEngine(ctx)
}

func (s *session) begin(q dap.LaunchAttachRequest, args launchArguments) {
	mode := q.GetRequest().Command
	if err := s.configure(mode, args); err != nil {
		s.reject(q, err.Error())
		return
	}
	s.pendingStart = q.GetRequest()
	s.config.Mode = mode
	s.event("initialized", &dap.InitializedEvent{})
}

func (s *session) configure(mode string, args launchArguments) error {
	if mode == "launch" && args.ProjectDir != nil {
		dir, err := fileutil.AbsFrom(s.defaultProject, *args.ProjectDir)
		if err != nil {
			return err
		}
		s.setProject(dir)
	}
	if mode == "launch" && args.NoDebug != nil {
		s.config.NoDebug = *args.NoDebug
	}
	if args.Headless != nil {
		s.config.Headless = *args.Headless
	}
	return nil
}

func (s *session) resume(q dap.RequestMessage, threadID int, response dap.ResponseMessage) {
	if s.stopped == nil || threadID != scriptThreadID {
		s.reject(q, "No suspended script on this thread")
		return
	}
	if err := s.backend.Resume(q.GetRequest().Command); err != nil {
		s.reject(q, err.Error())
		return
	}
	s.stopped = nil
	s.respond(q, response)
}

func decodeArguments(raw json.RawMessage, dest any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dest)
}
