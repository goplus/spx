// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/goplus/ixgo"
	_ "github.com/goplus/ixgo/pkg/embed"
	"github.com/goplus/spx/v4/internal/spxdebug"
)

func TestConstantReturnStatement(t *testing.T) {
	const script = `package main
var sink int
func answer() int {
 return 42
}
func main() {
 n := answer()
 sink = n
}`
	t.Run("breakpoint", func(t *testing.T) {
		s := breakInXGo(t, script, 4)
		s.expectStop("main.xgo", 4, "breakpoint")
		s.continueToExit()
	})
	t.Run("step in", func(t *testing.T) {
		s := breakInXGo(t, script, 7)
		s.expectStop("main.xgo", 7, "breakpoint")
		s.step(spxdebug.StepIn, "main.xgo", 4)
		caller := s.step(spxdebug.StepOver, "main.xgo", 8)
		checkFrameValue(t, caller, "n", "42")
		s.continueToExit()
	})
}

func TestStepOverShowsValuesBeforeAssignment(t *testing.T) {
	const script = `package main
var sink int
func main() {
 n := 0
 n = 1
 n++
 sink = n
}`
	s := breakInXGo(t, script, 5)
	for i, want := range []string{"0", "1", "2"} {
		reason := "breakpoint"
		if i != 0 {
			s.resume(spxdebug.StepOver)
			reason = "step"
		}
		frame := s.expectStop("main.xgo", 5+i, reason)
		checkFrameValue(t, frame, "n", want)
	}
	s.continueToExit()
}

func TestCallerScopeDuringIfCondition(t *testing.T) {
	const script = `package main
var sink int
func inside() bool {
 return true
}
func main() {
 x := 1
 if x := 42; inside() { sink = x }
 sink = x
}`
	s := breakInXGo(t, script, 4, 8, 9)
	checkFrameValue(t, s.expectStop("main.xgo", 8, "breakpoint"), "x", "1")
	s.resume(spxdebug.Continue)
	stop := s.Read(spxdebug.Stopped)
	if len(stop.Frames) != 2 || stop.Frames[0].Line != 4 || stop.Frames[1].Line != 8 {
		t.Fatalf("unexpected stack during inside(): %+v", stop.Frames)
	}
	checkFrameValue(t, stop.Frames[1], "x", "42")
	s.resume(spxdebug.Continue)
	checkFrameValue(t, s.expectStop("main.xgo", 9, "breakpoint"), "x", "1")
	s.continueToExit()
}

func TestNamedResultsAtReturn(t *testing.T) {
	const script = `package main
var shared *int
func first() (out, escaped int) {
 out = 5
 escaped = 3
 shared = &escaped
 *shared = 7
 return
}
func main() { _, _ = first() }`
	s := breakInXGo(t, script, 4, 8)
	entry := s.expectStop("main.xgo", 4, "breakpoint")
	checkFrameValue(t, entry, "out", "0")
	s.resume(spxdebug.Continue)
	result := s.expectStop("main.xgo", 8, "breakpoint")
	checkLocals(t, result, "main.xgo", 8, map[string]string{"out": "5", "escaped": "<unavailable>"})
	s.continueToExit()
}

func TestRangeHeaderOnEachIteration(t *testing.T) {
	const script = `package main
var sink int
func main() {
 items := []int{2, 3, 5}
 sum := 0
 for _, v := range items {
  if v == 3 {
   continue
  }
  sum += v
 }
 sink = sum
}`
	s := breakInXGo(t, script, 6, 12)
	for _, want := range []string{"2", "3", "5"} {
		s.expectStop("main.xgo", 6, "breakpoint")
		body := s.step(spxdebug.StepOver, "main.xgo", 7)
		checkFrameValue(t, body, "v", want)
		s.resume(spxdebug.Continue)
	}
	done := s.expectStop("main.xgo", 12, "breakpoint")
	checkFrameValue(t, done, "sum", "7")
	s.continueToExit()
}

