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
	"strings"
	"testing"
	"testing/synctest"
)

// Only managed callers already registered on finished participate in handoff.
func TestJoinAcrossHandlerRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := New(nil)
		defer s.RunAfterStop(nil)
		state := NewHandlerState(RestartExisting)
		old := registerUnstartedHandler(s, &state, func(Thread) { t.Error("retired handler ran") })
		managed := s.Create("managed", func(Thread) { s.Join(old) })
		first := s.Create("first slice", func(Thread) { s.JoinFirstSlice(old) })
		external := make(chan struct{})
		go func() {
			s.Join(old)
			close(external)
		}()
		// Ensure the external goroutine has actually blocked before replacing old.
		synctest.Wait()
		checkCompletionWaiters(t, &old.finished, managed)
		checkCompletionWaiters(t, &old.firstSlice, first)
		select {
		case <-external:
			t.Fatal("external Join returned before the target exited")
		default:
		}

		finish := s.NewLatch()
		var replacement Thread
		late := s.Create("late", func(Thread) {
			replacement = registerUnstartedHandler(s, &state, func(me Thread) {
				state.InvocationStarted(me)
				finish.Wait()
			})
			// This slice still owns runMu, so old cannot have finished yet.
			s.Join(old)
		})
		synctest.Wait()
		waitForThreadSignal(t, old.finished.done, "old handler did not exit")
		waitForThreadSignal(t, external, "external Join followed the replacement")
		waitForWaiterExit(t, first)
		waitForWaiterExit(t, late)
		after := s.Create("after exit", func(Thread) { s.Join(old) })
		waitForWaiterExit(t, after)
		checkCompletionWaiters(t, startSignal(t, replacement), managed)

		s.publishThreads([]Thread{replacement})
		synctest.Wait()
		waitForWaiterExit(t, managed)
		checkCompletionWaiters(t, &finish.opened, replacement)
		finish.Open()
		waitForWaiterExit(t, replacement)
	})
}

// Keep replacements unpublished to distinguish waiting for the old batch
// from waiting for its replacements. Real broadcasts publish the whole batch.
func TestJoinAllAcrossHandlerRestarts(t *testing.T) {
	for _, test := range []struct {
		name        string
		replace     string
		bState      string
		wantHandoff string
	}{
		{"current", "B", "pending", "B"},
		{"later", "C", "pending", ""},
		{"second now current", "C", "finished", "C"},
		{"later pair", "CD", "pending", ""},
		{"all unstarted", "BCD", "pending", "B"},
		{"started current and unstarted siblings", "BCD", "started", ""},
		{"started current kept", "CD", "started", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := New(nil)
			t.Cleanup(func() { s.RunAfterStop(nil) })
			const names = "BCD"
			var states [3]HandlerState
			var originals []Thread
			var replacements [3]Thread
			holdB := s.NewLatch()
			for i := range states {
				state := &states[i]
				*state = NewHandlerState(RestartExisting)
				th := registerUnstartedHandler(s, state, func(me Thread) {
					state.InvocationStarted(me)
					if i == 0 && test.bState == "started" {
						holdB.Wait()
					}
				})
				originals = append(originals, th)
			}
			if test.bState == "started" {
				s.publishThreads(originals[:1])
				s.Update()
				checkCompletionWaiters(t, &holdB.opened, originals[0])
			}
			caller := s.Create("A", func(Thread) { s.JoinAll(originals) })
			waitForThreadSignal(t, caller.firstSlice.done, "A did not block")
			checkCompletionWaiters(t, &originals[0].finished, caller)
			for _, th := range originals[1:] {
				checkCompletionWaiters(t, &th.finished)
			}

			if test.bState == "finished" {
				s.publishThreads(originals[:1])
				s.Update()
				checkCompletionWaiters(t, &originals[1].finished, caller)
			}

			// As in a broadcast, register every replacement in one managed slice.
			s.RunSync("restart", func(Thread) {
				for i, name := range names {
					if !strings.ContainsRune(test.replace, name) {
						continue
					}
					state := &states[i]
					if i == 0 && test.bState == "started" {
						// The event layer declines handoff after handler entry.
						replacements[i] = s.registerTask(s.captureAdmission(), Task{
							RegisterInvocation: state.RegisterInvocation,
							Run:                state.InvocationStarted,
						})
					} else {
						replacements[i] = registerUnstartedHandler(s, state, state.InvocationStarted)
					}
				}
			})
			for i, next := range replacements {
				if next != nil {
					waitForThreadSignal(t, originals[i].finished.done, "retired handler did not exit")
					if i != 0 && test.wantHandoff != string(names[i]) {
						checkNoInheritedWaiters(t, next)
					}
					continue
				}
				switch {
				case i == 0 && test.bState == "finished":
					continue
				case i == 0 && test.bState == "started":
					holdB.Open()
				default:
					s.publishThreads(originals[i : i+1])
				}
			}
			s.Update()
			if test.wantHandoff != "" {
				next := replacements[strings.Index(names, test.wantHandoff)]
				checkCompletionWaiters(t, startSignal(t, next), caller)
				s.publishThreads([]Thread{next})
			}
			// Replacements of later targets remain unpublished when A returns.
			waitForWaiterExit(t, caller)
		})
	}
}
