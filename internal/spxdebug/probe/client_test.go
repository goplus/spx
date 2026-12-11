// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goplus/ixgo"
	_ "github.com/goplus/ixgo/pkg/strings"
	_ "github.com/goplus/ixgo/pkg/time"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

type testSession struct {
	*debugtest.Peer
	t      *testing.T
	editor net.Conn
	done   chan error
}

func TestConnect(t *testing.T) {
	if client, err := Connect(nil); client != nil || err != nil {
		t.Fatalf("without a debugger: client=%v err=%v", client, err)
	}
	for _, env := range [][]string{
		{spxdebug.AddrEnv + "=127.0.0.1:4711"},
		{spxdebug.TokenEnv + "=secret"},
		{spxdebug.AddrEnv + "=127.0.0.1:0", spxdebug.TokenEnv + "=secret"},
		{spxdebug.AddrEnv + "=192.0.2.1:4711", spxdebug.TokenEnv + "=secret"},
	} {
		if _, err := Connect(env); err == nil {
			t.Fatalf("accepted invalid debugger environment %v", env)
		}
	}
	env, accept := debugtest.Listen(t)
	done := make(chan error, 1)
	go func() {
		c, err := Connect(env)
		if err == nil {
			defer c.Close()
			if !c.breakpoints[location{"main.spx", 7}] {
				err = errors.New("missing initial breakpoint")
			}
		}
		done <- err
	}()
	accept(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: map[string][]int{"main.spx": {7}}})
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestHandshakeAfterHostBreakpoint(t *testing.T) {
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var controller spxdebug.Controller
	project := t.TempDir()
	controller.SetBreakpoints(filepath.Join(project, "main.spx"), []int{7})
	done := make(chan error, 1)
	go func() {
		_, err := controller.Serve(t.Context(), t.Context(), ln, "secret", project, nil)
		done <- err
	}()
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Model a host breakpoint at handshake entry. Wait until the controller
	// has expired this unauthenticated connection, then resume the probe.
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var b [1]byte
	if _, err := conn.Read(b[:]); !errors.Is(err, io.EOF) {
		t.Fatalf("waiting for expired hello: %v", err)
	}
	c, err := handshake(conn, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if !c.breakpoints[location{"main.spx", 7}] {
		t.Error("reconnected probe did not receive the initial breakpoints")
	}
	c.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestHandshakeFailure(t *testing.T) {
	t.Run("closed before hello", func(t *testing.T) {
		game, editor := net.Pipe()
		editor.Close()
		if client, err := handshake(game, "secret"); client != nil || !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("client = %v, err = %v", client, err)
		}
	})
	t.Run("editor exits after hello", func(t *testing.T) {
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		env := []string{spxdebug.AddrEnv + "=" + listener.Addr().String(), spxdebug.TokenEnv + "=secret"}
		done := make(chan error, 1)
		go func() { _, err := Connect(env); done <- err }()
		listener.SetDeadline(time.Now().Add(transportTimeout))
		editor, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer editor.Close()
		listener.Close()
		debugtest.NewPeer(t, editor).Read(spxdebug.Hello)
		editor.Close()
		err = <-done
		var op *net.OpError
		if !errors.Is(err, io.EOF) || !errors.As(err, &op) || op.Op != "dial" {
			t.Fatalf("want both hello EOF and failed reconnect, got %v", err)
		}
	})
	for _, tt := range []struct {
		name, reply string
		timedOut    bool
	}{
		{"malformed", "!", false},
		{"wrong message", `{"type":"continue"}`, false},
		{"silent editor", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				game, editor := net.Pipe()
				defer editor.Close()
				done := make(chan error, 1)
				go func() { _, err := handshake(game, "secret"); done <- err }()
				debugtest.NewPeer(t, editor).Read(spxdebug.Hello)
				if tt.reply != "" {
					if _, err := io.WriteString(editor, tt.reply); err != nil {
						t.Fatal(err)
					}
				}
				select {
				case err := <-done:
					if err == nil || errors.Is(err, os.ErrDeadlineExceeded) != tt.timedOut {
						t.Fatalf("handshake error = %v", err)
					}
				case <-time.After(2 * transportTimeout):
					t.Fatal("silent editor blocked the handshake")
				}
				if _, err := editor.Read(make([]byte, 1)); err != io.EOF {
					t.Fatalf("expected closed connection, got %v", err)
				}
			})
		})
	}
}

