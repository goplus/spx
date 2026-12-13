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

package coroutine

import (
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/goplus/spx/v4/internal/core/clock"
)

func TestRestartHandlerIgnoresRetiredCleanup(t *testing.T) {
	scheduler := New(nil)
	state := NewHandlerState(RestartExisting)
	first, second, third := scheduler.newThread("first"), scheduler.newThread("second"), scheduler.newThread("third")
	defer scheduler.Stop(first)
	defer scheduler.Stop(second)
	defer scheduler.Stop(third)
	retireFirst := state.RegisterInvocation(first)
	retireSecond := state.RegisterInvocation(second)
	defer retireSecond()
	if !first.Stopped() || second.Stopped() {
		t.Fatal("restart did not replace the prior invocation")
	}
	retireFirst()
	retireThird := state.RegisterInvocation(third)
	defer retireThird()
	if !second.Stopped() || third.Stopped() {
		t.Fatal("retired cleanup released the current invocation")
	}
}

func TestRestartHandlerPreservesOnlyActiveOrder(t *testing.T) {
	for _, name := range []string{"absent", "active", "canceled", "completed"} {
		t.Run(name, func(t *testing.T) {
			scheduler := New(nil)
			state := NewHandlerState(RestartExisting)
			previous, next := scheduler.newThread("previous"), scheduler.newThread("next")
			defer previous.Cancel()
			defer next.Cancel()
			if name != "absent" {
				state.RegisterInvocation(previous)
			}
			switch name {
			case "canceled":
				previous.Cancel()
			case "completed":
				// Retain handler state until cleanup, as completion can do.
				previous.cancelFunc()
			}
			want := next.resumeOrder
			if name == "active" {
				want = previous.resumeOrder
			}
			cleanup := state.RegisterInvocation(next)
			defer cleanup()
			if next.resumeOrder != want {
				t.Fatalf("restart order = %d, want %d", next.resumeOrder, want)
			}
		})
	}
}

func TestRestartHandlerAllowsNilReplacement(t *testing.T) {
	scheduler := New(nil)
	state := NewHandlerState(RestartExisting)
	previous := scheduler.newThread("previous")
	defer previous.Cancel()
	state.RegisterInvocation(previous)
	cleanup := state.RegisterInvocation(nil)
	defer cleanup()
	if !previous.Stopped() || state.active != nil {
		t.Fatal("nil replacement did not retire the previous invocation")
	}
}

func TestConcurrentHandlerRestartWaitsForPreviousCancellation(t *testing.T) {
	scheduler := New(nil)
	state := NewHandlerState(RestartExisting)
	previous, first, latest := scheduler.newThread("previous"), scheduler.newThread("first"), scheduler.newThread("latest")
	state.RegisterInvocation(previous)
	cancelEntered := make(chan struct{})
	releaseCancel := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseCancel) }) }
	t.Cleanup(func() {
		release()
		scheduler.Stop(previous)
		scheduler.Stop(first)
		scheduler.Stop(latest)
	})
	cancel := previous.cancelFunc
	previous.cancelFunc = func() {
		close(cancelEntered)
		<-releaseCancel
		cancel()
	}

	firstDone := make(chan struct{})
	go func() {
		state.RegisterInvocation(first)
		close(firstDone)
	}()
	waitForThreadSignal(t, cancelEntered, "first restart did not begin canceling its predecessor")
	latestDone := make(chan struct{})
	go func() {
		state.RegisterInvocation(latest)
		close(latestDone)
	}()
	returnedEarly := false
	select {
	case <-latestDone:
		returnedEarly = true
	case <-time.After(20 * time.Millisecond):
	}
	// Unblock both registrations before reporting a failure, so neither the
	// canceled predecessor nor handler state remains locked during cleanup.
	release()
	waitForThreadSignal(t, firstDone, "first restart did not finish after cancellation")
	waitForThreadSignal(t, latestDone, "latest restart did not finish after cancellation")
	if returnedEarly {
		t.Fatal("concurrent restart returned before the previous replacement finished canceling its predecessor")
	}
	if !first.Stopped() || latest.Stopped() {
		t.Fatal("concurrent restarts did not retain only the latest invocation")
	}
}

func TestIgnoreHandlerAllowsCanceledAndCompletedInvocations(t *testing.T) {
	scheduler := New(nil)
	state := NewHandlerState(IgnoreWhileRunning)
	first, second := scheduler.newThread("first"), scheduler.newThread("second")
	defer scheduler.Stop(first)
	defer scheduler.Stop(second)
	retireFirst := state.RegisterInvocation(first)
	if cleanup := state.RegisterInvocation(second); cleanup != nil || !second.Stopped() {
		t.Fatal("overlapping invocation was admitted")
	}
	scheduler.Stop(first)
	third := scheduler.newThread("third")
	defer scheduler.Stop(third)
	retireThird := state.RegisterInvocation(third)
	if retireThird == nil || third.Stopped() {
		t.Fatal("canceled invocation retained admission")
	}
	retireFirst()
	// Context completion alone must not release admission before cleanup.
	third.cancelFunc()
	fourth := scheduler.newThread("fourth")
	defer scheduler.Stop(fourth)
	if cleanup := state.RegisterInvocation(fourth); cleanup != nil || !fourth.Stopped() {
		t.Fatal("retired cleanup released the current invocation")
	}
	retireThird()
	fifth := scheduler.newThread("fifth")
	defer scheduler.Stop(fifth)
	retireFifth := state.RegisterInvocation(fifth)
	if retireFifth == nil || fifth.Stopped() {
		t.Fatal("completed invocation retained admission")
	}
	retireFifth()
}

