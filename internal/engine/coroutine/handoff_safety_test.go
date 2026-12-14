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
	"runtime"
	"testing"
)

func TestHandoffToSelfKeepsInheritedWaiters(t *testing.T) {
	s := New(nil)
	first, next, waiter := s.newThread("first"), s.newThread("next"), s.newThread("waiter")
	defer first.Cancel()
	defer next.Cancel()
	defer waiter.Cancel()
	first.finished.add(waiter)
	s.handoffPendingWaiters(first, next)
	signal := startSignal(t, next)

	// A second lock of the same start signal would block this call forever.
	done := make(chan struct{})
	go func() {
		s.handoffPendingWaiters(next, next)
		close(done)
	}()
	waitForThreadSignal(t, done, "self-handoff blocked")
	checkCompletionWaiters(t, signal, waiter)
	if startSignal(t, next) != signal {
		t.Fatal("self-handoff replaced the signal")
	}
}

func TestHandoffRejectsInvalidTargets(t *testing.T) {
	s, other := New(nil), New(nil)
	t.Cleanup(func() { s.RunAfterStop(nil) })
	old := s.registerTask(s.captureAdmission(), Task{Run: func(Thread) { t.Error("old ran") }})
	waiter := s.Create("waiter", func(Thread) { s.Join(old) })
	waitForThreadSignal(t, waiter.firstSlice.done, "waiter did not block")
	completed := s.Create("completed", func(Thread) {})
	waitForThreadSignal(t, completed.finished.done, "target did not exit")
	foreign := other.newThread("foreign")
	defer foreign.Cancel()
	for _, test := range []struct {
		name    string
		manager *Scheduler
		target  Thread
	}{
		{"nil replacement", s, nil},
		{"foreign replacement", s, foreign},
		{"foreign previous", other, foreign},
		{"finished replacement", s, completed},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.manager.handoffPendingWaiters(old, test.target)
			checkCompletionWaiters(t, &old.finished, waiter)
			s.schedulerMu.Lock()
			defer s.schedulerMu.Unlock()
			if waiter.waitSignal != &old.finished {
				t.Error("waiter moved away from the live source")
			}
		})
	}
	old.Cancel()
	waitForWaiterExit(t, waiter)
}

func TestHandoffEmptySource(t *testing.T) {
	s := New(nil)
	old, next := s.newThread("old"), s.newThread("next")
	defer old.Cancel()
	defer next.Cancel()
	s.handoffPendingWaiters(old, next)
	s.schedulerMu.Lock()
	defer s.schedulerMu.Unlock()
	if next.invocationStartOrExit != nil {
		t.Fatal("empty handoff allocated a start signal")
	}
}

func TestHandlerHandoffCallbackUnwind(t *testing.T) {
	for _, failure := range []string{"panic", "Goexit"} {
		t.Run(failure, func(t *testing.T) {
			s := New(nil)
			t.Cleanup(func() { s.RunAfterStop(nil) })
			state := NewHandlerState(RestartExisting)
			old := s.newThread("old")
			defer old.Cancel()
			retire := state.RegisterInvocation(old)
			var failed Thread
			var recovered any
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer func() { recovered = recover() }()
				s.registerTask(s.captureAdmission(), Task{
					RegisterInvocation: func(th Thread) func() {
						failed = th
						return state.RegisterInvocationWithHandoff(th, func(previous Thread) bool {
							if previous != old {
								t.Error("callback lost the active invocation")
							}
							if state.mu.TryLock() {
								state.mu.Unlock()
								t.Error("callback ran outside the registration lock")
							}
							if failure == "Goexit" {
								runtime.Goexit()
							}
							panic("handoff failure")
						})
					},
					Run: func(Thread) { t.Error("failed registration ran") },
				})
			}()
			waitForThreadSignal(t, done, "registration did not unwind")
			waitForThreadSignal(t, failed.finished.done, "failed registration did not exit")
			if failure == "panic" && recovered != "handoff failure" || failure == "Goexit" && recovered != nil {
				t.Fatalf("unexpected panic: %v", recovered)
			}
			if !state.mu.TryLock() {
				t.Fatal("callback left HandlerState.mu locked")
			}
			active := state.active
			state.mu.Unlock()
			if active != old || old.Stopped() || !failed.Stopped() || s.pendingSetups.Load() != 0 {
				t.Fatal("failed registration changed the active invocation or left setup pending")
			}
			next := registerUnstartedHandler(s, &state, state.InvocationStarted)
			retire()
			if !old.Stopped() || next.Stopped() {
				t.Fatal("subsequent registration did not replace the old invocation")
			}
			s.publishThreads([]Thread{next})
			waitForThreadSignal(t, next.finished.done, "new registration did not finish")
		})
	}
}