func TestIdleBreakpointSurvivesHandshakeDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := startScript(t, `package main
func main() {
	//line idle.spx:1
	n := 1
	//line idle.spx:2
	_ = n
}`)
		s.breakAt("idle.spx", 1, 2)
		s.expectStop("idle.spx", 1, "breakpoint")
		time.Sleep(transportTimeout + time.Second)
		s.resume(spxdebug.Continue)
		s.expectStop("idle.spx", 2, "breakpoint")
		s.continueToExit()
	})
}

func TestUnbindInterruptsPartiallyWrittenStop(t *testing.T) {
	game, editor := net.Pipe()
	defer editor.Close()
	p := &pause{resume: make(chan struct{})}
	client := &Client{conn: game, enc: json.NewEncoder(game), paused: p}
	defer client.Close()
	done := make(chan error, 1)
	go func() { done <- client.send(spxdebug.Message{Type: spxdebug.Stopped}, p) }()
	// A partial JSON event cannot be resumed on this stream.
	editor.SetReadDeadline(time.Now().Add(2 * time.Second))
	var first [1]byte
	if _, err := editor.Read(first[:]); err != nil {
		t.Fatal(err)
	}
	client.mu.Lock()
	client.resumeLocked(spxdebug.Continue)
	client.mu.Unlock()
	client.Unbind()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("partial event reported a successful write")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("debugger write outlived its interpreter")
	}
}

func TestUnresponsiveEditorReleasesLocationsWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		game, editor := net.Pipe()
		defer editor.Close()
		client := &Client{conn: game, enc: json.NewEncoder(game)}
		defer client.Close()
		err := client.send(spxdebug.Message{Type: spxdebug.Locations}, nil)
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Fatalf("blocked locations write returned %v", err)
		}
	})
}

func TestResumeDiscardsQueuedStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		game, editor := net.Pipe()
		defer editor.Close()
		p := &pause{resume: make(chan struct{})}
		c := &Client{conn: game, enc: json.NewEncoder(game), paused: p}
		defer c.Close()
		c.resumeLocked(spxdebug.Continue)
		// Without a reader, writing a stale stop would hit the deadline.
		if err := c.send(spxdebug.Message{Type: spxdebug.Stopped}, p); err != nil {
			t.Fatalf("sending superseded stop: %v", err)
		}
	})
}

func startScript(t *testing.T, source string) *testSession {
	t.Helper()
	return startScriptWith(t, source, func(call func()) { call() })
}

func startScriptWith(t *testing.T, source string, run func(func())) *testSession {
	t.Helper()
	engine, editor := net.Pipe()
	t.Cleanup(func() { editor.Close(); engine.Close() })
	s := &testSession{debugtest.NewPeer(t, editor), t, editor, make(chan error, 1)}
	go func() {
		client, err := handshake(engine, "secret")
		if err != nil {
			s.done <- err
			return
		}
		defer client.Close()
		ctx := ixgo.NewContext(0)
		ctx.SetDebug(client.Debug)
		ctx.SetFuncHook(client.Enter, client.Leave)
		pkg, bind, err := client.LoadScript(ctx, []byte(source))
		if err != nil {
			s.done <- err
			return
		}
		bind()
		run(func() { _, err = ctx.RunPkg(pkg, "main.go", nil) })
		s.done <- err
	}()
	if hello := s.Read("hello"); hello.Token != "secret" || !hello.SupportsStep {
		t.Fatalf("hello = %+v", hello)
	}
	return s
}

// Install the initial breakpoints and verify that the compiler emitted their lines.
func (s *testSession) breakAt(file string, lines ...int) {
	s.t.Helper()
	s.Send(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: map[string][]int{file: lines}})
	locations := s.Read(spxdebug.Locations).Locations[file]
	for _, line := range lines {
		if !slices.Contains(locations, line) {
			s.t.Fatalf("%s:%d missing from executable lines %v", file, line, locations)
		}
	}
}

func (s *testSession) resume(command string) {
	s.t.Helper()
	s.Send(spxdebug.Message{Type: command})
}

func (s *testSession) expectStop(source string, line int, reason string) spxdebug.Frame {
	s.t.Helper()
	stop := s.Read("stopped")
	if len(stop.Frames) == 0 || stop.Frames[0].Source != source || stop.Frames[0].Line != line || stop.Reason != reason {
		s.t.Fatalf("stop = %+v, want %s at %s:%d", stop, reason, source, line)
	}
	return stop.Frames[0]
}

