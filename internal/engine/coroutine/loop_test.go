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
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goplus/spx/v4/internal/core/clock"
)

func TestLoopBudgetYieldsWithoutStoppingScript(t *testing.T) {
	scheduler := New(nil)
	clock.Start()
	t.Cleanup(func() { scheduler.RunAfterStop(nil) })
	iterations := 0
	th := scheduler.Create(nil, func(me Thread) {
		for {
			iterations++
			scheduler.YieldLoopFor(me)
		}
	})
	scheduler.JoinFirstSlice(th)
	scheduler.Update()
	if iterations <= 1 || th.Stopped() {
		t.Fatalf("iterations = %d, stopped = %v", iterations, th.Stopped())
	}
	previous := iterations
	clock.Update(1.0/30, 30)
	scheduler.Update()
	if iterations <= previous || th.Stopped() {
		t.Fatalf("script did not continue after budget: %d -> %d", previous, iterations)
	}
}

func TestScriptRoundAdvancesForSameFrameLoopRounds(t *testing.T) {
	scheduler := New(nil)
	clock.Start()
	t.Cleanup(func() { scheduler.RunAfterStop(nil) })

	var rounds []uint64
	th := scheduler.Create(nil, func(me Thread) {
		for range 3 {
			rounds = append(rounds, scheduler.ScriptRound())
			scheduler.YieldLoopFor(me)
		}
	})
	scheduler.JoinFirstSlice(th)
	scheduler.Update()

	if len(rounds) != 3 || rounds[1] <= rounds[0] || rounds[2] <= rounds[1] {
		t.Fatalf("script rounds = %v, want three increasing same-frame rounds", rounds)
	}
}

func TestNextRoundWaitDoesNotAdmitRound(t *testing.T) {
	scheduler := New(nil)
	clock.Start()
	t.Cleanup(func() { scheduler.RunAfterStop(nil) })

	resumed := false
	th := scheduler.Create(nil, func(me Thread) {
		scheduler.YieldToNextRoundFor(me)
		resumed = true
	})
	scheduler.JoinFirstSlice(th)
	scheduler.Update()
	if resumed {
		t.Fatal("passive round wait admitted its own round")
	}

	clock.Update(0, 30)
	scheduler.Update()
	if !resumed {
		t.Fatal("passive round wait did not resume in the next frame")
	}
}

func TestLoopContinuationAdmitsPassiveRoundWait(t *testing.T) {
	scheduler := New(nil)
	clock.Start()
	t.Cleanup(func() { scheduler.RunAfterStop(nil) })

	passiveResumed := false
	passive := scheduler.Create(nil, func(me Thread) {
		scheduler.YieldToNextRoundFor(me)
		passiveResumed = true
	})
	loopResumed := false
	loop := scheduler.Create(nil, func(me Thread) {
		scheduler.YieldLoopFor(me)
		loopResumed = true
	})
	joinFirstSliceAll(scheduler, []Thread{passive, loop})
	scheduler.Update()
	if !passiveResumed || !loopResumed {
		t.Fatalf("same-frame round resumed passive=%v loop=%v", passiveResumed, loopResumed)
	}
}

func TestCanceledLoopDoesNotAdmitPassiveRoundWait(t *testing.T) {
	scheduler := New(nil)
	clock.Start()
	loop := scheduler.newThread("loop")
	jobs := []*waitJob{
		{thread: scheduler.newThread("passive"), kind: waitNextRound},
		{thread: loop, kind: waitLoop},
	}
	for _, job := range jobs {
		scheduler.roundJobs.pushBack(job)
	}
	// Cancellation can happen after the wait scan has staged the loop.
	loop.Cancel()
	state := updateState{frame: clock.Frame(), workDeadline: time.Now().Add(time.Hour)}
	if scheduler.queueNextRound(&state) {
		t.Fatal("canceled loop admitted a same-frame round")
	}
	if scheduler.ScriptRound() != 0 || jobs[0].kind != waitNextRound || jobs[1].kind != waitLoop {
		t.Fatal("rejected round changed script round or wait kinds")
	}
	assertWaitQueue(t, &scheduler.currentJobs, nil)
	assertWaitQueue(t, &scheduler.roundJobs, jobs)
}

func TestRunBetweenScriptsSkipsCanceledMainThreadCall(t *testing.T) {
	scheduler := New(nil)
	canceled := scheduler.newThread("canceled")
	canceled.stopped.Store(true)
	var called atomic.Bool
	scheduler.queueMainThreadCallForTest(canceled, func() { called.Store(true) })

	scheduler.pumpMainThread()
	if called.Load() {
		t.Fatal("canceled coroutine's main-thread callback ran")
	}
}

