// SPDX-License-Identifier: Apache-2.0

// Check the bridge file copied by the SPX installer. A separate dSYM or debug
// file beside the build output would not accompany the running game's bridge.
package main

import (
	"debug/dwarf"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"log"
	"os"
	"path/filepath"
)

const method = "github.com/goplus/spx/v4.(*SpriteImpl).Move__0"

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func run(args []string, stdout io.Writer) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: check-bridge-dwarf sprite_transform.go path/to/bridge ...")
	}
	source := args[0]
	// Resolve a real breakpoint line from the method body in this checkout.
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, source, nil, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	line := 0
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "Move__0" && fn.Body != nil && len(fn.Body.List) > 0 {
			last := fn.Body.List[len(fn.Body.List)-1]
			line = fset.Position(last.Pos()).Line
			break
		}
	}
	if line == 0 {
		return fmt.Errorf("%s missing from %s", method, source)
	}
	for _, image := range args[1:] {
		if err := check(image, filepath.Base(source), line); err != nil {
			return fmt.Errorf("%s: %w", image, err)
		}
		fmt.Fprintf(stdout, "%s: %s has a breakpoint at %s:%d and a float64 parameter named step with a DWARF location\n", image, method, source, line)
	}
	return nil
}

func check(path, source string, line int) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var image interface{ DWARF() (*dwarf.Data, error) }
	switch filepath.Ext(path) {
	case ".so":
		image, err = elf.NewFile(f)
	case ".dylib":
		image, err = macho.NewFile(f)
	case ".dll":
		image, err = pe.NewFile(f)
	default:
		return fmt.Errorf("unknown bridge format")
	}
	if err != nil {
		return err
	}
	data, err := image.DWARF()
	if err != nil {
		return err
	}
	r := data.Reader()
	var unit, fn *dwarf.Entry
	for fn == nil {
		e, err := r.Next()
		switch {
		case err != nil:
			return err
		case e == nil:
			return fmt.Errorf("missing DWARF function %s", method)
		case e.Tag == dwarf.TagCompileUnit:
			unit = e
		case e.Tag == dwarf.TagSubprogram && e.Val(dwarf.AttrName) == method:
			fn = e
		default:
			r.SkipChildren()
		}
	}
	if err := checkLine(data, unit, fn, source, line); err != nil {
		return err
	}
	for fn.Children {
		arg, err := r.Next()
		if err != nil {
			return err
		}
		if arg == nil || arg.Tag == 0 {
			break
		}
		if hasStepParameter(data, arg) {
			return nil
		}
		r.SkipChildren()
	}
	return fmt.Errorf("%s missing float64 parameter step or its location", method)
}

func hasStepParameter(data *dwarf.Data, e *dwarf.Entry) bool {
	offset, typed := e.Val(dwarf.AttrType).(dwarf.Offset)
	location := e.Val(dwarf.AttrLocation)
	if e.Tag != dwarf.TagFormalParameter || e.Val(dwarf.AttrName) != "step" || !typed || location == nil {
		return false
	}
	if expr, ok := location.([]byte); ok && len(expr) == 0 {
		return false // An empty location expression denotes an unavailable value.
	}
	typ, err := data.Type(offset)
	return err == nil && typ.String() == "float64"
}

func checkLine(data *dwarf.Data, unit, fn *dwarf.Entry, file string, line int) error {
	ranges, err := data.Ranges(fn)
	if err != nil {
		return err
	}
	rows, err := data.LineReader(unit)
	if err != nil {
		return err
	}
	if rows != nil {
		for _, span := range ranges {
			var row dwarf.LineEntry
			for err := rows.SeekPC(span[0], &row); err == nil && !row.EndSequence && row.Address < span[1]; err = rows.Next(&row) {
				if row.File != nil && filepath.Base(row.File.Name) == file && row.Line == line && row.IsStmt {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("%s has no executable statement at %s:%d", method, file, line)
}
