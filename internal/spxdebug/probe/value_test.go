// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"go/ast"
	"go/token"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/goplus/ixgo"
	_ "github.com/goplus/ixgo/pkg/io"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"golang.org/x/tools/go/ssa"
)

func field(t *testing.T, variable spxdebug.Variable, name string) spxdebug.Variable {
	t.Helper()
	return namedVariable(t, variable.Children, name)
}

func namedVariable(t *testing.T, vars []spxdebug.Variable, name string) spxdebug.Variable {
	t.Helper()
	for _, child := range vars {
		if child.Name == name {
			return child
		}
	}
	t.Fatalf("missing %q in %+v", name, vars)
	return spxdebug.Variable{}
}

func checkFrameValue(t *testing.T, frame spxdebug.Frame, name, want string) {
	t.Helper()
	if got := namedVariable(t, frame.Variables, name).Value; got != want {
		t.Errorf("%s:%d: %s = %q, want %q", frame.Source, frame.Line, name, got, want)
	}
}

type panicString string

func (panicString) String() string { panic("debugger called String") }

func TestSnapshotValueCopiesAndBounds(t *testing.T) {
	type node struct {
		msg   panicString
		next  *node
		clock time.Time
	}
	n := &node{msg: "hello"}
	n.next = n
	s := newValueSnapshot(reflect.TypeFor[node]().PkgPath())
	describe := func(name string, value any) spxdebug.Variable {
		return s.describeRef(name, value, false, false)
	}
	root := describe("copy", *n)
	if got := field(t, root, "msg").Value; got != `"hello"` {
		t.Fatalf("msg = %s", got)
	}
	if next := field(t, root, "next"); len(next.Children) != 0 || !strings.Contains(next.Value, "not captured") {
		t.Fatalf("nested pointer = %+v", next)
	}
	if host := field(t, root, "clock"); !strings.Contains(host.Value, "host") || len(host.Children) != 0 {
		t.Fatalf("host = %+v", host)
	}
	bounded := describe("matrix", [1][1][1][1][1]int{})
	for range maxValueDepth {
		bounded = field(t, bounded, "[0]")
	}
	if len(bounded.Children) != 0 || !strings.Contains(bounded.Value, "showing 0 of") {
		t.Fatalf("depth limit = %+v", bounded)
	}
	var items [100][maxValueChildren]int
	result := describe("items", items)
	if !result.Indexed || len(result.Children) >= len(items) || !strings.Contains(result.Value, "showing") || s.remaining != 0 {
		t.Fatalf("unexpected budget: remaining = %d, result = %s", s.remaining, result.Value)
	}
	if describe("next", [1]int{1}).Children != nil {
		t.Fatal("snapshot reset the stop-wide expansion budget")
	}
	s = newValueSnapshot("main")
	if got := describe("array", [2]int{1, 2}); !got.Indexed || field(t, got, "[1]").Value != "2" {
		t.Fatalf("array = %+v", got)
	}
	if got := describe("nil", (*node)(nil)); got.Value != "nil" || got.Type == "nil" {
		t.Fatalf("typed nil = %+v", got)
	}
	if got := describe("nil", nil); got.Value != "nil" {
		t.Fatalf("nil = %+v", got)
	}
}

func TestSnapshotInterpretedLocalStorage(t *testing.T) {
	const source = `package main
type Calf struct{ score int }
var shared map[string]int
var sink int
func (this *Calf) run() {
	local := map[string]int{"z": 11, "a": this.score}
	escaped := map[string]int{"x": 3}
	shared = escaped
	point := &Calf{score: 8}
	items := []int{point.score, 9}
	nested := map[int][]int{0: items}
	own := []int{4, 6}
	sink = local["a"] + escaped["x"] + items[0] + nested[0][1] + own[1]
}
func main() { (&Calf{score: 7}).run() }
`
	ctx := ixgo.NewContext(0)
	observed := make(map[string]spxdebug.Variable)
	functions := make(map[string]*scriptFunction)
	ctx.SetDebug(func(info *ixgo.DebugInfo) {
		obj, value, ok := info.AsVar()
		if !ok {
			return
		}
		switch obj.Name() {
		case "local", "escaped", "this", "point", "items", "own", "nested":
			s := newValueSnapshot("main")
			fn := functions[info.FunctionName()]
			ref := fn.refs[debugRefKey{info.Expr, obj, info.IsAddr}].ref
			if ref == nil {
				t.Fatalf("missing unique reference for %s", obj)
			}
			observed[obj.Name()] = s.describeRef(obj.Name(), value, info.IsAddr, fn.private[ref.X])
		}
	})
	pkg, err := ctx.LoadFile("main.go", source)
	if err != nil {
		t.Fatal(err)
	}
	for fn := range scriptFunctions(pkg) {
		functions[fn.String()] = inspectFunction(fn, nil, nil)
	}
	if _, err := ctx.RunPkg(pkg, "main.go", nil); err != nil {
		t.Fatal(err)
	}
	if got := observed["this"]; got.Type != "*main.Calf" || len(got.Children) != 0 {
		t.Fatalf("receiver = %+v", got)
	}
	if got := field(t, observed["point"], "score"); got.Type != "int" || got.Value != "8" {
		t.Fatalf("private struct pointer = %+v", got)
	}
	if got := field(t, observed["own"], "[1]"); got.Value != "6" {
		t.Fatalf("private slice = %+v", got)
	}
	if got := field(t, observed["nested"], "[0]"); !strings.Contains(got.Value, "elements not captured") || len(got.Children) != 0 {
		t.Fatalf("slice reachable through private map = %+v", got)
	}
	local := observed["local"]
	if got := field(t, local, `["a"]`); got.Value != "7" || local.Children[0].Name != got.Name {
		t.Fatalf("local = %+v", local)
	}
	if got := observed["escaped"]; len(got.Children) != 0 || !strings.Contains(got.Value, "entries not captured") {
		t.Fatalf("escaped = %+v", got)
	}
}

