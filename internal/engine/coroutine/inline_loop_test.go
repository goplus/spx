package coroutine

import (
	"testing"

	"github.com/goplus/spx/v4/internal/core/clock"
)

func TestSoloLoopRespectsRedrawAndStop(t *testing.T) {
	s := New(nil)
	clock.Start()
	t.Cleanup(func() { s.RunAfterStop(nil) })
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
	clock.Update(1.0/30, 30)
	s.Update()
	if !redrawn || afterStop {
		t.Fatalf("redraw=%v canceled=%v", redrawn, afterStop)
	}
}

func TestSoloLoopDoesNotSkipReadyPeer(t *testing.T) {
	s := New(nil)
	clock.Start()
	t.Cleanup(func() { s.RunAfterStop(nil) })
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
	if len(order) != 8 {
		t.Fatalf("missing iterations: %v", order)
	}
	for i, id := range order {
		if id != i%2+1 {
			t.Fatalf("round order %v", order)
		}
	}
}
