// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"

	"github.com/goplus/ixgo"
	"golang.org/x/tools/go/ast/astutil"
	"golang.org/x/tools/go/ssa"
)

const statementPackage = "spx.local/debug/statement"
const statementAPI = `package statement
const True = true
const False = false
func Entry(pos int) bool
`

// These names exist only in the in-memory debug AST; Go identifiers cannot
// contain '$'. User declarations, including shadowed builtins, stay untouched.
const markerImport = "$spxdebug"
const firstVisit = "$spxFirst"
const classReceiver = "$spxReceiver"
const caseValue = "$spxCaseValue"

// LoadScript instruments the debug program. The returned callback binds only
// the entries that survive SSA construction and any subsequent optimization.
func (c *Client) LoadScript(ctx *ixgo.Context, source []byte) (*ssa.Package, func(), error) {
	file, err := ctx.ParseFile("main.go", source)
	if err != nil {
		return nil, nil, err
	}
	physical := ctx.FileSet.File(file.Pos())
	m := statementBuilder{file: physical, lines: sourceLines(physical, file.Comments)}
	if len(m.lines) > 0 {
		m.entries = make(map[token.Pos]location)
		m.instrument(file)
	}
	if len(m.entries) > 0 {
		if ctx.SourcePackage(statementPackage) == nil {
			if err := ctx.AddImportFile(statementPackage, "statement.go", statementAPI); err != nil {
				return nil, nil, err
			}
		}
		ctx.RegisterExternal(statementPackage+".Entry", func(pos int) bool { c.statement(pos); return true })
		astutil.AddNamedImport(ctx.FileSet, file, markerImport, statementPackage)
		if len(m.typeSwitches) != 0 {
			// Go checks whether the original guard is used across all its
			// cases. Keep that diagnostic before introducing debugger uses.
			if err := checkTypeSwitchGuards(ctx, file, source); err != nil {
				return nil, nil, err
			}
			for _, s := range m.typeSwitches {
				bindTypeSwitch(s)
			}
		}
	}
	pkg, err := ctx.LoadAstFile(file.Name.Name, file)
	if err != nil {
		return nil, nil, err
	}
	entries := m.entries
	return pkg, func() { c.bind(pkg, entries) }, nil
}

func checkTypeSwitchGuards(ctx *ixgo.Context, file *ast.File, source []byte) error {
	name := file.Name.Name
	// A partial check in non-strict mode could print warnings again on retry.
	if ctx.Mode&ixgo.EnableNoStrict == 0 {
		check := ixgo.SourcePackage{Context: ctx, Package: types.NewPackage(name, name), Files: []*ast.File{file}}
		if err := check.Load(); err == nil {
			return nil
		}
	}
	// The full loader knows about custom builtins and embed data. It can add
	// initializers to the AST, so validate a fresh copy before instrumenting.
	original, err := ctx.ParseFile("main.go", source)
	if err != nil {
		return err
	}
	_, err = ctx.LoadAstFile(name, original)
	return err
}

func (m *statementBuilder) instrument(file *ast.File) {
	spx := slices.ContainsFunc(file.Imports, func(imp *ast.ImportSpec) bool {
		return imp.Path.Value == strconv.Quote(spxPackagePath)
	})
	// Function bodies own their nested closures. Stop here to avoid walking
	// the instrumentation added while visiting a declaration or initializer.
	ast.Inspect(file, func(n ast.Node) bool {
		switch fn := n.(type) {
		case *ast.FuncDecl:
			receiver := spx && fn.Recv != nil && len(fn.Recv.List[0].Names) == 1 && fn.Recv.List[0].Names[0].Name == "this"
			m.function(fn.Recv, fn.Type, fn.Body, receiver)
		case *ast.FuncLit:
			m.function(nil, fn.Type, fn.Body, false)
		default:
			return true
		}
		return false
	})
}

func isStatementEntry(call *ssa.Call) bool {
	fn := call.Common().StaticCallee()
	if fn == nil || fn.Pkg == nil || fn.Pkg.Pkg.Path() != statementPackage || fn.Name() != "Entry" {
		return false
	}
	id, ok := call.Call.Args[0].(*ssa.Const)
	if !ok {
		return false
	}
	value, exact := constant.Int64Val(id.Value)
	return exact && value == int64(call.Pos())
}

type statementBuilder struct {
	file         *token.File
	lines        map[int]location
	entries      map[token.Pos]location
	typeSwitches []*ast.TypeSwitchStmt
}

