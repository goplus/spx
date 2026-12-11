// SPDX-License-Identifier: Apache-2.0

package spxdebug

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type debugTestEvents struct {
	location chan map[string][]int
	stop     chan Stop
}

func (e debugTestEvents) Loaded(locations map[string][]int) { e.location <- locations }
func (e debugTestEvents) Stopped(stop Stop) {
	e.stop <- stop
}
func (e debugTestEvents) Output(string, string) {}

func bridgeListener(t *testing.T) *net.TCPListener {
	t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln
}

func dialBridge(t *testing.T, ln *net.TCPListener, hello Message) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := json.NewEncoder(conn).Encode(hello); err != nil {
		t.Fatal(err)
	}
	return conn
}

func readBridgeMessage(t *testing.T, dec *json.Decoder, kind string) Message {
	t.Helper()
	var msg Message
	if err := dec.Decode(&msg); err != nil || msg.Type != kind {
		t.Fatalf("waiting for %s: got %+v, %v", kind, msg, err)
	}
	return msg
}

// The editor can revise its breakpoints and immediately resume a paused game.
// The bridge must see the new snapshot before it receives "continue".
func TestDebugBridgeUpdatesBeforeResume(t *testing.T) {
	project := t.TempDir()
	one, two := filepath.Join(project, "Calf.spx"), filepath.Join(project, "main.spx")
	var s Controller
	rows := []int{5}
	s.SetBreakpoints(one, rows)
	rows[0] = 6 // Callers may reuse their slices between editor requests.
	s.SetBreakpoints(filepath.Join(t.TempDir(), "Calf.spx"), []int{99})
	host, engine := net.Pipe()
	defer engine.Close()
	_ = engine.SetDeadline(time.Now().Add(5 * time.Second))
	events := debugTestEvents{make(chan map[string][]int, 1), make(chan Stop, 1)}
	done := make(chan error, 1)
	go func() {
		done <- s.exchange(t.Context(), t.Context(), host, json.NewDecoder(host), project, events, true)
	}()
	in, out := json.NewDecoder(engine), json.NewEncoder(engine)
	start := readBridgeMessage(t, in, Breakpoints)
	if len(start.Breakpoints) != 1 || !slices.Equal(start.Breakpoints["Calf.spx"], []int{5}) {
		t.Fatalf("initial breakpoints = %+v", start)
	}
	for _, msg := range []Message{
		{Type: "locations", Locations: map[string][]int{"Calf.spx": {5}, "main.spx": {8}, "../outside.spx": {9}}},
		{Type: Stopped, Stop: Stop{Reason: "step", Frames: []Frame{{Source: "Calf.spx", Line: 5}}}},
	} {
		if err := out.Encode(msg); err != nil {
			t.Fatal(err)
		}
	}
	if got := <-events.location; len(got) != 2 || !slices.Equal(got[one], []int{5}) || !slices.Equal(got[two], []int{8}) {
		t.Fatalf("resolved location table = %v", got)
	}
	if stop := <-events.stop; len(stop.Frames) != 1 || stop.Frames[0].Source != one || stop.Reason != "step" || stop.Frames[0].Line != 5 {
		t.Fatal("expected both editor events at the absolute project source")
	}
	s.SetBreakpoints(one, nil)
	s.SetBreakpoints(two, []int{8})
	for i, action := range []string{"next", "stepIn", "stepOut", "continue"} {
		// Editors can reapply the same sets while switching debug sessions.
		s.SetBreakpoints(one, nil)
		s.SetBreakpoints(two, []int{8})
		if err := s.Resume(action); err != nil {
			t.Fatal(err)
		}
		var last map[string][]int
		for {
			var msg Message
			if err := in.Decode(&msg); err != nil {
				t.Fatal(err)
			}
			if msg.Type != "breakpoints" {
				if msg.Type != action {
					t.Fatalf("got %q, want %q", msg.Type, action)
				}
				break
			}
			last = msg.Breakpoints
		}
		if i == 0 && (len(last) != 1 || !slices.Equal(last["main.spx"], []int{8})) {
			t.Fatalf("breakpoints preceding %q = %v", action, last)
		}
		if i > 0 && last != nil {
			t.Fatalf("unchanged breakpoints resent before %q", action)
		}
	}
	s.SetBreakpoints(two, nil)
	if clear := readBridgeMessage(t, in, Breakpoints); len(clear.Breakpoints) != 0 {
		t.Fatalf("clearing the last breakpoint = %+v", clear)
	}
	engine.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := s.Resume("continue"); err == nil {
		t.Fatal("resume queued on disconnected bridge")
	}
}