func TestStepIteratorLoop(t *testing.T) {
	const script = `package main
var sink int
func values(yield func(int) bool) {
 if !yield(7) { return }
 yield(11)
}
func loop(seed int) {
 sink = seed
 for n := range values {
  sink += n
 }
 sink++
}
func main() {
 loop(3)
 sink++
}`
	t.Run("from enclosing function", func(t *testing.T) {
		s := breakInXGo(t, script, 8)
		s.expectStop("main.xgo", 8, "breakpoint")
		for _, value := range []string{"7", "11"} {
			s.step(spxdebug.StepOver, "main.xgo", 9)
			checkFrameValue(t, s.step(spxdebug.StepOver, "main.xgo", 10), "n", value)
		}
		s.step(spxdebug.StepOver, "main.xgo", 12)
		s.continueToExit()
	})
	t.Run("from iterator", func(t *testing.T) {
		s := breakInXGo(t, script, 8)
		s.expectStop("main.xgo", 8, "breakpoint")
		s.step(spxdebug.StepOver, "main.xgo", 9)
		s.step(spxdebug.StepIn, "main.xgo", 4)
		s.step(spxdebug.StepOver, "main.xgo", 5)
		s.step(spxdebug.StepOut, "main.xgo", 12)
		s.continueToExit()
	})
	t.Run("out of range body", func(t *testing.T) {
		s := breakInXGo(t, script, 10)
		frames := s.Read(spxdebug.Stopped).Frames
		if len(frames) != 2 || frames[0].Function != "main.loop" || frames[0].Line != 10 ||
			frames[1].Function != "main.main" || frames[1].Line != 15 {
			t.Fatalf("range body stack = %+v", frames)
		}
		checkFrameValue(t, frames[0], "n", "7")
		checkFrameValue(t, frames[0], "seed", "3")
		s.Send(spxdebug.Message{Type: spxdebug.Breakpoints})
		s.step(spxdebug.StepOut, "main.xgo", 16)
		s.continueToExit()
	})
}

func TestStepOverReentrantIterator(t *testing.T) {
	const script = `package main
var saved func(int) bool
var sink int
func iter(yield func(int) bool) {
 if saved == nil {
  saved = yield
  loop(2)
 } else {
  saved(1)
  yield(2)
 }
}
func loop(depth int) {
 sink = depth
 for n := range iter {
  sink += n
 }
}
func main() { loop(1) }`
	s := breakInXGo(t, script, 14)
	checkFrameValue(t, s.expectStop("main.xgo", 14, "breakpoint"), "depth", "1")
	s.resume(spxdebug.Continue)
	checkFrameValue(t, s.expectStop("main.xgo", 14, "breakpoint"), "depth", "2")
	s.Send(spxdebug.Message{Type: spxdebug.Breakpoints})
	s.step(spxdebug.StepOver, "main.xgo", 15)
	// The iterator yields to the first loop while both invocations are
	// active. A step from the second loop must wait for its own value.
	checkFrameValue(t, s.step(spxdebug.StepOver, "main.xgo", 16), "n", "2")
	s.continueToExit()
}

func TestSingleLineIfElseStopsOnceOnEitherPath(t *testing.T) {
	const script = `package main
var sink int
func choose(b bool) int {
 n := 0
 if b { n = 12 } else { n = 34 }
 return n
}
func main() { sink = choose(true) + choose(false) }`
	s := breakInXGo(t, script, 5)
	for _, want := range []string{"12", "34"} {
		entry := s.expectStop("main.xgo", 5, "breakpoint")
		checkFrameValue(t, entry, "n", "0")
		done := s.step(spxdebug.StepOver, "main.xgo", 6)
		checkFrameValue(t, done, "n", want)
		s.resume(spxdebug.Continue)
	}
	s.wait()
}

func TestSingleLineForRevisitsHeader(t *testing.T) {
	const script = `package main
var sink int
func main() {
 sum := 0
 for i := 1; i <= 3; i++ { sum += i }
 sink = sum
}`
	s := breakInXGo(t, script, 5, 6)
	for _, want := range []string{"0", "1", "3", "6"} {
		header := s.expectStop("main.xgo", 5, "breakpoint")
		for _, v := range header.Variables {
			if v.Name != "sum" && v.Name != "i" {
				t.Fatalf("unexpected loop variable %q", v.Name)
			}
		}
		checkFrameValue(t, header, "sum", want)
		s.resume(spxdebug.Continue)
	}
	s.expectStop("main.xgo", 6, "breakpoint")
	s.continueToExit()
}

