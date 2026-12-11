// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/goplus/ixgo"
	"github.com/goplus/ixgo/xgobuild"
	"github.com/goplus/spx/v4/internal/spxdebug"
)

func breakInXGo(t *testing.T, script string, lines ...int) *testSession {
	t.Helper()
	src, err := xgobuild.BuildFile(ixgo.NewContext(0), "main.xgo", script)
	if err != nil {
		t.Fatal(err)
	}
	s := startScript(t, string(src))
	s.breakAt("main.xgo", lines...)
	return s
}

func TestBreakpointBeforeIndexPanic(t *testing.T) {
	for _, tt := range []struct{ name, statement string }{
		{"assignment", "n := this.items[7]\n sink = n"},
		{"for initializer", "for i := this.items[7]; i < 3; i++ { sink += i }"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const script = `package main
type Calf struct { items []int }
var sink int
func (this *Calf) run() {
 %s
}
func main() {
 defer func(){ if recover() == nil {panic("wanted index panic")} }()
 (&Calf{items: []int{1}}).run()
}`
			s := breakInXGo(t, fmt.Sprintf(script, tt.statement), 5)
			s.expectStop("main.xgo", 5, "breakpoint")
			s.continueToExit()
		})
	}
}

func TestForHeaderBreakpointAndStep(t *testing.T) {
	const script = `package main
var total int
func count(start %s) {
 for i := %s; i < 3; i++ {
   total += i
 }
 total++
}
func main() { count(%s) }`
	for _, tt := range []struct {
		name, param, init, arg string
		continueFromInit       bool
	}{
		{"simple", "int", "start", "0", false},
		{"step over index", "[]int", "start[0]", "[]int{0}", false},
		{"continue from index", "[]int", "start[0]", "[]int{0}", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := breakInXGo(t, fmt.Sprintf(script, tt.param, tt.init, tt.arg), 4)
			for i := 0; i <= 3; i++ {
				top := s.expectStop("main.xgo", 4, "breakpoint")
				if i == 0 {
					// The initializer has not executed on the first visit.
					namedVariable(t, top.Variables, "start")
					for _, v := range top.Variables {
						if v.Name == "i" {
							t.Fatalf("loop variable already in scope before initializer: %+v", v)
						}
					}
				} else if v := namedVariable(t, top.Variables, "i"); v.Value != strconv.Itoa(i) {
					t.Fatalf("header visit %d: %+v", i, v)
				}
				if i == 0 && tt.continueFromInit {
					s.resume(spxdebug.Continue)
					continue
				}
				s.resume(spxdebug.StepOver)
				if i < 3 {
					s.expectStop("main.xgo", 5, "step")
					s.resume(spxdebug.Continue)
				}
			}
			s.expectStop("main.xgo", 7, "step")
			s.continueToExit()
		})
	}
}

func TestObserveCallOperandsAtFirstExecutablePoint(t *testing.T) {
	const script = `package main
var total int
func add(a, b int) { total += a+b }
func use(a, b int) {
 add(a, b)
}
func main() { use(17, 23) }`
	s := breakInXGo(t, script, 5)
	top := s.expectStop("main.xgo", 5, "breakpoint")
	checkLocals(t, top, "main.xgo", 5, map[string]string{"a": "17", "b": "23"})
	s.continueToExit()
}

func TestUnmappedProgramRunsWithoutStops(t *testing.T) {
	s := startScript(t, "package main\nfunc main() {}")
	s.Send(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: map[string][]int{"main.spx": {1}}})
	if files := s.Read(spxdebug.Locations).Locations; len(files) != 0 {
		t.Fatalf("unmapped program advertised %v", files)
	}
	s.wait()
}

func TestLocalsLimitUsesVisibleNames(t *testing.T) {
	var names, args []string
	for i := range 70 {
		names = append(names, fmt.Sprintf("v%02d", i))
		args = append(args, strconv.Itoa(i))
	}
	source := fmt.Sprintf(`package main
func main() {
 aOuter := 7
 _ = aOuter
 func(%s int) {
  //line main.spx:1
  _ = v00
 }(%s)
}`, strings.Join(names, ","), strings.Join(args, ","))
	s := startScript(t, source)
	s.breakAt("main.spx", 1)
	locals := s.expectStop("main.spx", 1, "breakpoint").Variables
	if len(locals) != 64 {
		t.Fatalf("captured %d variables", len(locals))
	}
	for i, v := range locals {
		if v.Name != names[i] || v.Value != args[i] {
			t.Fatalf("variable %d = %+v, want %s = %s", i, v, names[i], args[i])
		}
	}
	s.continueToExit()
}
