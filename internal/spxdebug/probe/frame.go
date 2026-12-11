// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"go/token"
	"go/types"
	"slices"

	"github.com/goplus/spx/v4/internal/spxdebug"
	"golang.org/x/tools/go/ssa"
)

const (
	maxStackFrames    = 64
	maxFrameVariables = 64
)

// ixgo only exposes the operand of the DebugRef currently executing. Keep
// those values per invocation, never the pooled ixgo frame or its accessor.
type observation struct {
	ref   *ssa.DebugRef
	value any
}

type invocation struct {
	caller     *invocation
	rangeOwner *invocation // invocation that owns this yield callback's range statement
	rangeCell  *bool       // first-visit flag of the active range-over-func loop
	fn         *scriptFunction
	pos        token.Pos // last mapped statement
	scopePos   token.Pos // statement entry or the call where the caller is suspended
	values     map[*types.Var]observation
	receiver   any
}

func (frame *invocation) hasAncestorOrSelf(target *invocation) bool {
	for ; frame != nil; frame = frame.caller {
		if frame == target {
			return true
		}
	}
	return false
}

func (f *invocation) sourceFrame() *invocation {
	for f.rangeOwner != nil {
		f = f.rangeOwner
	}
	return f
}

// A range body executes in its enclosing source function. Keep its current
// statement and locals, skipping the intervening yield and iterator calls.
func (f *invocation) sourceCaller() *invocation { return f.sourceFrame().caller }

func (f *invocation) observe(obj *types.Var, o observation) {
	if obj.Name() == firstVisit {
		if cell, ok := o.value.(*bool); ok && o.ref.IsAddr {
			switch o.ref.X.(type) {
			case *ssa.Alloc:
				f.rangeCell = cell
			case *ssa.FreeVar:
				for caller := f.caller; caller != nil; caller = caller.caller {
					if caller.rangeCell == cell {
						f.rangeOwner = caller
						break
					}
				}
			}
		}
		return
	}
	if obj.Name() == classReceiver {
		if !o.ref.IsAddr { // the prologue reads the receiver even when a closure captured its cell
			f.receiver = o.value
		}
		return
	}
	stable, local := f.fn.locals[obj]
	if !local {
		return
	}
	// An explicit address of one invocation-wide cell also follows changes
	// made through aliases. An allocation inside a loop can be recreated.
	if o.ref.IsAddr {
		switch v := o.ref.X.(type) {
		case *ssa.FreeVar:
			stable = true
		case *ssa.Alloc:
			stable = v.Block() == f.fn.Blocks[0]
		}
	}
	if !stable {
		return
	}
	if f.values == nil {
		f.values = make(map[*types.Var]observation)
	}
	f.values[obj] = o
}

func (f *invocation) snapshot(values *valueSnapshot, pkg *types.Package) spxdebug.Frame {
	loc := f.fn.entries[f.pos]
	source := f.sourceFrame()
	out := spxdebug.Frame{Source: loc.source, Line: loc.line, Function: source.fn.name}
	if source.fn.class != nil {
		out.Receiver = source.fn.class.snapshot(values, source.receiver)
	}
	var buf [maxFrameVariables]*types.Var
	locals := f.visibleLocals(buf[:0], pkg.Scope(), out.Receiver != nil)
	if len(locals) == 0 {
		return out
	}
	out.Variables = make([]spxdebug.Variable, len(locals))
	for i, obj := range locals {
		out.Variables[i] = f.variable(values, obj)
	}
	return out
}

func (f *invocation) variable(values *valueSnapshot, obj *types.Var) spxdebug.Variable {
	for ; f != nil; f = f.rangeOwner {
		if o, ok := f.values[obj]; ok {
			return values.describeRef(obj.Name(), o.value, o.ref.IsAddr, f.fn.private[o.ref.X])
		}
	}
	return spxdebug.Variable{Name: obj.Name(), Type: shortText(obj.Type().String()), Value: "<unavailable>"}
}

// Resolve bindings before rendering so the stopped frame allocates just the
// visible variables. File-scope imports cannot contribute a local.
func (f *invocation) visibleLocals(locals []*types.Var, pkgScope *types.Scope, hasReceiver bool) []*types.Var {
	scope := pkgScope.Innermost(f.scopePos)
	var names []string
	for s := scope; s != nil && s.Parent() != pkgScope; s = s.Parent() {
		names = append(names, s.Names()...)
	}
	slices.Sort(names)
	body := f.sourceFrame().fn.Syntax()
	for _, name := range slices.Compact(names) {
		if name == "_" || !token.IsIdentifier(name) {
			continue
		}
		// Resolve each name at the stop position so an unavailable inner
		// variable still shadows the outer binding.
		declaring, binding := scope.LookupParent(name, f.scopePos)
		obj, ok := binding.(*types.Var)
		if !ok || obj.IsField() || declaring == pkgScope || hasReceiver && name == "this" && obj.Pos() == f.fn.receiverPos {
			continue
		}
		if _, known := f.fn.locals[obj]; !known && (body == nil || obj.Pos() < body.Pos() || obj.Pos() >= body.End()) {
			continue
		}
		locals = append(locals, obj)
		if len(locals) == cap(locals) {
			break
		}
	}
	return locals
}

func stopped(pkg *types.Package, frame *invocation, reason string) spxdebug.Message {
	msg := spxdebug.Message{Type: spxdebug.Stopped, Stop: spxdebug.Stop{Reason: reason}}
	values := newValueSnapshot(pkg.Path())
	for ; frame != nil && len(msg.Frames) < maxStackFrames; frame = frame.sourceCaller() {
		if frame.pos.IsValid() {
			msg.Frames = append(msg.Frames, frame.snapshot(values, pkg))
		}
	}
	return msg
}
