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
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goplus/spx/v4/internal/core/clock"
)

func newLoopScheduler(t *testing.T) *Scheduler {
	t.Helper()
	scheduler := New(nil)
	clock.Start()
	t.Cleanup(func() { scheduler.RunAfterStop(nil) })
	return scheduler
}

func stepLoopFrame(s *Scheduler) time.Duration {
	clock.Update(1.0/clock.DefaultFPS, clock.DefaultFPS)
	s.Update()
	return s.currentLoopBudget()
}

func TestLoopBudgetYieldsWithoutStoppingScript(t *testing.T) {
	scheduler := newLoopScheduler(t)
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
	stepLoopFrame(scheduler)
	if iterations <= previous || th.Stopped() {
		t.Fatalf("script did not continue after budget: %d -> %d", previous, iterations)
	}
}

func TestScriptRoundAdvancesForSameFrameLoopRounds(t *testing.T) {
	scheduler := newLoopScheduler(t)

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
	scheduler := newLoopScheduler(t)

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
	scheduler := newLoopScheduler(t)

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
		s := newLoopScheduler(t)
		var frames []int64
		th := s.Create(nil, func(me Thread) {
			s.WaitNextFrameFor(me)
			// Three 35 ms cycles followed by one light redraw.
			for _, steps := range []int{7, 7, 7, 1} {
				for range steps {
					time.Sleep(5 * time.Millisecond)
					s.YieldLoopFor(me)
				}
				s.RequestRedraw()
				frames = append(frames, clock.Frame())
				s.YieldLoopFor(me)
			}
		})
		s.JoinFirstSlice(th)

		if got := stepLoopFrame(s); got != loopWorkBudget {
			t.Fatalf("first clipped frame changed budget to %v", got)
		}
		expanded := stepLoopFrame(s)
		if expanded <= loopWorkBudget || expanded > maxAdaptiveLoopBudget {
			t.Fatalf("budget after split redraw = %v", expanded)
		}
		stepLoopFrame(s)
		stepLoopFrame(s)
		if got := stepLoopFrame(s); got <= loopWorkBudget || got >= expanded {
			t.Fatalf("light redraw should gradually reduce %v, got %v", expanded, got)
		}
		if !slices.Equal(frames, []int64{2, 3, 4, 5}) {
			t.Fatalf("redraw frames = %v, want [2 3 4 5]", frames)
		}
		if got := stepLoopFrame(s); got != loopWorkBudget {
			t.Fatalf("idle budget = %v, want %v", got, loopWorkBudget)
		}
	})
}

func TestAdaptiveLoopBudgetRequiresSingleClipThenRedraw(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newLoopScheduler(t)
		th := s.Create(nil, func(me Thread) {
			clip := func() {
				time.Sleep(maxAdaptiveLoopBudget)
				s.YieldLoopFor(me)
			}
			redraw := func() {
				s.RequestRedraw()
				s.YieldLoopFor(me)
			}
			s.WaitNextFrameFor(me)
			clip()
			s.WaitNextFrameFor(me) // A gap discards the clipped frame.
			redraw()
			clip()
			redraw() // The combined work exceeds the ceiling.
			for range 4 {
				clip()
			}
			redraw() // A redraw after multiple clips must not expand the budget.
		})
		s.JoinFirstSlice(th)

		for frame := 1; frame <= 10; frame++ {
			want := loopWorkBudget
			if frame == 5 || frame == 6 {
				want = maxAdaptiveLoopBudget
			}
			if got := stepLoopFrame(s); got != want {
				t.Fatalf("budget after frame %d = %v, want %v", frame, got, want)
			}
		}
	})
}