func (s *testSession) step(command, file string, line int) spxdebug.Frame {
	s.t.Helper()
	s.resume(command)
	return s.expectStop(file, line, "step")
}

func (s *testSession) continueToExit() {
	s.t.Helper()
	s.resume(spxdebug.Continue)
	s.wait()
}

func (s *testSession) wait() {
	s.t.Helper()
	select {
	case err := <-s.done:
		if err != nil {
			s.t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		s.t.Fatal("interpreter did not finish")
	}
}

func TestBreakpointRepeatsAndDisconnectResumes(t *testing.T) {
	const source = `package main
var sum int
func add(n int) { sum += n }
func main() {
	for n := 0; n < 4; n++ {
		//line sprites/Calf.spx:5:1
		add(n+n)
	}
	//line main.spx:7:1
	add(10)
}
`
	s := startScript(t, source)
	s.Send(spxdebug.Message{Type: "breakpoints", Breakpoints: map[string][]int{"sprites/Calf.spx": {5}}})
	locs := s.Read("locations").Locations
	if !reflect.DeepEqual(locs, map[string][]int{"sprites/Calf.spx": {5}, "main.spx": {7}}) {
		t.Fatalf("locations = %v", locs)
	}
	for _, want := range []string{"0", "1"} {
		top := s.expectStop("sprites/Calf.spx", 5, "breakpoint")
		if n := namedVariable(t, top.Variables, "n"); n.Type != "int" || n.Value != want {
			t.Fatalf("n = %+v, want int %s", n, want)
		}
		if want == "1" {
			s.Send(spxdebug.Message{Type: "breakpoints", Breakpoints: map[string][]int{"main.spx": {7}}})
		}
		s.resume("continue")
	}
	s.expectStop("main.spx", 7, "breakpoint")
	s.editor.Close()
	s.wait()
}

func TestSourceLinesIgnoreStringContentsAndKeepPaths(t *testing.T) {
	const source = "package main\nvar raw = `\n//line false.spx:9:1\nstring contents\n`\n" +
		"func main() {\n\t//line left/Calf.spx:2:1\n_ = raw\n\t//line right/Calf.spx:3:1\n_ = raw\n" +
		"// generated helper\n//line ../outside.spx:1\n_ = raw\n}"
	s := startScript(t, source)
	s.Send(spxdebug.Message{Type: spxdebug.Breakpoints})
	want := map[string][]int{"left/Calf.spx": {2}, "right/Calf.spx": {3}}
	if got := s.Read(spxdebug.Locations).Locations; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	s.wait()
}

func TestStepThroughRecursiveCalls(t *testing.T) {
	const source = `package main
var sum int
func walk(n int) {
	//line Walker.spx:2:1
	if n > 0 {
		//line Walker.spx:3:1
		walk(n-1)
	}
	//line Walker.spx:5:1
	sum += n
}
func main() {
	//line main.spx:10:1
	walk(2)
	//line main.spx:11:1
	sum++
}
`
	s := startScript(t, source)
	s.breakAt("main.spx", 10)
	s.expectStop("main.spx", 10, "breakpoint")
	s.step("stepIn", "Walker.spx", 2)
	s.step("next", "Walker.spx", 3)
	s.step("stepIn", "Walker.spx", 2)
	s.step("next", "Walker.spx", 3)
	s.step("next", "Walker.spx", 5)
	s.step("stepOut", "Walker.spx", 5)
	s.step("stepOut", "main.spx", 11)
	s.resume("stepOut")
	s.wait()
}

func TestBreakpointInterruptsStepOver(t *testing.T) {
	const source = `package main
var sum int
func target(n int) {
	//line Sprite.spx:8:1
	sum += n
}
func main() {
	alias := target
	//line main.spx:10:1
	alias(42)
	//line main.spx:11:1
	sum++
}
`
	s := startScript(t, source)
	s.Send(spxdebug.Message{Type: "breakpoints", Breakpoints: map[string][]int{"main.spx": {10}, "Sprite.spx": {8}}})
	s.Read("locations")
	s.expectStop("main.spx", 10, "breakpoint")
	s.resume("next")
	s.expectStop("Sprite.spx", 8, "breakpoint")
	s.continueToExit()
}

func TestStepIntoInstantiatedFunctionValue(t *testing.T) {
	const src = `package main
var sum int
func add[T ~int](x T) {
	//line Sprite.spx:4:1
	sum += int(x)
	return
	//line Sprite.spx:5:1
	sum++
}
func main() {
	callbacks := []func(int){add[int]}
	//line main.spx:8:1
	callbacks[0](10)
	//line main.spx:9:1
	sum++
}
`
	s := startScript(t, src)
	s.Send(spxdebug.Message{Type: "breakpoints", Breakpoints: map[string][]int{"main.spx": {8}}})
	// The generic declaration and instance share a position; the SSA builder
	// discards the unreachable entry after return in both.
	if got := s.Read(spxdebug.Locations).Locations["Sprite.spx"]; !reflect.DeepEqual(got, []int{4}) {
		t.Fatalf("generic function locations = %v, want [4]", got)
	}
	s.expectStop("main.spx", 8, "breakpoint")
	s.step("stepIn", "Sprite.spx", 4)
	s.step("stepOut", "main.spx", 9)
	s.continueToExit()
}

func TestBreakpointInInterfaceDispatchedGenericMethod(t *testing.T) {
	const source = `package main
type Reader interface { Read() int }
type Box[T ~int | ~int64] struct { value T }
func (b Box[T]) Read() int {
	n := int(b.value)
	//line Box.xgo:4
	return n
}
func main() {
	for _, r := range []Reader{Box[int]{3}, &Box[int64]{7}} {
		r.Read()
	}
}`
	s := startScript(t, source)
	s.breakAt("Box.xgo", 4)
	for _, want := range []string{"3", "7"} {
		frame := s.expectStop("Box.xgo", 4, "breakpoint")
		checkFrameValue(t, frame, "n", want)
		s.resume(spxdebug.Continue)
	}
	s.wait()
}

func TestStepBetweenHostCallbacksAndScript(t *testing.T) {
	const source = `package main
import "strings"
var text string
func main() {
	callback := func(ch rune) rune {
		//line Sprite.spx:5:1
		return ch+1
	}
	//line main.spx:10:1
	text = strings.Map(callback, "abc")
	//line main.spx:11:1
	text += "!"
}
`
	for _, command := range []string{"stepIn", "next", "stepOut"} {
		t.Run(command, func(t *testing.T) {
			s := startScript(t, source)
			s.breakAt("main.spx", 10)
			s.expectStop("main.spx", 10, "breakpoint")
			s.step("stepIn", "Sprite.spx", 5)
			// Map invokes the same callback for 'b' and 'c' before returning.
			s.step(command, "main.spx", 11)
			s.continueToExit()
		})
	}
}

func TestStepIgnoresOtherGoroutinesAndExpiresOnCallbackExit(t *testing.T) {
	const source = `package main
var sum int
func main() {
	start := make(chan int)
	done := make(chan int)
	go func() {
		<-start
		//line Other.spx:8:1
		sum++
		done <- 1
	}()
	first := func() {
		//line First.spx:2:1
		start <- 1
		<-done
		//line First.spx:4:1
		sum++
	}
	second := func() {
		//line Second.spx:2:1
		sum++
	}
	first()
	second()
}
`
	s := startScript(t, source)
	s.breakAt("First.spx", 2)
	s.expectStop("First.spx", 2, "breakpoint")
	s.step("stepIn", "First.spx", 4)
	// Both callbacks are invoked on the same goroutine by an unmapped caller.
	s.resume("stepIn")
	s.wait()
}

// Both goroutines reach the same breakpoint. The editor gets one stop at a
// time and can remove the other pending hit while it is inspecting the first.
func TestConcurrentBreakpoint(t *testing.T) {
	const src = `package main
func hit(done chan int, n int) {
	//line Sprite.spx:3:1
	done <- n
}
func main() {
	done := make(chan int)
	go hit(done, 1)
	go hit(done, 2)
	<-done
	<-done
}
`
	for _, remove := range []bool{false, true} {
		s := startScript(t, src)
		s.breakAt("Sprite.spx", 3)
		s.expectStop("Sprite.spx", 3, "breakpoint")
		if remove {
			s.Send(spxdebug.Message{Type: "breakpoints"})
		}
		s.resume("continue")
		if !remove {
			s.expectStop("Sprite.spx", 3, "breakpoint")
			s.resume("continue")
		}
		s.wait()
	}
}

func TestQueuedBreakpointPreservesScriptBudget(t *testing.T) {
	const source = `package main
import "time"
var n int
func main() {
	done := make(chan bool)
	go func() {
		//line Worker.spx:3:1
		done <- true
	}()
	time.Sleep(time.Millisecond)
	//line Main.spx:5:1
	n++
	<-done
}`
	for _, action := range []string{"continue", "remove breakpoint", "disconnect"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				scheduler := coroutine.New(nil)
				engine.SetScheduler(scheduler)
				defer engine.SetScheduler(nil)
				s := startScriptWith(t, source, func(run func()) {
					scheduler.RunSync("main", func(thread coroutine.Thread) {
						thread.IsSchedTimeout(3000)
						time.Sleep(250 * time.Millisecond)
						run()
						if thread.IsSchedTimeout(3000) || !thread.IsSchedTimeout(200) {
							t.Error("resuming did not preserve the script's elapsed time")
						}
					})
				})
				s.Send(spxdebug.Message{Type: "breakpoints", Breakpoints: map[string][]int{
					"Worker.spx": {3}, "Main.spx": {5},
				}})
				s.Read("locations")
				s.expectStop("Worker.spx", 3, "breakpoint")
				// The main coroutine wakes after 1ms and waits behind the worker.
				time.Sleep(4 * time.Second)
				switch action {
				case "continue":
					s.resume("continue")
					s.expectStop("Main.spx", 5, "breakpoint")
					time.Sleep(4 * time.Second)
					s.resume("continue")
				case "remove breakpoint":
					s.Send(spxdebug.Message{Type: "breakpoints"})
					s.resume("continue")
				case "disconnect":
					s.editor.Close()
				}
				s.wait()
			})
		})
	}
}

