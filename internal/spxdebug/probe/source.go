// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"go/ast"
	"go/token"
	"go/types"
	"io/fs"
	"iter"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/ssa"
)

type location struct {
	source string
	line   int
}

// ixgo reports source expressions at runtime. Each bound SSA function owns
// its own index, including generic instances that share an expression.
type debugRefKey struct {
	expr   ast.Expr
	object types.Object
	isAddr bool
}

type debugSite struct {
	ref  *ssa.DebugRef
	call token.Pos
}

type scriptFunction struct {
	*ssa.Function
	name        string
	refs        map[debugRefKey]debugSite
	locals      map[*types.Var]bool // true when a value remains valid until the next assignment
	private     storageOwnership
	entries     map[token.Pos]location
	class       *scriptClass
	receiverPos token.Pos
}

var lineDirective = regexp.MustCompile(`^//line (.+\.(spx|xgo|gox|gop|gmx)):([0-9]+)(:[0-9]+)?$`)

// XGo emits a //line comment immediately above each lowered statement. Some
// comments are indented, which the Go parser does not treat as directives.
// Match physical positions to the comments without changing the input to ixgo.
func sourceLines(file *token.File, comments []*ast.CommentGroup) map[int]location {
	lines := make(map[int]location)
	for _, group := range comments {
		for _, comment := range group.List {
			m := lineDirective.FindStringSubmatch(comment.Text)
			if m == nil {
				continue
			}
			name := path.Clean(strings.ReplaceAll(m[1], "\\", "/"))
			line, err := strconv.Atoi(m[3])
			if err == nil && line > 0 && fs.ValidPath(name) {
				lines[file.PositionFor(comment.Pos(), false).Line+1] = location{name, line}
			}
		}
	}
	return lines
}

func instructions(fn *ssa.Function) iter.Seq[ssa.Instruction] {
	return func(yield func(ssa.Instruction) bool) {
		for _, block := range fn.Blocks {
			for _, ins := range block.Instrs {
				if !yield(ins) {
					return
				}
			}
		}
	}
}

// Walk the local functions whose SSA can run in the interpreter. The engine
// can invoke methods directly, and function operands include closures, method
// values and generic instantiations passed around without a static call.
func scriptFunctions(pkg *ssa.Package) map[*ssa.Function]bool {
	seen := make(map[*ssa.Function]bool)
	var visit func(*ssa.Function)
	visit = func(fn *ssa.Function) {
		if fn == nil || seen[fn] {
			return
		}
		seen[fn] = true
		for _, child := range fn.AnonFuncs {
			visit(child)
		}
		var operands [8]*ssa.Value
		for instr := range instructions(fn) {
			for _, operand := range instr.Operands(operands[:0]) {
				callee, ok := (*operand).(*ssa.Function)
				// Instances and bound methods have no SSA package. Their
				// declared object still identifies the defining package.
				if ok && (callee.Pkg == pkg || callee.Object() != nil && callee.Object().Pkg() == pkg.Pkg) {
					visit(callee)
				}
			}
		}
	}
	for _, member := range pkg.Members {
		switch m := member.(type) {
		case *ssa.Function:
			visit(m)
		case *ssa.Type:
			if named, ok := m.Type().(*types.Named); ok {
				for method := range named.Methods() {
					visit(pkg.Prog.FuncValue(method))
				}
			}
		}
	}
	// An interface call has no concrete function operand. Its receiver's
	// runtime method set supplies the implementation, including generic instances.
	for _, typ := range pkg.Prog.RuntimeTypes() {
		if types.IsInterface(typ) {
			continue
		}
		for sel := range pkg.Prog.MethodSets.MethodSet(typ).Methods() {
			if sel.Obj().Pkg() == pkg.Pkg {
				visit(pkg.Prog.MethodValue(sel))
			}
		}
	}
	return seen
}

