// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"go/token"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug"
)

const scriptThreadID = 1

// All handles refer to immutable data from one stop. The session allocates
// new IDs after a resume so late editor requests cannot read a different stop.
type inspection struct {
	frames []dap.StackFrame
	locals map[int]frameVariables
	groups map[int]variableGroup
}

type frameVariables struct {
	root        int
	expressions map[string]*dap.Variable // Points into immutable variable groups.
}

type variableGroup struct {
	indexed bool
	vars    []dap.Variable
}

func (s *session) reportStop(stop spxdebug.Stop) {
	if len(stop.Frames) == 0 {
		return
	}
	s.stopped = s.inspect(stop.Frames)
	top := stop.Frames[0]
	body := dap.StoppedEventBody{Reason: stop.Reason, ThreadId: scriptThreadID}
	if stop.Reason == "breakpoint" {
		body.HitBreakpointIds = s.breakpoints[top.Source].hitIDs(top.Line)
	}
	s.event("stopped", &dap.StoppedEvent{Body: body})
}

func (s *session) evaluate(q *dap.EvaluateRequest) {
	if s.stopped == nil {
		s.reject(q, "No suspended script to inspect")
		return
	}
	id := q.Arguments.FrameId
	if id == 0 {
		id = s.stopped.frames[0].Id
	}
	v := s.stopped.locals[id].expressions[strings.TrimSpace(q.Arguments.Expression)]
	if v == nil {
		s.reject(q, "No captured variable with this name or field/index path in the selected frame")
		return
	}
	s.respond(q, &dap.EvaluateResponse{Body: dap.EvaluateResponseBody{
		Result: v.Value, Type: v.Type, VariablesReference: v.VariablesReference,
		NamedVariables: v.NamedVariables, IndexedVariables: v.IndexedVariables,
	}})
}

func (s *session) newHandle() int {
	s.nextHandle++
	return s.nextHandle
}

func (s *session) inspect(frames []spxdebug.Frame) *inspection {
	stop := &inspection{
		frames: slices.Grow([]dap.StackFrame(nil), len(frames)),
		locals: make(map[int]frameVariables),
		groups: make(map[int]variableGroup),
	}
	for _, f := range frames {
		name := f.Function
		if name == "" {
			name = filepath.Base(f.Source)
		}
		id := s.newHandle()
		stop.frames = append(stop.frames, dap.StackFrame{
			Id: id, Name: name, Source: s.frameSource(f.Source, f.Line),
			Line: f.Line - s.lineOffset, Column: s.firstColumn,
		})
		vars := scriptVariables(f)
		if len(vars) == 0 {
			continue
		}
		expressions := make(map[string]*dap.Variable)
		stop.locals[id] = frameVariables{
			root:        stop.addGroup(s, vars, false, "", expressions),
			expressions: expressions,
		}
	}
	return stop
}

// XGo resolves an unqualified name to the innermost local before looking on
// the receiver. Keep the qualified path available even when a local hides it.
func scriptVariables(frame spxdebug.Frame) []spxdebug.Variable {
	if frame.Receiver == nil {
		return frame.Variables
	}
	vars := make([]spxdebug.Variable, 0, len(frame.Variables)+len(frame.Receiver.Children)+1)
	vars = append(vars, frame.Variables...)
	locals := make(map[string]bool, len(vars))
	for _, v := range vars {
		locals[v.Name] = true
	}
	if !locals[frame.Receiver.Name] {
		locals[frame.Receiver.Name] = true
		vars = append(vars, *frame.Receiver)
	}
	for _, field := range frame.Receiver.Children {
		if !locals[field.Name] {
			vars = append(vars, field)
		}
	}
	return vars
}

func (stop *inspection) addGroup(s *session, values []spxdebug.Variable, indexed bool, prefix string, expressions map[string]*dap.Variable) int {
	if len(values) == 0 {
		return 0
	}
	vars := make([]dap.Variable, len(values))
	for i, value := range values {
		// Only expose paths that can be looked up in this very snapshot.
		name := variablePath(prefix, value.Name)
		childExpressions := expressions
		if name == "" || expressions == nil {
			name, childExpressions = "", nil
		}
		ref := stop.addGroup(s, value.Children, value.Indexed, name, childExpressions)
		vars[i] = dap.Variable{Name: value.Name, Type: value.Type, Value: value.Value, EvaluateName: name, VariablesReference: ref}
		v := &vars[i]
		if value.Indexed {
			v.IndexedVariables = len(value.Children)
		} else {
			v.NamedVariables = len(value.Children)
		}
		if name != "" {
			expressions[name] = v
		}
	}
	id := s.newHandle()
	stop.groups[id] = variableGroup{indexed: indexed, vars: vars}
	return id
}

func variablePath(parent, name string) string {
	if token.IsIdentifier(name) {
		if parent == "" {
			return name
		}
		return parent + "." + name
	}
	if parent != "" && strings.HasPrefix(name, "[") && strings.HasSuffix(name, "]") {
		return parent + name
	}
	return ""
}

func page[T any](values []T, start, count int) []T {
	values = values[min(max(start, 0), len(values)):]
	if count > 0 {
		values = values[:min(count, len(values))]
	}
	return values
}

func (stop *inspection) stackTrace(args dap.StackTraceArguments) dap.StackTraceResponseBody {
	if stop == nil || args.ThreadId != scriptThreadID {
		return dap.StackTraceResponseBody{StackFrames: []dap.StackFrame{}}
	}
	return dap.StackTraceResponseBody{StackFrames: page(stop.frames, args.StartFrame, args.Levels), TotalFrames: len(stop.frames)}
}

func (stop *inspection) variables(args dap.VariablesArguments) dap.VariablesResponseBody {
	if stop != nil {
		g, ok := stop.groups[args.VariablesReference]
		if ok && !(args.Filter == "named" && g.indexed || args.Filter == "indexed" && !g.indexed) {
			return dap.VariablesResponseBody{Variables: page(g.vars, args.Start, args.Count)}
		}
	}
	return dap.VariablesResponseBody{Variables: []dap.Variable{}}
}

func (stop *inspection) scopes(frameID int) dap.ScopesResponseBody {
	body := dap.ScopesResponseBody{Scopes: []dap.Scope{}}
	if stop != nil {
		if frame, ok := stop.locals[frameID]; ok {
			body.Scopes = append(body.Scopes, dap.Scope{
				Name: "Script variables", PresentationHint: "locals",
				VariablesReference: frame.root, NamedVariables: len(stop.groups[frame.root].vars),
			})
		}
	}
	return body
}