// StopAll can cancel an admitted replacement before registration returns.
// Pause on either side of handoff, with no unpublished handler able to run.
func TestHandoffDuringStopAll(t *testing.T) {
	for _, point := range []string{"before transfer", "after transfer"} {
		t.Run(point, func(t *testing.T) {
			s := New(nil)
			state := NewHandlerState(RestartExisting)
			unexpected := func(Thread) { t.Error("unpublished handler ran") }
			old := registerUnstartedHandler(s, &state, unexpected)
			waiter := s.Create("waiter", func(Thread) {
				s.Join(old)
				t.Error("stopped waiter returned normally")
			})
			waitForThreadSignal(t, waiter.firstSlice.done, "waiter did not block")
			paused, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			pause := func() {
				close(paused)
				<-release
			}
			var next Thread
			var inherited *completion
			go func() {
				defer close(done)
				next = s.registerTask(s.captureAdmission(), Task{
					RegisterInvocation: func(th Thread) func() {
						cleanup := state.RegisterInvocationWithHandoff(th, func(Thread) bool {
							if point == "before transfer" {
								pause()
							}
							return true
						})
						if point == "after transfer" {
							s.schedulerMu.Lock()
							inherited = th.invocationStartOrExit
							s.schedulerMu.Unlock()
							pause()
						}
						return cleanup
					},
					Run: unexpected,
				})
			}()
			waitForThreadSignal(t, paused, "registration did not reach barrier")
			if point == "after transfer" && inherited == nil {
				t.Error("replacement did not inherit waiters")
			}
			if inherited != nil {
				checkCompletionWaiters(t, inherited, waiter)
			}
			s.StopAll()
			close(release)
			waitForThreadSignal(t, done, "registration did not return")
			for _, th := range []Thread{waiter, old, next} {
				waitForWaiterExit(t, th)
				if !th.Stopped() {
					t.Errorf("StopAll missed %v", th)
				}
			}
			checkCompletionWaiters(t, &old.finished)
			if inherited != nil {
				checkCompletionWaiters(t, inherited)
			}
			if state.active != nil || s.admissionClosed() || s.pendingSetups.Load() != 0 {
				t.Fatal("StopAll left handler or registration state behind")
			}
			s.RunAfterStop(nil)
		})
	}
}

func TestHandoffReplacementExitsBeforeEntry(t *testing.T) {
	for _, cause := range []string{"cancel during registration", "panic before entry"} {
		t.Run(cause, func(t *testing.T) {
			reports := make(chan PanicReport, 1)
			s := New(func(report PanicReport) { reports <- report })
			t.Cleanup(func() { s.RunAfterStop(nil) })
			state := NewHandlerState(RestartExisting)
			old := registerUnstartedHandler(s, &state, func(Thread) { t.Error("old ran") })
			waiter := s.Create("waiter", func(Thread) { s.Join(old) })
			waitForThreadSignal(t, waiter.firstSlice.done, "waiter did not block")
			var signal *completion
			next := s.registerTask(s.captureAdmission(), Task{
				RegisterInvocation: func(th Thread) func() {
					if cause == "cancel during registration" {
						th.Cancel()
					}
					cleanup := state.RegisterInvocationWithHandoff(th, func(Thread) bool { return true })
					signal = startSignal(t, th)
					checkCompletionWaiters(t, signal, waiter)
					return cleanup
				},
				Run: func(Thread) { panic("before entry") },
			})
			if cause == "panic before entry" {
				s.publishThreads([]Thread{next})
			}
			waitForWaiterExit(t, next)
			waitForWaiterExit(t, waiter)
			waitForThreadSignal(t, signal.done, "start-or-exit signal still open")
			checkCompletionWaiters(t, signal)
			s.drain()
			if cause == "panic before entry" {
				if len(reports) != 1 || (<-reports).Value != "before entry" {
					t.Fatal("missing replacement panic")
				}
			} else if len(reports) != 0 || !next.Stopped() {
				t.Fatal("canceled replacement ran")
			}
		})
	}
}

func TestHandoffSkipsRetiredPrevious(t *testing.T) {
	for _, status := range []string{"canceled", "finished"} {
		t.Run(status, func(t *testing.T) {
			s := New(nil)
			t.Cleanup(func() { s.RunAfterStop(nil) })
			state := NewHandlerState(RestartExisting)
			old := s.registerTask(s.captureAdmission(), Task{Run: func(Thread) {}})
			// Keep a stale registration through the replacement decision.
			retire := state.RegisterInvocation(old)
			waiter := s.Create("waiter", func(Thread) { s.Join(old) })
			waitForThreadSignal(t, waiter.firstSlice.done, "waiter did not block")
			if status == "finished" {
				s.publishThreads([]Thread{old})
				waitForThreadSignal(t, old.finished.done, "old did not finish")
			}
			var next Thread
			s.RunSync("replace", func(Thread) {
				if status == "canceled" {
					// runMu keeps old from reaching finishThread during registration.
					old.Cancel()
				}
				next = registerUnstartedHandler(s, &state, state.InvocationStarted)
			})
			retire()
			waitForWaiterExit(t, waiter)
			checkNoInheritedWaiters(t, next)
			if next.resumeOrder != next.ID() || state.active != next {
				t.Fatal("replacement inherited a retired slot or lost registration")
			}
		})
	}
}