func TestStoppedFramesAndLexicalLocals(t *testing.T) {
	const source = `package main
var sink int
func use(a, b int) { sink += a+b }
func leaf(n, unused int) {
	double := n*2
	//line Leaf.spx:3:1
	use(double,n)
}
func main() {
	a := 2
	b := 3
	{
		a := 7
		inside := 1
		//line main.spx:6:1
		use(a,inside)
	}
	//line main.spx:8:1
	leaf(a+b,10)
}`
	s := startScript(t, source)
	s.Send(spxdebug.Message{Type: "breakpoints", Breakpoints: map[string][]int{"main.spx": {6}, "Leaf.spx": {3}}})
	s.Read("locations")
	stop := s.Read("stopped")
	if len(stop.Frames) != 1 {
		t.Fatalf("main frames = %+v", stop.Frames)
	}
	checkLocals(t, stop.Frames[0], "main.spx", 6, map[string]string{"a": "7", "b": "3", "inside": "1"})
	s.resume("continue")
	stop = s.Read("stopped")
	if len(stop.Frames) != 2 {
		t.Fatalf("nested frames = %+v", stop.Frames)
	}
	checkLocals(t, stop.Frames[0], "Leaf.spx", 3, map[string]string{"double": "10", "n": "5", "unused": "10"})
	checkLocals(t, stop.Frames[1], "main.spx", 8, map[string]string{"a": "2", "b": "3"})
	s.continueToExit()
}

