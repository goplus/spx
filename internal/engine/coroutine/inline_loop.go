package coroutine

import (
	"runtime"
	"time"

	"github.com/goplus/spx/v4/internal/core/clock"
)

// A loop iteration can be resumed in place if publishing its next round
// would immediately select the same script. Only Update can issue a permit,
// after draining the wait batch. Blocking the script revokes that permit.
type inlineLoop struct {
	owner    Thread
	frame    int64
	deadline time.Time
	rounds   uint32
}

func (p *Scheduler) permitLoopLocked(s *updateState) {
	p.inlineLoop.owner = nil
	if len(p.pendingExecution) != 1 || p.selectedThread == nil || p.roundJobs.len() != 0 || p.perfDebug.Load() {
		return
	}
	p.inlineLoop = inlineLoop{owner: p.selectedThread, frame: s.frame, deadline: s.workDeadline}
}

func (p *Scheduler) revokeLoopLocked() { p.inlineLoop.owner = nil }

func (p *Scheduler) resumeLoop(me Thread) bool {
	p.requireCurrent(me)
	p.requireCanWait()
	// First admission has completion waiters. Publish it normally.
	if !me.firstSlice.completed.Load() {
		return false
	}
	p.schedulerMu.Lock()
	permit := p.inlineLoop
	ok := permit.owner == me && p.selectedThread == me && len(p.pendingExecution) == 1 &&
		!p.waitBatch.active && p.currentJobs.len() == 0 && len(p.mainCalls) == 0 &&
		!me.stopAtNextYield.Load() && !me.canceled() && permit.frame == clock.Frame() &&
		p.redrawFrame.Load() != permit.frame && time.Until(permit.deadline) > 0
	var gosched bool
	if ok {
		p.inlineLoop.rounds++
		gosched = p.inlineLoop.rounds&15 == 0
		p.scriptRound.Add(1)
	}
	p.schedulerMu.Unlock()
	if ok {
		if gosched {
			// Workers and cancellation still get a chance to run on single-threaded WebAssembly.
			runtime.Gosched()
		}
		if me.stopped.Load() {
			panic(ErrAbortThread)
		}
	}
	return ok
}
