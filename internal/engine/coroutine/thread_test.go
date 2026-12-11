/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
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
	"testing/synctest"
	"time"
)

type namedOwner struct{}

type invalidNamedOwner struct{}

func TestThreadIdentity(t *testing.T) {
	scheduler := New(nil)
	var wantID int64
	for _, test := range []struct {
		name  string
		owner any
		want  string
	}{
		{"nil owner", nil, ""},
		{"string owner", "script", "script"},
		{"named owner", &namedOwner{}, "named-thread"},
		{"invalid Name signature", &invalidNamedOwner{}, "*invalidNamedOwner"},
		{"value owner", struct{}{}, ""},
		{"anonymous pointer", &struct{}{}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			wantID++
			thread := scheduler.newThread(test.owner)
			t.Cleanup(thread.Cancel)
			if got := thread.ID(); got != wantID {
				t.Errorf("ID = %d, want %d", got, wantID)
			}
			if got := thread.Name(); got != test.want {
				t.Errorf("Name = %q, want %q", got, test.want)
			}
			want := fmt.Sprintf("id=%d name=%s ", wantID, test.want)
			if got := thread.String(); got != want {
				t.Errorf("String = %q, want %q", got, want)
			}
		})
	}
}

func TestSetWarp(t *testing.T) {
	for _, tt := range []struct {
		name     string
		previous bool
		enabled  bool
	}{
		{"stay disabled", false, false},
		{"enable", false, true},
		{"disable", true, false},
		{"stay enabled", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			thread := New(nil).newThread("warp")
			thread.SetWarp(tt.previous)
			const startedAt = int64(123)
			thread.warpStart.Store(startedAt)

			if previous := thread.SetWarp(tt.enabled); previous != tt.previous {
				t.Fatalf("SetWarp returned %v, want previous mode %v", previous, tt.previous)
			}
			if got := thread.Warp(); got != tt.enabled {
				t.Fatalf("Warp = %v, want %v", got, tt.enabled)
			}
			wantStart := startedAt
			if tt.enabled != tt.previous {
				wantStart = 0
			}
			if got := thread.warpStart.Load(); got != wantStart {
				t.Fatalf("warp budget started at %d, want %d", got, wantStart)
			}
		})
	}
}

func TestShouldYield(t *testing.T) {
	t.Run("without warp", func(t *testing.T) {
		thread := New(nil).newThread("loop")
		if !thread.ShouldYield(time.Hour) {
			t.Fatal("ordinary loop did not yield")
		}
		if got := thread.warpStart.Load(); got != 0 {
			t.Fatalf("ordinary loop started a warp budget at %d", got)
		}
	})

	t.Run("start budget", func(t *testing.T) {
		thread := New(nil).newThread("warp")
		thread.SetWarp(true)
		if thread.ShouldYield(time.Hour) {
			t.Fatal("first warp loop edge yielded before starting its budget")
		}
		if thread.warpStart.Load() == 0 {
			t.Fatal("first warp loop edge did not start its budget")
		}
	})

	t.Run("within budget", func(t *testing.T) {
		thread := New(nil).newThread("warp")
		thread.SetWarp(true)
		startedAt := time.Now().Add(-time.Minute).UnixNano()
		thread.warpStart.Store(startedAt)
		if thread.ShouldYield(time.Hour) {
			t.Fatal("warp loop yielded before exhausting its budget")
		}
		if got := thread.warpStart.Load(); got != startedAt {
			t.Fatalf("warp loop changed its budget start to %d, want %d", got, startedAt)
		}
	})

	t.Run("exhausted budget", func(t *testing.T) {
		thread := New(nil).newThread("warp")
		thread.SetWarp(true)
		thread.warpStart.Store(time.Now().Add(-time.Hour).UnixNano())
		if !thread.ShouldYield(time.Minute) {
			t.Fatal("warp loop did not yield after exhausting its budget")
		}
		if got := thread.warpStart.Load(); got != 0 {
			t.Fatalf("exhausted warp budget was not reset: %d", got)
		}
		if thread.ShouldYield(time.Minute) || thread.warpStart.Load() == 0 {
			t.Fatal("warp loop did not start a fresh budget after yielding")
		}
	})
}