func TestSharedDebugReference(t *testing.T) {
	expr := ast.NewIdent("value")
	a := &ssa.DebugRef{Expr: expr, X: new(ssa.Alloc)}
	same := *a
	b := &ssa.DebugRef{Expr: expr, X: new(ssa.Alloc)}
	key := debugRefKey{expr: expr}
	f := scriptFunction{refs: make(map[debugRefKey]debugSite)}
	for _, tt := range []struct {
		ref  *ssa.DebugRef
		call token.Pos
		want debugSite
	}{
		{a, 10, debugSite{a, 10}},
		{&same, 10, debugSite{&same, 10}},
		{a, 20, debugSite{ref: a}},
		{b, 20, debugSite{}},
		{b, 20, debugSite{}},
	} {
		f.bindRef(tt.ref, tt.call)
		if got := f.refs[key]; got != tt.want {
			t.Fatalf("bindRef(%p, %d) = %+v, want %+v", tt.ref, tt.call, got, tt.want)
		}
	}
}

// These writes run outside the interpreter hooks, as they can when a script
// hands storage to a native callback. The game itself never reads it here.
func TestSnapshotSharedReferences(t *testing.T) {
	m := map[int]int{}
	items := make([]int, 1)
	var array [2]int
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 10000 {
			m[i%10] = i
			items[0] = i
			array[0] = i
		}
	}()
	s := newValueSnapshot("main")
	var seen bool
	for range 1000 {
		for _, v := range []spxdebug.Variable{
			s.describeRef("m", m, false, false),
			s.describeRef("items", items, false, false),
			s.describeRef("ptr", &array, false, false),
			s.describeRef("address", &array, true, false),
			s.describeRef("element", &array[0], true, false),
		} {
			if len(v.Children) != 0 || !strings.Contains(v.Value, "not captured") && v.Value != "<unavailable>" {
				seen = true
			}
		}
	}
	<-done
	if seen {
		t.Fatal("read shared storage without an owning allocation")
	}
}

func TestSnapshotCompoundMapKeys(t *testing.T) {
	snapshot := newValueSnapshot("main")
	m := map[any]string{int(1): "one", int64(1): "sixty-four"}
	out := spxdebug.Variable{Type: "map[any]string"}
	snapshot.expandMap(&out, reflect.ValueOf(m))
	got := make(map[string]string)
	for _, entry := range out.Children {
		key := field(t, entry, "key")
		got[key.Type] = field(t, entry, "value").Value
	}
	if got["int"] != `"one"` || got["int64"] != `"sixty-four"` {
		t.Fatalf("compound entries = %+v", out)
	}
}

