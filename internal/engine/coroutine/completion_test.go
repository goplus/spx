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

import "testing"

// Leave the invocation unpublished so the test controls exactly when it can
// enter the handler. Cancellation still runs the normal exit path.
func registerUnstartedHandler(s *Scheduler, state *HandlerState, run func(Thread)) Thread {
	return s.registerTask(s.captureAdmission(), Task{
		Owner: "handler",
		RegisterInvocation: func(th Thread) func() {
			return state.RegisterInvocationWithHandoff(th, func(Thread) bool { return true })
		},
		Run: run,
	})
}

func startSignal(t *testing.T, th Thread) *completion {
	t.Helper()
	th.manager.schedulerMu.Lock()
	defer th.manager.schedulerMu.Unlock()
	if th.invocationStartOrExit == nil {
		t.Fatalf("%v has no start-or-exit signal", th)
	}
	return th.invocationStartOrExit
}

// An empty handoff does not need a start signal. If cancellation raced
// with the transfer, an existing signal must no longer hold the waiter.
func checkNoInheritedWaiters(t *testing.T, th Thread) {
	t.Helper()
	th.manager.schedulerMu.Lock()
	defer th.manager.schedulerMu.Unlock()
	if signal := th.invocationStartOrExit; signal != nil {
		checkCompletionWaiters(t, signal)
	}
}

func checkCompletionWaiters(t *testing.T, signal *completion, want ...Thread) {
	t.Helper()
	signal.mu.Lock()
	defer signal.mu.Unlock()
	if len(signal.threads) != len(want) {
		t.Errorf("registered waiters = %v, want %v", signal.threads, want)
		return
	}
	for _, th := range want {
		if _, ok := signal.threads[th]; !ok {
			t.Errorf("missing waiter %v in %v", th, signal.threads)
		}
	}
}

func waitForWaiterExit(t *testing.T, th Thread) {
	t.Helper()
	waitForThreadSignal(t, th.finished.done, "waiter did not exit")
	th.manager.schedulerMu.Lock()
	defer th.manager.schedulerMu.Unlock()
	if th.waitSignal != nil {
		t.Errorf("%v retained a wait signal after exit", th)
	}
}

func TestHandoffCanceledWaiterUnregisters(t *testing.T) {
	for _, test := range []struct {
		name              string
		restarts          int
		restartDuringExit bool
	}{
		{"single", 1, false},
		{"consecutive", 3, false},
		{"restart during cancellation", 1, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := New(nil)
			t.Cleanup(func() { s.RunAfterStop(nil) })
			state := NewHandlerState(RestartExisting)
			register := func() Thread {
				return registerUnstartedHandler(s, &state, func(Thread) { t.Error("unpublished handler ran") })
			}
			first := register()
			waiter := s.Create("waiter", func(Thread) { s.Join(first) })
			waitForThreadSignal(t, waiter.firstSlice.done, "waiter did not block")
			signal := &first.finished
			checkCompletionWaiters(t, signal, waiter)
			for range test.restarts {
				next := register()
				checkCompletionWaiters(t, signal)
				signal = startSignal(t, next)
				checkCompletionWaiters(t, signal, waiter)
			}

			waiter.Cancel()
			var racing Thread
			if test.restartDuringExit {
				// Let cleanup race with one more transfer. Either may win.
				racing = register()
			}
			waitForWaiterExit(t, waiter)
			checkCompletionWaiters(t, signal)
			if racing != nil {
				checkNoInheritedWaiters(t, racing)
			}
			// A later restart must not inherit an already exited waiter.
			checkNoInheritedWaiters(t, register())
		})
	}
}