func TestIsSchedTimeoutUsesFrameTimestampAndThreshold(t *testing.T) {
	thread := New(nil).newThread("scheduler")
	if thread.IsSchedTimeout(float64(time.Hour / time.Millisecond)) {
		t.Fatal("new scheduler frame was already timed out")
	}
	if !thread.IsSchedTimeout(-1) {
		t.Fatal("negative scheduler timeout did not expire immediately")
	}
}

func TestBeginMainRestoresEnclosingStart(t *testing.T) {
	thread := New(nil).newThread("main")
	outerStartedAt := time.Unix(10, 0)
	innerStartedAt := time.Unix(20, 0)

	endOuter := thread.BeginMain(outerStartedAt)
	endInner := thread.BeginMain(innerStartedAt)
	if got := thread.MainStartedAt(); !got.Equal(innerStartedAt) {
		t.Fatalf("inner Main started at %v, want %v", got, innerStartedAt)
	}
	thread.DisableMainTimeout()
	if got := thread.MainStartedAt(); !got.IsZero() {
		t.Fatalf("disabled Main timeout started at %v, want zero", got)
	}

	endInner()
	if got := thread.MainStartedAt(); !got.Equal(outerStartedAt) {
		t.Fatalf("restored outer Main started at %v, want %v", got, outerStartedAt)
	}
	endOuter()
	if got := thread.MainStartedAt(); !got.IsZero() {
		t.Fatalf("finished Main started at %v, want zero", got)
	}
}

func TestDebuggerPreservesRemainingExecutionBudgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := New(nil)
		thread, other := scheduler.newThread("paused"), scheduler.newThread("unpaused")
		thread.IsSchedTimeout(3000)
		other.IsSchedTimeout(3000)
		endOuter := thread.BeginMain(time.Now())
		thread.SetWarp(true)
		thread.ShouldYield(500 * time.Millisecond)
		time.Sleep(250 * time.Millisecond)
		endInner := thread.BeginMain(time.Now())

		const wait = 3100 * time.Millisecond
		time.Sleep(wait)
		thread.ExcludeDebugWait(wait)
		if thread.IsSchedTimeout(3000) || thread.ShouldYield(500*time.Millisecond) || !other.IsSchedTimeout(3000) {
			t.Fatal("debugger wait changed the wrong execution budget")
		}
		if elapsed := time.Since(thread.MainStartedAt()); elapsed != 0 {
			t.Fatalf("inner Main ran for %v during the stop", elapsed)
		}
		thread.DisableMainTimeout()
		time.Sleep(wait)
		thread.ExcludeDebugWait(wait)
		if !thread.MainStartedAt().IsZero() {
			t.Fatal("debugger resume re-enabled a disabled Main timeout")
		}
		endInner()
		if elapsed := time.Since(thread.MainStartedAt()); elapsed != 250*time.Millisecond {
			t.Fatalf("outer Main ran for %v, want 250ms", elapsed)
		}
		time.Sleep(251 * time.Millisecond)
		if !thread.ShouldYield(500*time.Millisecond) || thread.IsSchedTimeout(3000) {
			t.Fatal("warp budget did not expire after 501ms of script time")
		}
		time.Sleep(2500 * time.Millisecond)
		if !thread.IsSchedTimeout(3000) {
			t.Fatal("loop did not time out after 3001ms of script time")
		}
		endOuter()
	})
}