func TestGotoReentersSwitchAndSelect(t *testing.T) {
	const script = `package main
var sink int
func main() {
 n := 0
 c := make(chan int, 1)
 c <- 17
again:
 switch n {
 case 0:
  n++
  goto again
 default:
  select {
  case v := <-c:
   n += v
   goto again
  default:
   sink = n
  }
 }
}`
	s := breakInXGo(t, script, 8, 9, 10, 12, 13, 14, 15, 17, 18)
	for _, line := range []int{8, 9, 10, 8, 12, 13, 14, 15, 8, 12, 13, 17, 18} {
		frame := s.expectStop("main.xgo", line, "breakpoint")
		switch line {
		case 14:
			checkFrameValue(t, frame, "v", "17")
		case 18:
			checkFrameValue(t, frame, "n", "18")
		}
		s.resume(spxdebug.Continue)
	}
	s.wait()
}

func TestMultilineCaseBreakpoints(t *testing.T) {
	const script = `package main
var sink int
func main() {
 switch 1 {
 case func() int {
  return 1
 }():
  sink++
 }
 ch := make(chan int, 1)
 ch <- 42
 select {
 case v := <-func() chan int {
  return ch
 }():
  sink += v
 }
}`
	s := breakInXGo(t, script, 5, 13)
	s.expectStop("main.xgo", 5, "breakpoint")
	s.step(spxdebug.StepOver, "main.xgo", 8)
	s.resume(spxdebug.Continue)
	checkFrameValue(t, s.expectStop("main.xgo", 13, "breakpoint"), "v", "42")
	s.step(spxdebug.StepOver, "main.xgo", 16)
	s.continueToExit()
}

func TestTypeSwitchCaseBindings(t *testing.T) {
	const script = `package main
var sink any
var shared *float32
func main() {
 v := 99
 for _, value := range []any{2, 5, float32(0), "s", true, nil, 1.5} {
  switch v := value.(type) {
  case int:
   v++
   sink = v
  case float32:
   shared = &v
   *shared = 23
   sink = v
  case string, bool:
   sink = v
  case nil:
  default:
   sink = v
  }
 }
 switch sink.(type) {
 case float64:
  sink = v
 }
}`
	s := breakInXGo(t, script, 8, 10, 14, 15, 17, 18, 23)
	for _, want := range []struct {
		line int
		v    string
	}{
		{8, "2"}, {10, "3"}, {8, "5"}, {10, "6"}, {14, "<unavailable>"},
		{15, `"s"`}, {15, "true"}, {17, "nil"}, {18, "1.5"}, {23, "99"},
	} {
		frame := s.expectStop("main.xgo", want.line, "breakpoint")
		checkFrameValue(t, frame, "v", want.v)
		s.resume(spxdebug.Continue)
	}
	s.wait()
}

func TestTypeSwitchUnusedGuard(t *testing.T) {
	const source = `package main
func check(x any) {
//line main.xgo:3:1
 switch v := x.(type) { case int: v = 1 }
}`
	_, _, err := new(Client).LoadScript(ixgo.NewContext(0), []byte(source))
	if err == nil || !strings.Contains(err.Error(), "v declared and not used") {
		t.Fatalf("unused type switch guard: got %v", err)
	}
}

