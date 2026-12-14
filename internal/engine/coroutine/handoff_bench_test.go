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
	"fmt"
	"testing"
)

// Each operation moves the same group through a chain of fresh signals.
// Reuse thread shells and the source map to exclude goroutine setup.
func BenchmarkHandoffPendingWaiters(b *testing.B) {
	for _, count := range []int{0, 1, 16, 128} {
		for _, hops := range []int{1, 8} {
			b.Run(fmt.Sprintf("waiters=%d/hops=%d", count, hops), func(b *testing.B) {
				s := New(nil)
				chain := make([]Thread, hops+1)
				for i := range chain {
					chain[i] = s.newThread(nil)
				}
				var source map[Thread]struct{}
				if count != 0 {
					source = make(map[Thread]struct{}, count)
					for range count {
						source[s.newThread(nil)] = struct{}{}
					}
				}
				b.ReportAllocs()
				for b.Loop() {
					chain[0].finished.threads = source
					for i := range hops {
						chain[i+1].invocationStartOrExit = nil
						s.handoffPendingWaiters(chain[i], chain[i+1])
					}
				}
				if count > 0 && len(chain[hops].invocationStartOrExit.threads) != count {
					b.Fatal("incomplete handoff")
				}
			})
		}
	}
}

// Compare the old deferred removal with the current cleanup on a completed
// signal. No other goroutine accesses the fixture, so both variants are safe.
func BenchmarkWaitSignalCleanup(b *testing.B) {
	for _, managed := range []bool{false, true} {
		name := "original"
		if managed {
			name = "current"
		}
		b.Run(name, func(b *testing.B) {
			s := New(nil)
			me := s.newThread(nil)
			signal := newCompletion()
			signal.complete()
			b.ReportAllocs()
			for b.Loop() {
				if managed {
					s.schedulerMu.Lock()
					me.waitSignal = &signal
					me.waitSignal.remove(me)
					me.waitSignal = nil
					s.schedulerMu.Unlock()
				} else {
					signal.remove(me)
				}
			}
		})
	}
}