// Index only entry calls retained in the compiled program. An instantiated
// generic function can share token positions with its declaration.
func bindStatements(entries map[token.Pos]location, pkg *ssa.Package) (map[*ssa.Function]*scriptFunction, map[string][]int) {
	functions := make(map[*ssa.Function]*scriptFunction)
	locations := make(map[string][]int)
	if len(entries) == 0 {
		return functions, locations
	}
	all := scriptFunctions(pkg)
	immutable := immutableCaptures(all)
	classes := inspectClasses(pkg, all)
	for fn := range all {
		var f *scriptFunction
		for instruction := range instructions(fn) {
			call, ok := instruction.(*ssa.Call)
			if !ok {
				continue
			}
			pos := call.Pos()
			loc, mapped := entries[pos]
			if !mapped || !isStatementEntry(call) {
				continue
			}
			if f == nil {
				f = inspectFunction(fn, immutable, classes)
				functions[fn] = f
			}
			f.entries[pos] = loc
			locations[loc.source] = append(locations[loc.source], loc.line)
		}
	}
	for name, rows := range locations {
		slices.Sort(rows)
		locations[name] = slices.Compact(rows)
	}
	return functions, locations
}

func inspectFunction(fn *ssa.Function, immutable map[token.Pos]bool, classes scriptClasses) *scriptFunction {
	f := &scriptFunction{
		Function: fn, name: fn.String(), refs: make(map[debugRefKey]debugSite),
		locals: make(map[*types.Var]bool), private: make(storageOwnership),
		entries: make(map[token.Pos]location),
	}
	if receiver := methodReceiver(fn); receiver != nil {
		f.class = classes[namedBase(receiver.Type())]
		f.receiverPos = receiver.Pos()
	}
	for _, p := range fn.Params {
		if v, ok := p.Object().(*types.Var); ok {
			f.locals[v] = true
		}
	}
	// A lifted local has a DebugRef for each assignment. A declaration
	// without one (e.g. a zero-initialized variable in a loop) can execute
	// again without reporting its new value. A captured or address-taken
	// local can also change in a different invocation or through an alias.
	memory := make(map[token.Pos]bool)
	for _, v := range fn.FreeVars {
		memory[v.Pos()] = true
	}
	var lastRef *ssa.DebugRef
	for inst := range instructions(fn) {
		switch v := inst.(type) {
		case *ssa.Alloc:
			memory[v.Pos()] = true
		case *ssa.Call:
			// ixgo reports DebugRefs but has no hook for the call instruction.
			// Record its lexical position on the preceding executed DebugRef.
			if lastRef != nil {
				var call token.Pos
				if lastRef.Block() == v.Block() && !isStatementEntry(v) {
					call = v.Pos()
				}
				f.bindRef(lastRef, call)
				lastRef = nil
			}
		case *ssa.DebugRef:
			f.bindRef(lastRef, token.NoPos)
			lastRef = v
			obj, ok := v.Object().(*types.Var)
			if !ok || obj.IsField() || obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope() {
				continue
			}
			f.private.inspect(v.X)
			f.locals[obj] = f.locals[obj] || v.Pos() == obj.Pos()
			if v.IsAddr {
				memory[obj.Pos()] = true
			}
		}
	}
	f.bindRef(lastRef, token.NoPos)
	for v := range f.locals {
		if memory[v.Pos()] {
			f.locals[v] = immutable[v.Pos()]
		}
	}
	return f
}

func (f *scriptFunction) bindRef(ref *ssa.DebugRef, call token.Pos) {
	if ref == nil {
		return
	}
	key := debugRefKey{ref.Expr, ref.Object(), ref.IsAddr}
	site := debugSite{ref, call}
	if prev, ok := f.refs[key]; ok {
		// A source event shared by multiple SSA references can only report
		// an operand or call site that all those references agree on.
		if prev.ref == nil || prev.ref.X != ref.X {
			site.ref = nil
		}
		if prev.call != call {
			site.call = token.NoPos
		}
	}
	f.refs[key] = site
}
