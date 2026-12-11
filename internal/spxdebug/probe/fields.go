// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"go/token"
	"go/types"
	"reflect"
	"slices"
	"strings"

	"github.com/goplus/spx/v4/internal/spxdebug"
	"golang.org/x/tools/go/ssa"
)

const spxPackagePath = "github.com/goplus/spx/v4"

// XGo lays out each sprite as {spx.SpriteImpl; *Game; user fields} and
// the stage as {spx.Game; generated sprite links; user fields}. Select
// fields by their SSA type, never by traversing the host implementation.
type scriptClass struct {
	sprite bool
	fields []classField
}

type classField struct {
	name, typ string
	index     []int // nil when reading the field could race
}

type scriptClasses map[*types.Named]*scriptClass

func namedBase(t types.Type) *types.Named {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	n, _ := t.(*types.Named)
	return n
}

func methodReceiver(fn *ssa.Function) *types.Var {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	return fn.Signature.Recv()
}

func inspectClasses(pkg *ssa.Package, funcs map[*ssa.Function]bool) scriptClasses {
	classes := make(scriptClasses)
	for _, member := range pkg.Members {
		n, ok := member.Type().(*types.Named)
		if !ok {
			continue
		}
		st, ok := n.Underlying().(*types.Struct)
		if !ok || st.NumFields() == 0 || !st.Field(0).Embedded() {
			continue
		}
		host := namedBase(st.Field(0).Type())
		if host == nil || host.Obj().Pkg() == nil || host.Obj().Pkg().Path() != spxPackagePath {
			continue
		}
		switch host.Obj().Name() {
		case "SpriteImpl", "Game":
			classes[n] = &scriptClass{sprite: host.Obj().Name() == "SpriteImpl"}
		}
	}
	if len(classes) == 0 {
		return nil
	}

	escaped := escapedClassFields(pkg, funcs)
	for n, c := range classes {
		st := n.Underlying().(*types.Struct)
		// Consider declarations on the receiver and on its embedded stage.
		// LookupFieldOrMethod resolves shadowing and yields the reflection
		// index, including the optional stage pointer.
		collect := func(owner *types.Struct, stage bool) {
			for field := range owner.Fields() {
				if field.Embedded() || field.Name() == "_" {
					continue
				}
				link := namedBase(field.Type())
				_, ptr := types.Unalias(field.Type()).(*types.Pointer)
				if stage && ptr && classes[link] != nil && classes[link].sprite && field.Name() == link.Obj().Name() {
					continue // generated stage link to a sprite
				}
				obj, index, _ := types.LookupFieldOrMethod(n, true, pkg.Pkg, field.Name())
				if obj == field {
					if escaped == nil || escaped[field] || escaped[st.Field(index[0])] {
						index = nil
					}
					c.fields = append(c.fields, classField{field.Name(), shortText(field.Type().String()), index})
				}
			}
		}
		collect(st, !c.sprite)
		for embed := range st.Fields() {
			stage := namedBase(embed.Type())
			if c.sprite && embed.Embedded() && classes[stage] != nil && !classes[stage].sprite {
				collect(stage.Underlying().(*types.Struct), true)
			}
		}
		slices.SortFunc(c.fields, func(a, b classField) int { return strings.Compare(a.name, b.name) })
	}
	return classes
}

// SPX runs event handlers and clone initialization serially. Scripts can
// leave that execution model using Go goroutines, channels or opaque native
// calls. In those programs, or for an address that escapes ordinary field
// reads/writes, keep the declaration visible without loading live memory.
// A nil result means any field could be shared.
func escapedClassFields(pkg *ssa.Package, funcs map[*ssa.Function]bool) map[*types.Var]bool {
	escaped := make(map[*types.Var]bool)
	var operands [8]*ssa.Value
	for fn := range funcs {
		for ins := range instructions(fn) {
			for _, op := range ins.Operands(operands[:0]) {
				if g, ok := (*op).(*ssa.Global); ok && g.Pkg != pkg && mayPublish(g, ins) {
					// Imported storage can publish a script pointer or callback.
					return nil
				}
			}
			switch x := ins.(type) {
			case *ssa.Go, *ssa.Send, *ssa.Select:
				return nil
			case ssa.CallInstruction:
				if !serialCall(x, funcs) {
					return nil
				}
			case *ssa.FieldAddr:
				if fieldAddressEscapes(x) {
					st := x.X.Type().Underlying().(*types.Pointer).Elem().Underlying().(*types.Struct)
					escaped[st.Field(x.Field)] = true
				}
			}
		}
	}
	return escaped
}

