package coroutine

import (
	"runtime"
	"time"

	"github.com/goplus/spx/v4/internal/core/clock"
)

// A loop iteration can be resumed in place if publishing its next round
// would immediately select the same script. Only Update grants a permit, to
// a script from the published wait batch. Enqueuing that wait already
// completed its first slice under schedulerMu.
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
	p.schedulerMu.Lock()
	permit := &p.inlineLoop
	if permit.owner != me || len(p.pendingExecution) != 1 || p.currentJobs.len() != 0 || len(p.mainCalls) != 0 ||
		me.stopAtNextYield.Load() || me.Stopped() || permit.frame != clock.Frame() ||
		p.redrawFrame.Load() == permit.frame || time.Until(permit.deadline) <= 0 {
		p.schedulerMu.Unlock()
		return false
	}
	permit.rounds++
	gosched := permit.rounds%16 == 0
	p.scriptRound.Add(1)
	p.schedulerMu.Unlock()

	if gosched {
		// Give workers a chance to run on single-threaded WebAssembly.
		runtime.Gosched()
	}
	me.checkStopped()
	return true
}