func TestSnapshotLiteralValues(t *testing.T) {
	s := newValueSnapshot("main")
	long := strings.Repeat("a", maxValueText+1)
	unicodeLimit := strings.Repeat("猫", maxValueText-1) + "🐈"
	for _, tt := range []struct {
		input any
		want  string
	}{
		{uint64(1<<63 + 1), "9223372036854775809"},
		{float32(1.25), "1.25"},
		{complex(-1, 2), "(-1+2i)"},
		{(chan int)(nil), "nil"},
		{(func())(nil), "nil"},
		{long, strconv.Quote(long[:maxValueText]) + "…"},
		{unicodeLimit, strconv.Quote(unicodeLimit)},
		{unicodeLimit + "尾", strconv.Quote(unicodeLimit) + "…"},
	} {
		v := s.describeRef("v", tt.input, false, false)
		if v.Value != tt.want {
			t.Errorf("%T: got %q, want %q", tt.input, v.Value, tt.want)
		}
	}
	const structPrefix = "struct { X"
	longType := reflect.StructOf([]reflect.StructField{{Name: "X" + strings.Repeat("猫", maxValueText), Type: reflect.TypeFor[int]()}})
	variable := s.variable("v", reflect.Zero(longType), 0, false)
	if want := structPrefix + strings.Repeat("猫", maxValueText-len(structPrefix)) + "…"; variable.Type != want {
		t.Errorf("type text = %q, want %q", variable.Type, want)
	}
	for _, tt := range []struct {
		input any
		key   string
	}{
		{map[bool]int{false: 123}, "[false]"},
		{map[string]int{unicodeLimit: 123}, "[" + strconv.Quote(unicodeLimit) + "]"},
		{map[uint16]int{50000: 123}, "[50000]"},
	} {
		m := s.describeRef("m", tt.input, false, true)
		if got := field(t, m, tt.key).Value; got != "123" {
			t.Errorf("%T: got %s", tt.input, got)
		}
	}
	var n uint16 = 42
	p := s.describeRef("p", &n, false, true)
	if got := field(t, p, "*").Value; got != "42" {
		t.Fatalf("private pointer = %+v", p)
	}
}

func TestCompoundMapEntryRespectsLastSnapshotNode(t *testing.T) {
	s := newValueSnapshot("main")
	s.remaining = 1
	result := s.describeRef("m", map[any]int{1: 42}, false, true)
	if len(result.Children) != 1 || s.remaining != 0 {
		t.Fatalf("remaining = %d, map = %+v", s.remaining, result)
	}
	entry := result.Children[0]
	if len(entry.Children) != 0 || entry.Value != "map entry (showing 0 of 2)" {
		t.Fatalf("truncated entry = %+v", entry)
	}
}

func TestSnapshotStorageAcrossScriptCalls(t *testing.T) {
	const source = `package main
var shared *int
var sharedSlice []int
func publish(p *int) { shared = p }
var callback = publish
func update(p *int, depth int) {
 if depth == 0 { *p = 17; return }
 update(p, depth-1)
}
func main() {
 values := [2]int{}
 local := &values[1]
 update(local, 2)
 escaped := new(int)
 publish(escaped)
 dynamic := new(int)
 callback(dynamic)
 items := make([]int, 2, 3)
 sharedSlice = append(items, 1)
 //line storage.spx:2
 _ = *local + *escaped + *dynamic + items[0]
}`
	s := startScript(t, source)
	s.breakAt("storage.spx", 2)
	frame := s.expectStop("storage.spx", 2, "breakpoint")
	if cell := namedVariable(t, frame.Variables, "local"); field(t, cell, "*").Value != "17" {
		t.Fatalf("local element after recursive call = %+v", cell)
	}
	for _, name := range []string{"escaped", "dynamic"} {
		v := namedVariable(t, frame.Variables, name)
		if v.Value != "*int (pointee not captured)" || len(v.Children) != 0 {
			t.Errorf("%s = %+v", name, v)
		}
	}
	if items := namedVariable(t, frame.Variables, "items"); items.Value != "[]int (len=2, elements not captured)" || len(items.Children) != 0 {
		t.Errorf("slice sharing its backing array with a global = %+v", items)
	}
	s.continueToExit()
}

func TestSnapshotDuringNativeGoCall(t *testing.T) {
	const source = `package main
import "io"
var sink int
func main() {
	r, w := io.Pipe()
	buf := make([]byte, 2)
	go io.ReadFull(r, buf)
	w.Write([]byte{1})
	count := 2
	private := map[int]int{1: count}
	//line Native.spx:2:1
	sink = len(buf) + private[1]
	w.Close()
}`
	s := startScript(t, source)
	s.breakAt("Native.spx", 2)
	frame := s.expectStop("Native.spx", 2, "breakpoint")
	if buf := namedVariable(t, frame.Variables, "buf"); len(buf.Children) != 0 || !strings.Contains(buf.Value, "elements not captured") {
		t.Fatalf("buffer being filled by io.ReadFull = %+v", buf)
	}
	checkFrameValue(t, frame, "count", "2")
	if v := field(t, namedVariable(t, frame.Variables, "private"), "[1]"); v.Value != "2" {
		t.Fatalf("private map entry = %+v", v)
	}
	s.continueToExit()
}