// Loading or storing through the address leaves the field with its owner.
func fieldAddressEscapes(addr *ssa.FieldAddr) bool {
	return slices.ContainsFunc(*addr.Referrers(), func(ins ssa.Instruction) bool {
		switch use := ins.(type) {
		case *ssa.DebugRef:
			return false
		case *ssa.UnOp:
			return use.Op != token.MUL
		case *ssa.Store:
			return !storesOnlyThrough(use, addr)
		default:
			return true
		}
	})
}

func serialCall(ins ssa.CallInstruction, funcs map[*ssa.Function]bool) bool {
	call := ins.Common()
	if _, ok := call.Value.(*ssa.Builtin); ok {
		return true
	}
	callee := call.StaticCallee()
	if callee == nil {
		return false // an indirect call can carry a receiver or closure
	}
	if funcs[callee] && len(callee.Blocks) > 0 {
		return true
	}
	if callee.Pkg != nil {
		switch callee.Pkg.Pkg.Path() {
		case spxPackagePath, statementPackage:
			return true
		}
	}
	for _, arg := range call.Args {
		if !scalarArgument(arg, ins) {
			return false
		}
	}
	// An opaque native result can expose externally owned storage even
	// when the native call takes no arguments.
	result := ins.Value()
	return result == nil || !usedToPublish(result, nil)
}

func usedToPublish(v ssa.Value, except ssa.Instruction) bool {
	if scalarType(v.Type()) {
		return false
	}
	for _, use := range *v.Referrers() {
		if use != except && mayPublish(v, use) {
			return true
		}
	}
	return false
}

// Follow reads from external storage (e.g. os.Args[0]). Storing a script
// object or closure there lets native code reach it outside the scheduler.
func mayPublish(v ssa.Value, use ssa.Instruction) bool {
	switch op := use.(type) {
	case *ssa.DebugRef, *ssa.BinOp:
		return false
	case *ssa.Store:
		return op.Addr != v || !scalarValue(op.Val)
	case *ssa.MapUpdate:
		return op.Map != v || !scalarValue(op.Key) || !scalarValue(op.Value)
	case *ssa.Extract, *ssa.Field, *ssa.FieldAddr, *ssa.Index, *ssa.IndexAddr, *ssa.Lookup, *ssa.UnOp, *ssa.Slice:
		return usedToPublish(use.(ssa.Value), nil)
	default:
		return true
	}
}

func scalarType(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() != types.UnsafePointer && b.Kind() != types.Uintptr
}

func scalarValue(v ssa.Value) bool {
	if boxed, ok := v.(*ssa.MakeInterface); ok {
		v = boxed.X
	}
	c, ok := v.(*ssa.Const)
	return scalarType(v.Type()) || ok && c.IsNil()
}

// The compiler packs variadic arguments (including println's arguments) into
// a fresh array. A call can only receive the scalar values stored there.
func scalarArgument(v ssa.Value, call ssa.CallInstruction) bool {
	if scalarValue(v) {
		return true
	}
	s, ok := v.(*ssa.Slice)
	if !ok {
		return false
	}
	a, ok := s.X.(*ssa.Alloc)
	if !ok || a.Comment != "varargs" || !slices.Equal(*s.Referrers(), []ssa.Instruction{call}) {
		return false
	}
	// Exclude the view passed to this call and check every other use of
	// the backing array for stores of pointers or callbacks.
	return !usedToPublish(a, s)
}

func (c *scriptClass) snapshot(values *valueSnapshot, self any) *spxdebug.Variable {
	v := reflect.ValueOf(self)
	if len(c.fields) == 0 || v.Kind() != reflect.Pointer {
		return nil
	}
	instance := v.Elem()
	if instance.Kind() != reflect.Struct || instance.Type().PkgPath() != values.scriptPackage {
		return nil
	}
	typ := shortText(v.Type().String())
	receiver := &spxdebug.Variable{Name: "this", Type: typ, Value: typ}
	for _, field := range c.fields {
		if values.remaining == 0 || len(receiver.Children) >= 64 {
			break
		}
		values.remaining--
		item := spxdebug.Variable{Name: field.name, Type: field.typ, Value: "<unavailable>"}
		if field.index != nil {
			if value, err := instance.FieldByIndexErr(field.index); err == nil {
				item = values.variable(field.name, value, 0, false)
			}
		}
		receiver.Children = append(receiver.Children, item)
	}
	markTruncation(receiver, len(c.fields))
	return receiver
}
