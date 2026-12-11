// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"go/token"

	"golang.org/x/tools/go/ssa"
)

// storageOwnership is populated while binding a function and read-only once
// execution starts. Derived addresses share the proof for their allocation.
type storageOwnership map[ssa.Value]bool

func (ownership storageOwnership) inspect(v ssa.Value) bool {
	if private, ok := ownership[v]; ok {
		return private
	}
	var private bool
	switch x := v.(type) {
	case *ssa.FieldAddr:
		private = ownership.inspect(x.X)
	case *ssa.IndexAddr:
		private = ownership.inspect(x.X)
	case *ssa.Slice:
		private = ownership.inspect(x.X)
	case *ssa.Alloc, *ssa.MakeSlice, *ssa.MakeMap:
		private = localUses(v, make(map[ssa.Value]bool))
	default:
		return false
	}
	ownership[v] = private
	return private
}

func localUses(v ssa.Value, seen map[ssa.Value]bool) bool {
	if seen[v] {
		return true
	}
	seen[v] = true
	for _, use := range *v.Referrers() {
		switch op := use.(type) {
		case *ssa.DebugRef, *ssa.Lookup, *ssa.Index, *ssa.Range, *ssa.BinOp:
		case *ssa.UnOp:
			if op.Op != token.MUL {
				return false
			}
		case *ssa.FieldAddr, *ssa.IndexAddr, *ssa.Slice:
			if !localUses(use.(ssa.Value), seen) {
				return false
			}
		case *ssa.Store:
			if !storesOnlyThrough(op, v) {
				return false
			}
		case *ssa.MapUpdate:
			if op.Map != v || op.Value == v || op.Key == v {
				return false
			}
		case *ssa.Call:
			if !localCall(&op.Call, v, seen) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// A synchronous script helper can update a caller's local cell without
// sharing it. Native calls and dynamically dispatched calls have unknown uses.
func localCall(call *ssa.CallCommon, v ssa.Value, seen map[ssa.Value]bool) bool {
	if builtin, ok := call.Value.(*ssa.Builtin); ok {
		switch builtin.Name() {
		case "len", "cap", "clear", "delete":
			return len(call.Args) > 0 && call.Args[0] == v
		}
		return false
	}
	fn := call.StaticCallee()
	if fn == nil || fn.Pkg != v.Parent().Pkg || len(fn.Blocks) == 0 || len(fn.Params) != len(call.Args) {
		return false
	}
	for i, arg := range call.Args {
		if arg == v && !localUses(fn.Params[i], seen) {
			return false
		}
	}
	return true
}

// A closure often captures the address of its receiver. Its pointer value is
// still stable if the declaring cell is only initialized, and every closure
// that shares it only reads it. Check even closures without script lines.
func immutableCaptures(functions map[*ssa.Function]bool) map[token.Pos]bool {
	// Membership marks a candidate. Its value becomes true only when a
	// qualifying allocation is found. Any write disqualifies every copy.
	candidates := make(map[token.Pos]bool)
	for fn := range functions {
		for _, cell := range fn.FreeVars {
			candidates[cell.Pos()] = false
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	for fn := range functions {
		for _, cell := range fn.FreeVars {
			if _, candidate := candidates[cell.Pos()]; candidate && !onlyReadsCell(cell, nil, functions) {
				delete(candidates, cell.Pos())
			}
		}
		for _, b := range fn.Blocks {
			for i, ins := range b.Instrs {
				alloc, ok := ins.(*ssa.Alloc)
				if !ok {
					continue
				}
				if _, candidate := candidates[alloc.Pos()]; !candidate {
					continue
				}
				var init *ssa.Store
				if i+1 < len(b.Instrs) {
					init, _ = b.Instrs[i+1].(*ssa.Store)
				}
				// Only a single cell per invocation may be remembered.
				if b == fn.Blocks[0] && onlyReadsCell(alloc, init, functions) {
					candidates[alloc.Pos()] = true
				} else {
					delete(candidates, alloc.Pos())
				}
			}
		}
	}
	return candidates
}

func onlyReadsCell(cell ssa.Value, init *ssa.Store, functions map[*ssa.Function]bool) bool {
	for _, use := range *cell.Referrers() {
		switch op := use.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if op.Op != token.MUL {
				return false
			}
		case *ssa.Store:
			if op != init || !storesOnlyThrough(op, cell) {
				return false
			}
		case *ssa.MakeClosure:
			fn, ok := op.Fn.(*ssa.Function)
			if !ok || !functions[fn] {
				return false
			}
			for i, binding := range op.Bindings {
				if binding == cell && fn.FreeVars[i].Pos() != cell.Pos() {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

// A store through the address leaves it with its owner. Storing the address
// as the value can expose it to other code.
func storesOnlyThrough(store *ssa.Store, addr ssa.Value) bool {
	return store.Addr == addr && store.Val != addr
}