// A restart keeps breakpoints but negotiates capabilities and commands with
// the new engine. Use the public listener path, including a rejected hello.
func TestControllerReconnect(t *testing.T) {
	project := t.TempDir()
	var c Controller
	c.SetBreakpoints(filepath.Join(project, "Sprite.spx"), []int{7})
	for _, supportsStep := range []bool{false, true} {
		ln := bridgeListener(t)
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		done := make(chan bool, 1)
		go func() {
			connected, _ := c.Serve(ctx, t.Context(), ln, "session", project, nil)
			done <- connected
		}()
		hello := Message{Type: Hello, Token: "stale", SupportsStep: supportsStep}
		dialBridge(t, ln, hello).Close()
		hello.Token = "session"
		peer := dialBridge(t, ln, hello)
		snapshot := readBridgeMessage(t, json.NewDecoder(peer), Breakpoints)
		if !slices.Equal(snapshot.Breakpoints["Sprite.spx"], []int{7}) {
			t.Fatalf("initial snapshot = %+v", snapshot)
		}
		if err := c.Resume("invalid"); err == nil {
			t.Fatal("queued unknown command")
		}
		if err := c.Resume(StepIn); (err == nil) != supportsStep {
			t.Fatalf("stepIn with runtime support %t: %v", supportsStep, err)
		}
		if !supportsStep {
			if err := c.Resume(Continue); err != nil {
				t.Fatal(err)
			}
		}
		cancel()
		select {
		case connected := <-done:
			if !connected {
				t.Fatal("engine failed to connect")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("cancellation did not release the bridge")
		}
		if err := c.Resume(Continue); err == nil {
			t.Fatal("queued command after disconnect")
		}
	}
}

type startupEvents struct {
	Events
	warnings chan string
}

func (e startupEvents) Output(_ string, message string) { e.warnings <- message }

func TestBridgeStartupDeadline(t *testing.T) {
	for _, mode := range []string{"attached", "detached", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ln := bridgeListener(t)
			if err := ln.SetDeadline(time.Now().Add(-time.Second)); err != nil {
				t.Fatal(err)
			}
			game, cancel := context.WithCancel(t.Context())
			defer cancel()
			editor, detach := context.WithCancel(t.Context())
			defer detach()
			if mode == "detached" {
				detach()
			}
			var controller Controller
			project := t.TempDir()
			controller.SetBreakpoints(filepath.Join(project, "Calf.spx"), []int{2})
			events := startupEvents{warnings: make(chan string, 2)}
			done := make(chan bool, 1)
			go func() {
				connected, _ := controller.Serve(game, editor, ln, "token", project, events)
				done <- connected
			}()
			if mode != "detached" {
				select {
				case text := <-events.warnings:
					if !strings.Contains(text, "Continue the Go host") || !strings.Contains(text, "runtime bridge") {
						t.Fatalf("startup diagnostic = %q", text)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("late bridge got no diagnostic")
				}
			}
			if mode == "canceled" {
				cancel()
			} else {
				peer := dialBridge(t, ln, Message{Type: Hello, Token: "token"})
				dec := json.NewDecoder(peer)
				msg := readBridgeMessage(t, dec, Breakpoints)
				var want []int
				if mode == "attached" {
					want = []int{2}
				}
				if !slices.Equal(msg.Breakpoints["Calf.spx"], want) {
					t.Fatalf("late probe handshake: %+v", msg)
				}
				if mode == "detached" {
					if err := dec.Decode(&msg); !errors.Is(err, io.EOF) {
						t.Fatalf("detached probe stayed connected: %v", err)
					}
				}
				peer.Close()
			}
			select {
			case connected := <-done:
				if connected != (mode != "canceled") || len(events.warnings) != 0 {
					t.Fatalf("connected=%v, extra warnings=%v", connected, len(events.warnings))
				}
			case <-time.After(2 * time.Second):
				t.Fatal("listener did not release")
			}
		})
	}
}