func (m *statementBuilder) function(recv *ast.FieldList, signature *ast.FuncType, body *ast.BlockStmt, receiver bool) {
	if body == nil {
		return
	}
	// Separate goto targets from break/continue targets. Goto must run the
	// entry before a labeled statement. Break and continue still target the
	// original loop, switch or select, even if instrumentation adds a block.
	beforeNested := len(m.entries)
	beforeSwitches := len(m.typeSwitches)
	f := functionStatements{statementBuilder: m}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			m.function(nil, n.Type, n.Body, receiver)
			return false
		case *ast.BranchStmt:
			if n.Label == nil {
				break
			}
			if f.labels == nil {
				f.labels = make(map[string]labelUses)
			}
			name := n.Label.Name
			uses := f.labels[name]
			if n.Tok == token.GOTO {
				uses.jump = true
			} else {
				uses.control = true
				n.Label.Name = "$" + name
			}
			f.labels[name] = uses
		}
		return true
	})
	before := len(m.entries)
	body.List = f.list(body.List, location{})
	if len(m.entries) == beforeNested {
		m.typeSwitches = m.typeSwitches[:beforeSwitches]
		return
	}
	var observe []ast.Stmt
	if recv != nil && receiver {
		// A stable alias also captures the class instance in nested event
		// handlers, independently of local variables named this.
		observe = append(observe, assignment(classReceiver, token.DEFINE, ast.NewIdent("this")))
	}
	if len(m.entries) != before {
		// DebugRefs observe the enclosing instance, arguments and named results
		// once on entry, including in closures that never read a class field.
		if receiver {
			observe = append(observe, assignment("_", token.ASSIGN, ast.NewIdent(classReceiver)))
		}
		for _, fields := range []*ast.FieldList{recv, signature.Params, signature.Results} {
			if fields == nil {
				continue
			}
			for _, field := range fields.List {
				for _, name := range field.Names {
					if name.Name != "_" {
						value := &ast.Ident{NamePos: name.Pos(), Name: name.Name}
						observe = append(observe, assignment("_", token.ASSIGN, value))
					}
				}
			}
		}
	}
	if len(observe) > 0 {
		body.List = append(observe, body.List...)
	}
}

type functionStatements struct {
	*statementBuilder
	labels map[string]labelUses
}

type labelUses struct{ jump, control bool }

func (f *functionStatements) loc(pos token.Pos) location {
	return f.lines[f.file.PositionFor(pos, false).Line]
}

func assignment(name string, op token.Token, value ast.Expr) *ast.AssignStmt {
	return &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(name)}, Tok: op, Rhs: []ast.Expr{value}}
}

func markerMember(name string) *ast.SelectorExpr {
	return &ast.SelectorExpr{X: ast.NewIdent(markerImport), Sel: ast.NewIdent(name)}
}

func (f *functionStatements) entry(pos token.Pos, loc location) *ast.CallExpr {
	f.entries[pos] = loc
	return &ast.CallExpr{
		Fun: markerMember("Entry"), Lparen: pos,
		Args:   []ast.Expr{&ast.BasicLit{Kind: token.INT, Value: strconv.Itoa(int(pos))}},
		Rparen: pos, // an empty case ends at this call, just after its colon
	}
}

func (f *functionStatements) list(stmts []ast.Stmt, previous location) []ast.Stmt {
	result := make([]ast.Stmt, 0, len(stmts))
	for _, stmt := range stmts {
		result, previous = f.appendStatement(result, stmt, previous)
	}
	return result
}

func (f *functionStatements) appendStatement(out []ast.Stmt, stmt ast.Stmt, previous location) ([]ast.Stmt, location) {
	// Move goto targets ahead of the entry. A break/continue label stays
	// attached to its original statement, including in a chain of labels.
	target := stmt
	link := &target
	for {
		label, ok := (*link).(*ast.LabeledStmt)
		if !ok {
			break
		}
		name := label.Label.Name
		uses := f.labels[name]
		if uses.jump {
			out = append(out, &ast.LabeledStmt{Label: label.Label, Colon: label.Colon, Stmt: &ast.EmptyStmt{Semicolon: label.Colon}})
			previous = location{}
			if !uses.control {
				*link = label.Stmt
				continue
			}
		}
		if uses.control {
			label.Label = ast.NewIdent("$" + name)
		}
		link = &label.Stmt
	}
	stmt = *link
	pos := stmt.Pos()
	loc := f.loc(pos)
	fresh := loc.source != "" && loc != previous
	switch s := stmt.(type) {
	case *ast.ForStmt, *ast.RangeStmt:
		loop, loc := f.loop(stmt, target, previous)
		return append(out, loop), loc
	case *ast.BlockStmt:
		s.List = f.list(s.List, previous)
		fresh = false
	case *ast.EmptyStmt:
		return append(out, target), previous
	case *ast.DeclStmt:
		if s.Decl.(*ast.GenDecl).Tok != token.VAR {
			return append(out, target), previous
		}
	case *ast.IfStmt:
		s.Body.List = f.list(s.Body.List, loc)
		switch otherwise := s.Else.(type) {
		case *ast.BlockStmt:
			otherwise.List = f.list(otherwise.List, loc)
		case *ast.IfStmt:
			parts, _ := f.appendStatement(nil, otherwise, loc)
			s.Else = &ast.BlockStmt{Lbrace: otherwise.Pos(), List: parts, Rbrace: otherwise.End() - 1}
		}
	case *ast.SwitchStmt:
		f.clauses(s.Body, loc)
	case *ast.TypeSwitchStmt:
		f.clauses(s.Body, loc)
		if _, ok := s.Assign.(*ast.AssignStmt); ok {
			f.typeSwitches = append(f.typeSwitches, s)
		}
	case *ast.SelectStmt:
		f.clauses(s.Body, loc)
	}
	if fresh {
		out = append(out, &ast.ExprStmt{X: f.entry(pos, loc)})
	}
	return append(out, target), loc
}