func TestHandlerRestartFrameOrder(t *testing.T) {
	for _, test := range []struct {
		name      string
		policy    HandlerPolicy
		completed bool
		canceled  bool
		restarts  int
		want      []string
	}{
		{"active restart", RestartExisting, false, false, 1, []string{"replacement", "sibling"}},
		{"consecutive restarts", RestartExisting, false, false, 2, []string{"replacement", "sibling"}},
		{"canceled restart", RestartExisting, false, true, 1, []string{"sibling", "replacement"}},
		{"completed restart", RestartExisting, true, false, 1, []string{"sibling", "replacement"}},
		{"ignored overlap", IgnoreWhileRunning, false, false, 1, []string{"first", "sibling"}},
		{"ignore after cancellation", IgnoreWhileRunning, false, true, 1, []string{"sibling", "replacement"}},
		{"ignore after completion", IgnoreWhileRunning, true, false, 1, []string{"sibling", "replacement"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			scheduler := New(nil)
			clock.Start()
			t.Cleanup(func() {
				scheduler.RunAfterStop(nil)
			})
			state := NewHandlerState(test.policy)
			var order []string
			startHandler := func(name string, completed bool) Thread {
				return scheduler.createThread(scheduler.captureAdmission(), Task{
					Owner:              name,
					RegisterInvocation: state.RegisterInvocation,
					Run: func(Thread) {
						if !completed {
							scheduler.WaitNextFrame()
							order = append(order, name)
						}
					},
				})
			}
			first := startHandler("first", test.completed)
			scheduler.JoinFirstSlice(first)
			if test.completed {
				scheduler.Join(first)
			}
			sibling := scheduler.Create("sibling", func(Thread) {
				scheduler.WaitNextFrame()
				order = append(order, "sibling")
			})
			scheduler.JoinFirstSlice(sibling)

			var replacement Thread
			for range test.restarts {
				if test.canceled {
					// Keep the old invocation's cleanup pending during registration.
					scheduler.runMu.Lock()
					scheduler.Stop(first)
					replacement = startHandler("replacement", false)
					scheduler.runMu.Unlock()
				} else {
					replacement = startHandler("replacement", false)
				}
				scheduler.JoinFirstSlice(replacement)
			}
			if replacement.ID() <= sibling.ID() || first.ID() >= sibling.ID() {
				t.Fatal("restarting a handler changed thread identity order")
			}

			scheduler.Update()
			clock.Update(1.0/30, 30)
			scheduler.Update()
			if !slices.Equal(order, test.want) {
				t.Fatalf("frame order = %v, want %v", order, test.want)
			}
		})
	}
}

func TestPendingRestartWaiterResumesAfterReplacementStarts(t *testing.T) {
	scheduler := New(nil)
	clock.Start()
	t.Cleanup(func() { scheduler.RunAfterStop(nil) })
	state := NewHandlerState(RestartExisting)
	pending := true
	register := func(thread Thread) func() {
		return state.RegisterInvocationWithHandoff(thread, func(Thread) bool { return pending })
	}
	var order []string

	previous := scheduler.StartBatch([]Task{{
		Owner:              "previous",
		RegisterInvocation: register,
		Run: func(me Thread) {
			scheduler.YieldToNextRoundFor(me)
			state.InvocationStarted(me)
			order = append(order, "previous-started")
		},
	}}, BatchAsync)[0]
	scheduler.JoinFirstSlice(previous)

	waiter := scheduler.Create("waiter", func(Thread) {
		scheduler.Join(previous)
		order = append(order, "waiter-resumed")
	})
	scheduler.JoinFirstSlice(waiter)

	replacement := scheduler.StartBatch([]Task{{
		Owner:              "replacement",
		RegisterInvocation: register,
		Run: func(me Thread) {
			pending = false
			state.InvocationStarted(me)
			order = append(order, "replacement-started")
			scheduler.WaitNextFrame()
			order = append(order, "replacement-finished")
		},
	}}, BatchAsync)[0]

	scheduler.Update()
	if want := []string{"replacement-started", "waiter-resumed"}; !slices.Equal(order, want) {
		t.Fatalf("restart order = %v, want %v", order, want)
	}
	if replacement.Stopped() {
		t.Fatal("replacement stopped before its second slice")
	}
}