func TestHandoffReleasesWaitersOnStartOrExit(t *testing.T) {
	for _, outcome := range []string{"start", "cancel-before-start"} {
		t.Run(outcome, func(t *testing.T) {
			s := New(nil)
			t.Cleanup(func() { s.RunAfterStop(nil) })
			state := NewHandlerState(RestartExisting)
			unexpected := func(Thread) { t.Error("unpublished handler ran") }

			// After each join, block again so a second wakeup from the
			// handler's exit would be observable before the latch opens.
			hold := s.NewLatch()
			wait := func(target Thread, join func(Thread)) Thread {
				th := s.Create("waiter", func(Thread) {
					join(target)
					hold.Wait()
				})
				waitForThreadSignal(t, th.firstSlice.done, "waiter did not block")
				return th
			}
			first := registerUnstartedHandler(s, &state, unexpected)
			inherited := wait(first, s.Join)
			canceled := wait(first, s.Join)
			second := registerUnstartedHandler(s, &state, unexpected)
			secondSignal := startSignal(t, second)
			checkCompletionWaiters(t, secondSignal, inherited, canceled)
			direct := wait(second, s.Join)

			finish := s.NewLatch()
			last := registerUnstartedHandler(s, &state, func(me Thread) {
				state.InvocationStarted(me)
				finish.Wait()
			})
			signal := startSignal(t, last)
			checkCompletionWaiters(t, secondSignal)
			checkCompletionWaiters(t, &second.finished)
			checkCompletionWaiters(t, signal, inherited, canceled, direct)
			canceled.Cancel()
			waitForWaiterExit(t, canceled)
			checkCompletionWaiters(t, signal, inherited, direct)

			firstSlice := wait(last, s.JoinFirstSlice)
			full := wait(last, s.Join)
			checkCompletionWaiters(t, &last.firstSlice, firstSlice)
			checkCompletionWaiters(t, &last.finished, full)
			checkCompletionWaiters(t, &hold.opened)
			if outcome == "start" {
				s.publishThreads([]Thread{last})
				s.Update()
				checkCompletionWaiters(t, signal)
				checkCompletionWaiters(t, &hold.opened, inherited, direct, firstSlice)
				checkCompletionWaiters(t, &last.finished, full)
				finish.Open()
			} else {
				last.Cancel()
			}
			waitForThreadSignal(t, last.finished.done, "replacement did not exit")
			s.Update()
			checkCompletionWaiters(t, signal)
			checkCompletionWaiters(t, &hold.opened, inherited, direct, firstSlice, full)
			hold.Open()
			for _, th := range []Thread{inherited, direct, firstSlice, full} {
				waitForWaiterExit(t, th)
			}
		})
	}
}

func TestHandoffRejectsClosedStartSignal(t *testing.T) {
	s := New(nil)
	old, next, waiter := s.newThread("old"), s.newThread("next"), s.newThread("waiter")
	defer old.Cancel()
	defer next.Cancel()
	defer waiter.Cancel()

	// Normally the scheduler clears the pointer when closing the signal.
	// Keep it installed here to exercise the defensive check.
	closed := newCompletion()
	closed.complete()
	s.schedulerMu.Lock()
	next.invocationStartOrExit = &closed
	old.finished.add(waiter)
	waiter.waitSignal = &old.finished
	s.schedulerMu.Unlock()

	s.handoffPendingWaiters(old, next)
	checkCompletionWaiters(t, &old.finished, waiter)
	checkCompletionWaiters(t, &closed)
	s.schedulerMu.Lock()
	defer s.schedulerMu.Unlock()
	if waiter.waitSignal != &old.finished || next.invocationStartOrExit != &closed {
		t.Fatal("handoff changed the registration or replaced the closed signal")
	}
}

func TestMarkInvocationStartedIgnoresNilAndForeignThreads(t *testing.T) {
	s, other := New(nil), New(nil)
	foreign := other.newThread("foreign")
	defer foreign.Cancel()
	signal := newCompletion()
	other.schedulerMu.Lock()
	foreign.invocationStartOrExit = &signal
	other.schedulerMu.Unlock()

	s.markInvocationStarted(nil)
	s.markInvocationStarted(foreign)
	if startSignal(t, foreign) != &signal {
		t.Fatal("foreign start signal was replaced")
	}
	select {
	case <-signal.done:
		t.Fatal("foreign start signal was completed")
	default:
	}
	other.markInvocationStarted(foreign)
	waitForThreadSignal(t, signal.done, "owning scheduler did not complete the signal")
}

func TestCompletionRejectsLateWaiter(t *testing.T) {
	waiter := New(nil).newThread("waiter")
	defer waiter.Cancel()
	signal := newCompletion()
	signal.complete()
	if signal.add(waiter) {
		t.Fatal("completed signal accepted a late waiter")
	}
	checkCompletionWaiters(t, &signal)
}