func TestAdaptiveLoopBudgetCompletesSplitRedrawInSingleFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := New(nil)
		clock.Start()
		t.Cleanup(func() { scheduler.RunAfterStop(nil) })

		var completedFrames []int64
		th := scheduler.Create("sim", func(me Thread) {
			// Yield once so the script starts cleanly inside Update.
			scheduler.YieldLoopFor(me)
			for range 3 {
				// 35ms of non-redraw loop work across 7 iterations, then redraw.
				for range 7 {
					time.Sleep(5 * time.Millisecond)
					scheduler.YieldLoopFor(me)
				}
				scheduler.RequestRedraw()
				completedFrames = append(completedFrames, clock.Frame())
				scheduler.YieldLoopFor(me)
			}
		})
		scheduler.JoinFirstSlice(th)

		// Frame 1: hits the 25ms base budget without redrawing.
		clock.Update(1.0/30, 30)
		scheduler.Update()
		if len(completedFrames) != 0 {
			t.Fatalf("first cycle completed in frame 1: %v", completedFrames)
		}

		// Frame 2: finishes remaining 10ms + redraws; budget adapts to cover ~35ms.
		clock.Update(1.0/30, 30)
		scheduler.Update()
		if len(completedFrames) != 1 || completedFrames[0] != 2 {
			t.Fatalf("first cycle redraw frames = %v, want [2]", completedFrames)
		}
		if got := scheduler.currentLoopBudget(); got <= loopWorkBudget || got > maxAdaptiveLoopBudget {
			t.Fatalf("adapted budget = %v, want (%v, %v]", got, loopWorkBudget, maxAdaptiveLoopBudget)
		}

		// Frame 3 & 4: subsequent 35ms cycles each complete in a single engine frame.
		clock.Update(1.0/30, 30)
		scheduler.Update()
		clock.Update(1.0/30, 30)
		scheduler.Update()
		if len(completedFrames) != 3 || completedFrames[1] != 3 || completedFrames[2] != 4 {
			t.Fatalf("completed redraw frames = %v, want [2 3 4]", completedFrames)
		}

		// Idle frame resets adaptive budget back to base 25ms.
		clock.Update(1.0/30, 30)
		scheduler.Update()
		if got := scheduler.currentLoopBudget(); got != loopWorkBudget {
			t.Fatalf("idle budget = %v, want %v", got, loopWorkBudget)
		}
	})
}

func TestAdaptiveLoopBudgetStaysBaseForNonDrawingLoops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := New(nil)
		clock.Start()
		t.Cleanup(func() { scheduler.RunAfterStop(nil) })

		th := scheduler.Create("spin", func(me Thread) {
			scheduler.YieldLoopFor(me)
			for {
				time.Sleep(5 * time.Millisecond)
				scheduler.YieldLoopFor(me)
			}
		})
		scheduler.JoinFirstSlice(th)

		for range 4 {
			clock.Update(1.0/30, 30)
			scheduler.Update()
			if got := scheduler.currentLoopBudget(); got != loopWorkBudget {
				t.Fatalf("non-drawing loop expanded budget to %v, want %v", got, loopWorkBudget)
			}
		}
	})
}

func TestAdaptiveLoopBudgetRevertsAfterConsecutiveClippedFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := New(nil)
		clock.Start()
		t.Cleanup(func() { scheduler.RunAfterStop(nil) })

		draw := true
		th := scheduler.Create("switch", func(me Thread) {
			scheduler.YieldLoopFor(me)
			for {
				for range 7 {
					time.Sleep(5 * time.Millisecond)
					scheduler.YieldLoopFor(me)
				}
				if draw {
					scheduler.RequestRedraw()
					scheduler.YieldLoopFor(me)
				}
			}
		})
		scheduler.JoinFirstSlice(th)

		// Frame 1 (clipped) + Frame 2 (redraw) -> expands budget.
		clock.Update(1.0/30, 30)
		scheduler.Update()
		clock.Update(1.0/30, 30)
		scheduler.Update()
		if got := scheduler.currentLoopBudget(); got <= loopWorkBudget {
			t.Fatalf("expected expanded budget after split redraw, got %v", got)
		}

		// Switch to non-drawing loop: two consecutive clipped frames revert to base 25ms.
		draw = false
		clock.Update(1.0/30, 30)
		scheduler.Update()
		clock.Update(1.0/30, 30)
		scheduler.Update()
		if got := scheduler.currentLoopBudget(); got != loopWorkBudget {
			t.Fatalf("budget after consecutive clipped non-redraw frames = %v, want %v", got, loopWorkBudget)
		}
	})
}