func TestCancelStopsSuspendedThread(t *testing.T) {
	scheduler := New(nil)
	thread := scheduler.Create("suspended", func(me Thread) {
		scheduler.WaitYield(me)
		t.Error("canceled script continued")
	})
	t.Cleanup(func() { scheduler.RunAfterStop(nil) })
	scheduler.JoinFirstSlice(thread)
	thread.Cancel()
	waitForThreadSignal(t, thread.finished.done, "Cancel did not wake the suspended script")
	if !thread.Stopped() || thread.Context().Err() == nil {
		t.Fatal("Cancel did not publish a stop request")
	}
}

func TestIsInCoroutineTracksCaller(t *testing.T) {
	var absent *Scheduler
	if got := absent.Caller(); got != nil {
		t.Fatalf("nil scheduler Caller() = %v, want nil", got)
	}
	if absent.IsInCoroutine() {
		t.Fatal("nil scheduler reported a coroutine")
	}
	scheduler := New(nil)
	other := New(nil)
	if scheduler.Caller() != nil || scheduler.IsInCoroutine() {
		t.Fatal("external caller was reported as a coroutine")
	}

	managed := make(chan bool, 1)
	scheduler.Create("managed", func(me Thread) {
		if got := scheduler.Caller(); got != me {
			t.Errorf("scheduler.Caller() = %v, want %v", got, me)
		}
		if got := other.Caller(); got != nil {
			t.Errorf("other.Caller() = %v, want nil", got)
		}
		managed <- scheduler.IsInCoroutine()
	})
	select {
	case got := <-managed:
		if !got {
			t.Fatal("managed caller was not reported as a coroutine")
		}
	case <-time.After(time.Second):
		t.Fatal("managed caller did not run")
	}
	scheduler.RunAfterStop(nil)
}

func TestExternalCallsPreserveActiveThread(t *testing.T) {
	scheduler := New(nil)
	started, release := make(chan struct{}), make(chan struct{})
	thread := scheduler.Create("active", func(Thread) {
		close(started)
		<-release
	})
	t.Cleanup(func() {
		close(release)
		scheduler.RunAfterStop(nil)
	})
	waitForThreadSignal(t, started, "coroutine did not start")
	if scheduler.Current() != thread {
		t.Fatalf("Current() = %v, want running coroutine %v", scheduler.Current(), thread)
	}

	called := false
	for _, test := range []struct {
		name      string
		call      func(Thread)
		wantPanic any
		wantCall  bool
	}{
		{"worker", func(Thread) { scheduler.WaitToDo(func() { called = true }) }, nil, true},
		{"yield", scheduler.yield, ErrNotCurrent, false},
		{"wait yield", scheduler.WaitYield, ErrNotCurrent, false},
		{"frame", scheduler.WaitNextFrameFor, ErrNotCurrent, false},
		{"loop", scheduler.YieldLoopFor, ErrNotCurrent, false},
		{"round", scheduler.YieldToNextRoundFor, ErrNotCurrent, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			called = false
			if recovered := catchPanic(func() { test.call(thread) }); recovered != test.wantPanic {
				t.Fatalf("panic = %v, want %v", recovered, test.wantPanic)
			}
			if called != test.wantCall {
				t.Fatalf("callback called = %v, want %v", called, test.wantCall)
			}
			if scheduler.Current() != thread || scheduler.Caller() != nil {
				t.Fatal("external call changed script ownership or caller identity")
			}
			scheduler.schedulerMu.Lock()
			defer scheduler.schedulerMu.Unlock()
			_, pending := scheduler.pendingExecution[thread]
			if !pending || scheduler.currentJobs.len() != 0 {
				t.Fatal("external call changed the running script or queued work")
			}
		})
	}
}

func (*namedOwner) Name() string {
	return "named-thread"
}

func (*invalidNamedOwner) Name(_ string) string {
	return "invalid"
}

func waitForThreadSignal(t *testing.T, signal <-chan struct{}, failure string) {
	t.Helper()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-signal:
	case <-timer.C:
		t.Fatal(failure)
	}
}