func TestLocalUpdatesThroughAliasesAndClosures(t *testing.T) {
	const source = `package main
var sink int
func change(x *int) { *x = 8 }
func main() {
	i := 3
	captured := 5
	callback := func() { captured++ }
	change(&i)
	callback()
	n := 7
	//line main.spx:8:1
	sink += n
}`
	s := startScript(t, source)
	s.breakAt("main.spx", 8)
	frame := s.expectStop("main.spx", 8, "breakpoint")
	checkFrameValue(t, frame, "n", "7")
	checkFrameValue(t, frame, "i", "8")
	checkFrameValue(t, frame, "captured", "<unavailable>")
	s.continueToExit()
}

func checkLocals(t *testing.T, frame spxdebug.Frame, source string, line int, want map[string]string) {
	t.Helper()
	if frame.Source != source || frame.Line != line {
		t.Fatalf("frame = %+v, want %s:%d", frame, source, line)
	}
	got := make(map[string]string)
	for _, v := range frame.Variables {
		got[v.Name] = v.Value
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("locals at %s:%d = %v, want %v", source, line, got, want)
	}
}

func TestCallerRetainsReadOnlyCapturedReceiver(t *testing.T) {
	const source = `package main
type SpriteImpl struct { score int }
type Calf struct { SpriteImpl }
var total int
func (this *Calf) report(n int) {
	//line Calf.spx:4:1
	total += n
}
func (this *Calf) start() {
	callback := func() {
		n := this.score
		//line Calf.spx:2:1
		this.report(n)
	}
	callback()
}
func main() { (&Calf{SpriteImpl{score:12}}).start() }`
	s := startScript(t, source)
	s.breakAt("Calf.spx", 4)
	stop := s.Read("stopped")
	if len(stop.Frames) != 2 || stop.Frames[1].Line != 2 {
		t.Fatalf("frames = %+v", stop.Frames)
	}
	if stop.Frames[1].Receiver != nil {
		t.Fatalf("local SpriteImpl treated as an SPX class: %+v", stop.Frames[1].Receiver)
	}
	receiver := namedVariable(t, stop.Frames[1].Variables, "this")
	if receiver.Type != "*main.Calf" || len(receiver.Children) != 0 || receiver.Value != "*main.Calf (pointee not captured)" {
		t.Fatalf("captured receiver = %+v", receiver)
	}
	s.continueToExit()
}