func TestTypeSwitchWithEmbeddedAsset(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("asset.txt", []byte("from asset"), 0600); err != nil {
		t.Fatal(err)
	}
	const source = `package main
import _ "embed"
//go:embed asset.txt
var asset string
func main() {
//line main.xgo:6:1
 switch v := any(asset).(type) { case string: if v != "from asset" { panic(v) } }
}`
	for _, mode := range []ixgo.Mode{0, ixgo.EnableNoStrict} {
		ctx := ixgo.NewContext(mode)
		pkg, _, err := new(Client).LoadScript(ctx, []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		if code, err := ctx.RunPkg(pkg, "main.go", nil); err != nil || code != 0 {
			t.Fatalf("mode %v: program exited with %d, %v", mode, code, err)
		}
	}
}

// ixgo also accepts generated Go with named boolean conditions.
func TestLoopWithDefinedBoolAndShadowedConstants(t *testing.T) {
	const source = `package main
type flag bool
func repeat(ok flag) int {
 true, false := 1, 2
 n := 0
 //line main.spx:6:1
 for ok {
  //line main.spx:7:1
  n += true + false
  //line main.spx:8:1
  ok = !ok
 }
 //line main.spx:10:1
 return n
}
func main() {
 if repeat(1 == 1) != 3 { panic("wrong loop result") }
}`
	s := startScript(t, source)
	s.breakAt("main.spx", 6)
	s.expectStop("main.spx", 6, "breakpoint")
	s.step(spxdebug.StepOver, "main.spx", 7)
	s.resume(spxdebug.Continue)
	s.expectStop("main.spx", 6, "breakpoint")
	result := s.step(spxdebug.StepOver, "main.spx", 10)
	checkFrameValue(t, result, "n", "3")
	s.continueToExit()
}

func TestLabelUsedByGotoAndLoopControl(t *testing.T) {
	const script = `package main
var sink int
func main() {
 n := 0
outer:
 for {
  n++
  if n == 1 {
   continue outer
  }
  if n == 2 {
   goto outer
  }
  break outer
 }
 sink = n
}`
	s := breakInXGo(t, script, 6, 16)
	for _, want := range []string{"0", "1", "2"} {
		top := s.expectStop("main.xgo", 6, "breakpoint")
		checkFrameValue(t, top, "n", want)
		s.resume(spxdebug.Continue)
	}
	top := s.expectStop("main.xgo", 16, "breakpoint")
	checkFrameValue(t, top, "n", "3")
	s.continueToExit()
}

func TestInitializerClosureWithTypeSwitchAndElseIf(t *testing.T) {
	const source = `package main
var choose = func(input any) int {
 //line chooser.spx:1
 const missing = -1
 //line chooser.spx:2
 var n int
 //line chooser.spx:3
 switch v := input.(type) {
 case int:
  n = v
 }
 //line chooser.spx:4
 if n < 0 { return missing } else
 //line chooser.spx:5
 if n > 0 {
  //line chooser.spx:6
  return n
 }
 //line chooser.spx:7
 return missing
}
func main() { if choose(3) != 3 || choose("x") != -1 { panic("wrong branch") } }`
	s := startScript(t, source)
	lines := []int{2, 3, 4, 5, 6, 7}
	s.Send(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: map[string][]int{"chooser.spx": lines}})
	if got := s.Read(spxdebug.Locations).Locations["chooser.spx"]; !slices.Equal(got, lines) {
		t.Fatalf("locations = %v, want %v", got, lines)
	}
	for _, line := range []int{2, 3, 4, 5, 6, 2, 3, 4, 5, 7} {
		s.expectStop("chooser.spx", line, "breakpoint")
		s.resume(spxdebug.Continue)
	}
	s.wait()
}

func TestLoadScriptWithoutSourceMappings(t *testing.T) {
	ctx := ixgo.NewContext(0)
	client := new(Client)
	for _, invalid := range []string{"package main; func", "package main; func main() { missing() }"} {
		if _, bind, err := client.LoadScript(ctx, []byte(invalid)); err == nil || bind != nil {
			t.Fatalf("invalid program returned a binder or no error: %v", err)
		}
	}
	pkg, _, err := client.LoadScript(ctx, []byte("package main; func main() {}"))
	if err != nil {
		t.Fatal(err)
	}
	if ctx.SourcePackage(statementPackage) != nil {
		t.Fatal("installed a statement hook in a program without source mappings")
	}
	if _, err := ctx.RunPkg(pkg, "main.go", nil); err != nil {
		t.Fatal(err)
	}
}
