/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package spx

import (
	"fmt"
	"testing"

	"github.com/goplus/spx/v4/internal/core/clock"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
)

// A and X run before the first work receiver gets a turn. X replaces A's
// receiver. These traces compare relative order and visible values with
// scratch-vm b3266a0c (event_broadcastandwait and control_wait 0).
func TestBroadcastAndWaitReplacementVisibility(t *testing.T) {
	for _, test := range []struct {
		name string
		want []string
	}{
		{"no yield", []string{"enter", "finish", "A=1", "X=1"}},
		{"write then yield", []string{"enter", "A=1", "finish", "X=1"}},
		{"yield then write", []string{"enter", "A=0", "finish", "X=1"}},
		{"nested wait", []string{"enter", "inner-in", "A=0", "inner-out", "finish", "X=1"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, game := setupRuntimeEventGame(t)
			var log eventOrderLog
			value := 0
			for _, sender := range []string{"A", "X"} {
				game.OnMsg__1("start", func() {
					game.BroadcastAndWait__0("work")
					log.add(fmt.Sprintf("%s=%d", sender, value))
				})
			}
			game.OnMsg__1("work", func() {
				log.add("enter")
				switch test.name {
				case "yield then write":
					game.Wait(0)
				case "nested wait":
					game.BroadcastAndWait__0("inner")
				}
				value = 1
				if test.name == "write then yield" {
					game.Wait(0)
				}
				log.add("finish")
			})
			game.OnMsg__1("inner", func() {
				log.add("inner-in")
				game.Wait(0)
				log.add("inner-out")
			})
			game.Broadcast__0("start")
			s.Update()
			t.Logf("before advancing frame: %v", log.snapshot())
			clock.Update(1.0/30, 30)
			s.Update()
			requireEventOrder(t, &log, test.want)
		})
	}
}

func TestBroadcastAndWaitReplacementFanout(t *testing.T) {
	for _, test := range []struct {
		name        string
		delaySecond bool
		want        []string
	}{
		{"all unstarted", false, []string{"B", "C", "D", "A", "B-end", "C-end", "D-end", "X"}},
		{"completed and started", true, []string{"B", "C", "D", "C", "D", "B", "A", "C-end", "D-end", "X"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s, game := setupRuntimeEventGame(t)
			var log eventOrderLog
			game.OnMsg__1("start", func() {
				game.BroadcastAndWait__0("work")
				log.add("A")
			})
			game.OnMsg__1("start", func() {
				if test.delaySecond {
					game.Wait(0)
				}
				game.BroadcastAndWait__0("work")
				log.add("X")
			})
			for _, name := range []string{"B", "C", "D"} {
				game.OnMsg__1("work", func() {
					log.add(name)
					if name == "B" && test.delaySecond {
						return
					}
					game.Wait(0)
					log.add(name + "-end")
				})
			}
			game.Broadcast__0("start")
			for range 3 {
				s.Update()
				t.Logf("before advancing frame: %v", log.snapshot())
				clock.Update(1.0/30, 30)
			}
			requireEventOrder(t, &log, test.want)
		})
	}
}

// Keep B's original slot between A and X. C and D have already finished
// their warm-up calls, so A's new C and D are appended after X. When X
// broadcasts, B has entered and yielded but C and D have not entered yet.
func TestBroadcastAndWaitReplacementMixedEntry(t *testing.T) {
	s, game := setupRuntimeEventGame(t)
	var log eventOrderLog
	game.OnMsg__1("start", func() {
		game.Wait(0)
		game.BroadcastAndWait__0("work")
		log.add("A")
	})
	game.OnMsg__1("start", func() {
		game.Broadcast__0("work")
		game.Broadcast__0("again")
	})
	game.OnMsg__1("work", func() {
		log.add("B")
		game.Wait(0)
		log.add("B-end")
	})
	for _, name := range []string{"C", "D"} {
		game.OnMsg__1("work", func() { log.add(name) })
	}
	game.OnMsg__1("again", func() {
		game.Wait(0)
		game.BroadcastAndWait__0("work")
		log.add("X")
	})
	game.Broadcast__0("start")
	s.Update()
	requireEventOrder(t, &log, []string{"B", "C", "D"})
	for range 4 {
		clock.Update(1.0/30, 30)
		s.Update()
	}
	// Scratch lets A resume before the already visited B slot runs again.
	requireEventOrder(t, &log, []string{
		"B", "C", "D", "B", "C", "D", "A", "B", "B-end", "X",
	})
}

func TestMessageExecutionContextReleasedOnPanic(t *testing.T) {
	reports := make(chan coroutine.PanicReport, 1)
	s := coroutine.New(func(report coroutine.PanicReport) { reports <- report })
	installRuntimeScheduler(t, s, nil)
	game := new(Game)
	game.bindScriptEvents()
	calls := 0
	game.OnMsg__1("work", func() {
		calls++
		if _, ok := game.scriptEvents.messageExecutions[s.Caller()]; !ok {
			t.Error("receiver did not register its execution context")
		}
		if calls == 1 {
			panic("receiver failure")
		}
	})
	game.BroadcastAndWait__0("work")
	s.RunAfterStop(nil)
	if len(reports) != 1 || (<-reports).Value != "receiver failure" {
		t.Fatal("missing receiver panic")
	}
	if len(game.scriptEvents.messageExecutions) != 0 {
		t.Fatal("panic retained a message execution")
	}
	game.BroadcastAndWait__0("work")
	s.Update()
	if calls != 2 || len(game.scriptEvents.messageExecutions) != 0 {
		t.Fatal("receiver did not recover after panic")
	}
}

// A later task can fail setup after a script handler registered but before
// the batch was published. Its cleanup must clear the unstarted invocation.
func TestScriptEventRegistrationFailureClearsUnstarted(t *testing.T) {
	s := setupRuntimeScheduler(t)
	handler := &scriptEventHandler{HandlerState: coroutine.NewHandlerState(coroutine.RestartExisting)}
	var failed coroutine.Thread
	task := coroutine.Task{
		RegisterInvocation: func(th coroutine.Thread) func() {
			failed = th
			return handler.RegisterInvocation(th)
		},
		Run: func(coroutine.Thread) { t.Error("unpublished receiver ran") },
	}
	func() {
		defer func() {
			if got := recover(); got != "setup failure" {
				t.Fatalf("registration panic = %v", got)
			}
		}()
		s.StartBatch([]coroutine.Task{task, {
			RegisterInvocation: func(coroutine.Thread) func() { panic("setup failure") },
		}}, coroutine.BatchAsync)
	}()
	s.Join(failed)
	handler.invocationMu.Lock()
	pending := handler.unstartedInvocation
	handler.invocationMu.Unlock()
	if pending != nil || !failed.Stopped() {
		t.Fatal("failed batch retained an unstarted invocation")
	}
	ran := false
	next := s.StartBatch([]coroutine.Task{{
		RegisterInvocation: handler.RegisterInvocation,
		Run: func(th coroutine.Thread) {
			handler.markInvocationStarted(th)
			ran = true
		},
	}}, coroutine.BatchAsync)
	s.JoinAll(next)
	if !ran {
		t.Fatal("registration did not recover after batch failure")
	}
}