// The game only writes the shared objects after starting its goroutine. A
// debugger-induced read of any of them at the breakpoint is a real race.
func TestBreakpointWithConcurrentWriter(t *testing.T) {
	const source = `package main
type Calf struct { score int }
var sink int
func borrow(*int) {}
func write(value *int, items []int, obj *Calf, done chan struct{}) {
	for i := 0; i < 100; i++ { *value = i; items[0] = i; obj.score = i }
	close(done)
}
func main() {
	value := 1
	items := []int{2}
	obj := &Calf{score:3}
	done := make(chan struct{})
	go write(&value, items, obj, done)
	marker := 77
	//line main.spx:8:1
	sink = marker + len(items)
	//line main.spx:9:1
	borrow(&value)
	<-done
}`
	s := startScript(t, source)
	s.breakAt("main.spx", 8, 9)
	stop := s.Read("stopped")
	checkLocals(t, stop.Frames[0], "main.spx", 8, map[string]string{
		"done": "chan struct {}", "marker": "77", "value": "<unavailable>",
		"items": "[]int (len=1, elements not captured)", "obj": "*main.Calf (pointee not captured)",
	})
	s.resume("continue")
	top := s.expectStop("main.spx", 9, "breakpoint")
	if v := namedVariable(t, top.Variables, "value"); v.Value != "<unavailable>" || len(v.Children) != 0 {
		t.Fatalf("shared address = %+v", v)
	}
	s.continueToExit()
}

func TestEditorDisconnectBeforeProgramBinding(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		game, editor := net.Pipe()
		var c *Client
		var err error
		go func() { c, err = handshake(game, "secret") }()
		s := debugtest.NewPeer(t, editor)
		s.Read(spxdebug.Hello)
		s.Send(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: map[string][]int{"main.spx": {1}}})
		editor.Close()
		synctest.Wait()
		if err != nil {
			t.Fatal(err)
		}

		const source = `package main
func Host() bool
func main() {
 //line main.spx:1
 if Host() { goto done }
 panic("host call failed")
done:
}`
		ctx := ixgo.NewContext(0)
		called := false
		ctx.RegisterExternal("main.Host", func() bool { called = true; return true })
		ctx.SetDebug(c.Debug)
		ctx.SetFuncHook(c.Enter, c.Leave)
		pkg, bind, err := c.LoadScript(ctx, []byte(source))
		if err != nil {
			t.Fatal(err)
		}
		bind()
		if _, err := ctx.RunPkg(pkg, "main.go", nil); err != nil {
			t.Fatal(err)
		}
		if !called || c.functions != nil {
			t.Fatalf("host called = %v, retained functions = %d", called, len(c.functions))
		}
	})
}

func TestClosureDoesNotReadAnEscapedCell(t *testing.T) {
	const source = `package main
var shared *int
func publish(p *int) { shared = p }
func main() {
 n := 5
 callback := func() {
  publish(&n)
  //line callback.spx:1
  *shared = 8
  //line callback.spx:2
  if n != 8 { panic("write lost") }
 }
 callback()
}`
	s := startScript(t, source)
	s.breakAt("callback.spx", 1, 2)
	for _, line := range []int{1, 2} {
		frame := s.expectStop("callback.spx", line, "breakpoint")
		checkFrameValue(t, frame, "n", "<unavailable>")
		s.resume(spxdebug.Continue)
	}
	s.wait()
}