// Type-switch variables have different types and lifetimes in each case, but
// all their implicit declarations share the guard position. Make each binding
// explicit at its colon so SSA reports its initial value before the case stop
// and an address taken in another clause cannot hide it.
func bindTypeSwitch(s *ast.TypeSwitchStmt) {
	guard := s.Assign.(*ast.AssignStmt)
	name := guard.Lhs[0].(*ast.Ident)
	guard.Lhs[0] = &ast.Ident{NamePos: name.Pos(), Name: caseValue}
	for _, stmt := range s.Body.List {
		c := stmt.(*ast.CaseClause)
		variable := &ast.Ident{NamePos: c.Colon, Name: name.Name}
		declare := &ast.AssignStmt{Lhs: []ast.Expr{variable}, Tok: token.DEFINE, Rhs: []ast.Expr{ast.NewIdent(caseValue)}}
		// A guard need only be used in one case, unlike an ordinary local.
		use := assignment("_", token.ASSIGN, ast.NewIdent(name.Name))
		c.Body = append([]ast.Stmt{declare, use}, c.Body...)
	}
}

func (f *functionStatements) clauses(body *ast.BlockStmt, loc location) {
	for _, clause := range body.List {
		var stmts *[]ast.Stmt
		var colon token.Pos
		switch c := clause.(type) {
		case *ast.CaseClause:
			stmts, colon = &c.Body, c.Colon
		case *ast.CommClause:
			stmts, colon = &c.Body, c.Colon
		}
		// XGo maps the case keyword. The colon marks entry into the selected
		// branch, after any receive variables have been assigned.
		if branch := f.loc(clause.Pos()); branch.source != "" && branch != loc {
			*stmts = append([]ast.Stmt{&ast.ExprStmt{X: f.entry(colon, branch)}}, f.list(*stmts, branch)...)
		} else {
			*stmts = f.list(*stmts, loc)
		}
	}
}

// Keep the original init, post, range expression and control transfers. On
// entry the source line is visited before evaluating init or the iterable.
// Later visits happen at each condition check or successful range iteration.
func (f *functionStatements) loop(stmt, target ast.Stmt, previous location) (ast.Stmt, location) {
	var body *ast.BlockStmt
	var cond *ast.Expr
	pos := stmt.Pos()
	var again token.Pos
	// XGo can place the source directive between 'for' and its header.
	switch s := stmt.(type) {
	case *ast.ForStmt:
		body = s.Body
		if f.loc(pos).source == "" && s.Init != nil {
			pos = s.Init.Pos()
		}
		if s.Cond != nil {
			cond, again = &s.Cond, s.Cond.Pos()
			if f.loc(pos).source == "" {
				pos = again
			}
		}
	case *ast.RangeStmt:
		body, again = s.Body, s.Body.Lbrace
		if f.loc(pos).source == "" {
			pos = s.Range
		}
	}
	loc := f.loc(pos)
	body.List = f.list(body.List, loc)
	if loc.source == "" {
		return target, loc
	}
	if f.loc(again) != loc {
		again = pos
	}
	// Use untyped constants from the instrumentation package so user declarations
	// can shadow true, false and bool, including a loop condition of a defined type.
	var initial ast.Expr = markerMember("True")
	if loc != previous {
		initial = f.entry(pos, loc)
	}
	var prologue []ast.Stmt
	before := []ast.Stmt{assignment(firstVisit, token.DEFINE, initial)}
	if _, ranged := stmt.(*ast.RangeStmt); ranged {
		// A range-over-func yield captures this invocation's first-visit
		// flag. Observe its address on both sides to identify its caller,
		// including when an iterator reenters the same source loop.
		cell := func() ast.Stmt {
			return assignment("_", token.ASSIGN, &ast.UnaryExpr{Op: token.AND, X: ast.NewIdent(firstVisit)})
		}
		before = append(before, cell())
		prologue = append(prologue, cell())
	}
	if cond != nil {
		check := &ast.BinaryExpr{X: ast.NewIdent(firstVisit), Op: token.LOR, Y: f.entry(again, loc)}
		test := &ast.BinaryExpr{X: *cond, Op: token.EQL, Y: markerMember("True")}
		*cond = &ast.BinaryExpr{X: check, Op: token.LAND, Y: test}
	} else {
		check := &ast.IfStmt{
			Cond: &ast.UnaryExpr{Op: token.NOT, X: ast.NewIdent(firstVisit)},
			Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ExprStmt{X: f.entry(again, loc)}}},
		}
		prologue = append(prologue, check)
	}
	prologue = append(prologue, assignment(firstVisit, token.ASSIGN, markerMember("False")))
	body.List = append(prologue, body.List...)
	return &ast.BlockStmt{Lbrace: pos, List: append(before, target), Rbrace: target.End() - 1}, loc
}