func TestResolveEveryStoppedFrame(t *testing.T) {
	project := t.TempDir()
	for _, source := range []string{"sub/main.spx", "../outside.spx"} {
		var wire bytes.Buffer
		err := json.NewEncoder(&wire).Encode(Message{Type: Stopped, Stop: Stop{Frames: []Frame{
			{Source: "Calf.spx", Line: 5}, {Source: source, Line: 3},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		events := debugTestEvents{stop: make(chan Stop, 1)}
		err = readEvents(json.NewDecoder(&wire), project, events)
		if source == "../outside.spx" {
			if err == nil || len(events.stop) != 0 {
				t.Fatal("accepted a caller outside the project")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		frames := (<-events.stop).Frames
		if len(frames) != 2 || frames[1].Source != filepath.Join(project, "sub", "main.spx") {
			t.Fatalf("caller: %+v", frames)
		}
	}
}

func TestLegacyStopFrame(t *testing.T) {
	project := t.TempDir()
	const wire = `{"type":"stopped","source":"Actor.spx","line":7,"function":"Actor.onStart","variables":[{"name":"score","value":"5"}]}`
	events := debugTestEvents{stop: make(chan Stop, 1)}
	if err := readEvents(json.NewDecoder(strings.NewReader(wire)), project, events); err != nil {
		t.Fatal(err)
	}
	stop := <-events.stop
	if stop.Reason != "breakpoint" || len(stop.Frames) != 1 {
		t.Fatalf("legacy stop: %+v", stop)
	}
	frame := stop.Frames[0]
	if frame.Source != filepath.Join(project, "Actor.spx") || frame.Line != 7 || frame.Function != "Actor.onStart" ||
		len(frame.Variables) != 1 || frame.Variables[0].Name != "score" || frame.Variables[0].Value != "5" {
		t.Fatalf("legacy frame: %+v", frame)
	}
}

func TestInvalidBridgeEvents(t *testing.T) {
	for _, test := range []struct{ wire, want string }{
		{`{"type":"stopped","source":"main.spx"}`, "stop has no frames"},
		{`{"type":"stopped","source":"../outside.spx","line":2}`, "invalid script source"},
		{`{"type":"unknown"}`, "unexpected script debugger event"},
	} {
		events := debugTestEvents{stop: make(chan Stop, 1)}
		err := readEvents(json.NewDecoder(strings.NewReader(test.wire)), t.TempDir(), events)
		if err == nil || !strings.Contains(err.Error(), test.want) || len(events.stop) != 0 {
			t.Fatalf("readEvents(%s) = %v, want %q", test.wire, err, test.want)
		}
	}
}

func TestControllerKeepsActiveBridge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c Controller
		project := t.TempDir()
		host, engine := net.Pipe()
		defer engine.Close()
		done := make(chan error, 1)
		go func() {
			defer host.Close()
			done <- c.exchange(t.Context(), t.Context(), host, json.NewDecoder(host), project, nil, true)
		}()
		dec := json.NewDecoder(engine)
		readBridgeMessage(t, dec, Breakpoints)

		other, peer := net.Pipe()
		defer other.Close()
		defer peer.Close()
		if err := c.exchange(t.Context(), t.Context(), other, json.NewDecoder(other), project, nil, true); err == nil {
			t.Fatal("replaced an active engine")
		}

		c.SetBreakpoints(filepath.Join(project, "Bullet.spx"), []int{8})
		synctest.Wait() // The writer is waiting for the engine to read its new snapshot.
		if err := c.Resume(StepIn); err != nil {
			t.Fatal(err)
		}
		if err := c.Resume(Continue); err == nil {
			t.Fatal("replaced a pending step with continue")
		}
		if msg := readBridgeMessage(t, dec, Breakpoints); !slices.Equal(msg.Breakpoints["Bullet.spx"], []int{8}) {
			t.Fatalf("updated snapshot = %+v", msg)
		}
		readBridgeMessage(t, dec, StepIn)
		engine.Close()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestControllerReportsBrokenCommandStream(t *testing.T) {
	for _, phase := range []string{"initial snapshot", "update", "resume"} {
		t.Run(phase, func(t *testing.T) {
			ln := bridgeListener(t)
			engine, err := net.DialTCP("tcp4", nil, ln.Addr().(*net.TCPAddr))
			if err != nil {
				t.Fatal(err)
			}
			defer engine.Close()
			host, err := ln.AcceptTCP()
			if err != nil {
				t.Fatal(err)
			}
			defer host.Close()
			closeWriter := func() {
				t.Helper()
				if err := host.CloseWrite(); err != nil {
					t.Fatal(err)
				}
			}
			if phase == "initial snapshot" {
				closeWriter()
			}
			root := t.TempDir()
			var c Controller
			done := make(chan error, 1)
			go func() { done <- c.exchange(t.Context(), t.Context(), host, json.NewDecoder(host), root, nil, true) }()
			if phase != "initial snapshot" {
				readBridgeMessage(t, json.NewDecoder(engine), Breakpoints)
				closeWriter()
				if phase == "update" {
					c.SetBreakpoints(filepath.Join(root, "Game.spx"), []int{3})
				} else if err := c.Resume(Continue); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-done:
				var op *net.OpError
				if !errors.As(err, &op) || op.Op != "write" {
					t.Fatalf("command stream failure = %v, want the write error", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("failed command left the reader blocked")
			}
			if err := c.Resume(Continue); err == nil {
				t.Fatal("failed bridge still accepts commands")
			}
		})
	}
}
