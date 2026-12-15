package coroutine

import (
	"slices"
	"testing"
	"time"
)

func TestSoloLoopRespectsRedrawAndStop(t *testing.T) {
	s := newLoopScheduler(t)
	var resumed, redrawn, afterStop bool
	th := s.Create(nil, func(me Thread) {
		s.YieldLoopFor(me)
		resumed = s.resumeLoop(me)
		s.RequestRedraw()
		s.YieldLoopFor(me)
		redrawn = true
		s.StopAtNextYield(me)
		s.YieldLoopFor(me)
		afterStop = true
	})
	s.JoinFirstSlice(th)
	s.Update()
	if !resumed || redrawn || afterStop {
		t.Fatalf("resume=%v redraw=%v canceled=%v", resumed, redrawn, afterStop)
	}
	stepLoopFrame(s)
	if !redrawn || afterStop {
		t.Fatalf("redraw=%v canceled=%v", redrawn, afterStop)
	}
}

func TestSoloLoopDoesNotSkipReadyPeer(t *testing.T) {
	s := newLoopScheduler(t)
	var order []int
	for _, id := range []int{1, 2} {
		th := s.Create(nil, func(me Thread) {
			for range 4 {
				s.YieldLoopFor(me)
				order = append(order, id)
			}
		})
		s.JoinFirstSlice(th)
	}
	s.Update()
	if !slices.Equal(order, []int{1, 2, 1, 2, 1, 2, 1, 2}) {
		t.Fatalf("round order %v", order)
	}
}

func TestSoloLoopPreservesFirstSliceDuringInterruptedScan(t *testing.T) {
	s := newLoopScheduler(t)
	var order []string
	older := s.Create(nil, func(me Thread) {
		s.WaitYield(me)
		order = append(order, "older")
	})
	s.JoinFirstSlice(older)
	s.RunBetweenScripts(func() {})
	expireUpdateAtFirstCheckpoint(s)
	s.Update()
	s.updateWatchdogNow = time.Now
	if !s.waitBatch.active {
		t.Fatal("expected an unpublished wait batch")
	}

	// A newly created script may run before the suspended batch is published.
	// Its first loop edge still has to wake first-slice waiters and yield.
	fresh := s.Create(nil, func(me Thread) {
		order = append(order, "first")
		s.YieldLoopFor(me)
		order = append(order, "next")
	})
	s.JoinFirstSlice(fresh)
	if !slices.Equal(order, []string{"first"}) {
		t.Fatalf("first slice order = %v", order)
	}
	s.Update()
	if !slices.Equal(order, []string{"first", "older", "next"}) {
		t.Fatalf("resumed order = %v", order)
	}
}
