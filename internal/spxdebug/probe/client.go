// SPDX-License-Identifier: Apache-2.0

// Package probe connects the native ixgo interpreter to a local SPX debug adapter.
package probe

import (
	"encoding/json"
	"go/token"
	"go/types"
	"net"
	"sync"
	"time"

	"github.com/goplus/ixgo"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"golang.org/x/tools/go/ssa"
)

// Client implements ispx.ScriptDebugger. Only the active debug session
// enables the interpreter hooks. A lost editor connection resumes the game.
type Client struct {
	conn    net.Conn
	enc     *json.Encoder
	writeMu sync.Mutex

	mu          sync.Mutex
	breakpoints map[location]bool
	functions   map[*ssa.Function]*scriptFunction
	pkg         *types.Package
	stacks      map[uint64]*invocation
	paused      *pause
	step        *pause // origin of the pending step
	closed      bool
}

type pause struct {
	goroutine uint64
	frame     *invocation
	resume    chan struct{}
	command   string // set when the editor steps from this pause
}

// Close releases a suspended interpreter and closes the connection.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	c.unbindLocked()
	_ = c.conn.Close()
}

// Unbind releases this program's callbacks. Keep the editor's breakpoints
// and connection so the next build can publish locations and stop again.
func (c *Client) Unbind() {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A resume may arrive while the old stop is still writing to the socket.
	_ = c.conn.SetWriteDeadline(time.Now())
	c.unbindLocked()
}

// Enter and Leave track only invocations with mapped script source. A native
// callback can reenter ixgo on the same goroutine, or start a separate one.
func (c *Client) Enter(info *ixgo.FuncInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fn := c.functions[info.Function]; fn != nil {
		id := ixgo.GoroutineID()
		c.stacks[id] = &invocation{caller: c.stacks[id], fn: fn}
	}
}

func (c *Client) Leave(info *ixgo.FuncInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fn := c.functions[info.Function]
	if fn == nil {
		return
	}
	id := ixgo.GoroutineID()
	frame := c.stacks[id]
	if frame == nil || frame.fn != fn {
		return
	}
	if frame.caller != nil {
		c.stacks[id] = frame.caller
		return
	}
	delete(c.stacks, id)
	if c.step != nil && c.step.goroutine == id {
		c.step = nil
	}
}

// DebugRefs observe values. Only statement entries can suspend execution.
func (c *Client) Debug(info *ixgo.DebugInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	frame := c.stacks[ixgo.GoroutineID()]
	if frame == nil || frame.fn.name != info.FunctionName() {
		return
	}
	object := info.Object()
	site, ok := frame.fn.refs[debugRefKey{info.Expr, object, info.IsAddr}]
	if !ok {
		return
	}
	if site.call.IsValid() {
		frame.scopePos = site.call
	}
	if site.ref == nil {
		if obj, ok := object.(*types.Var); ok {
			delete(frame.values, obj)
		}
		return
	}
	if obj, value, ok := info.AsVar(); ok {
		frame.observe(obj, observation{site.ref, value})
	}
}

func (c *Client) unbindLocked() {
	c.step = nil
	c.resumeLocked(spxdebug.Continue)
	c.stacks = nil
	c.functions = nil
	c.pkg = nil
}

func (c *Client) bind(pkg *ssa.Package, entries map[token.Pos]location) {
	functions, locations := bindStatements(entries, pkg)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.functions = functions
	c.pkg = pkg.Pkg
	c.stacks = make(map[uint64]*invocation)
	c.step = nil
	c.mu.Unlock()
	_ = c.send(spxdebug.Message{Type: spxdebug.Locations, Locations: locations}, nil)
}

func (c *Client) resumeLocked(command string) {
	if p := c.paused; p != nil {
		if command != spxdebug.Continue && p.frame != nil {
			p.command = command
			c.step = p
		}
		c.paused = nil
		close(p.resume)
	}
}

func (c *Client) stopReasonLocked(loc location, id uint64, current *invocation) string {
	if c.stacks[id] != current {
		return ""
	}
	if c.breakpoints[loc] {
		return "breakpoint"
	}
	s := c.step
	if s == nil || s.goroutine != id {
		return ""
	}
	if s.command == spxdebug.StepIn {
		if current.hasAncestorOrSelf(s.frame) || s.frame.hasAncestorOrSelf(current) {
			return "step"
		}
		return ""
	}
	from, to := s.frame.sourceFrame(), current.sourceFrame()
	if s.command == spxdebug.StepOver && from == to {
		return "step"
	}
	// An iterator can yield back into its caller before it returns. A step
	// over or out must wait for the origin to leave the physical stack.
	if !current.hasAncestorOrSelf(from) {
		for caller := from.sourceCaller(); caller != nil; caller = caller.sourceCaller() {
			if caller.sourceFrame() == to {
				return "step"
			}
		}
	}
	return ""
}

func (c *Client) statement(site int) {
	pos := token.Pos(site)
	id := ixgo.GoroutineID()
	c.mu.Lock()
	frame := c.stacks[id]
	if frame == nil {
		c.mu.Unlock()
		return
	}
	loc, ok := frame.fn.entries[pos]
	if !ok {
		c.mu.Unlock()
		return
	}
	frame.scopePos = pos
	if frame.pos != pos {
		// Keep shadowed outer bindings until their lexical scope ends.
		for v := range frame.values {
			if scope := v.Parent(); scope != nil && !scope.Contains(pos) {
				delete(frame.values, v)
			}
		}
		frame.pos = pos
	}
	reason := c.stopReasonLocked(loc, id, frame)
	if reason == "" {
		c.mu.Unlock()
		return
	}
	defer engine.PauseScriptBudget()()
	for c.paused != nil {
		// Waiting behind another stop also suspends this script. The editor
		// may remove the pending breakpoint or disconnect in the meantime.
		resume := c.paused.resume
		c.mu.Unlock()
		<-resume
		c.mu.Lock()
		reason = c.stopReasonLocked(loc, id, frame)
		if reason == "" {
			c.mu.Unlock()
			return
		}
	}
	p := &pause{goroutine: id, frame: frame, resume: make(chan struct{})}
	c.paused = p
	c.step = nil
	pkg := c.pkg
	c.mu.Unlock()

	msg := stopped(pkg, frame, reason)
	_ = c.send(msg, p)
	<-p.resume
}
