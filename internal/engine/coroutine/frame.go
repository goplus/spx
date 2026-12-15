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
	"time"

	"github.com/goplus/spx/v4/internal/core/clock"
)

// Scratch budgets 75% of the default stepping interval for script rounds.
const loopWorkBudget = time.Second * 3 / (4 * clock.DefaultFPS)

// Allow compute-then-redraw loops to expand up to two base budgets so a single
// simulation+render cycle finishes in one engine frame instead of alternating
// a clipped non-drawing frame with a short drawing frame.
const maxAdaptiveLoopBudget = 2 * loopWorkBudget

// ScriptRound counts additional script rounds within engine frames.
// Pair it with the frame number to identify a scheduling round.
func (p *Scheduler) ScriptRound() uint64 {
	return p.scriptRound.Load()
}

// WaitNextFrame suspends the current coroutine until the next frame.
func (p *Scheduler) WaitNextFrame() {
	p.WaitNextFrameFor(p.Caller())
}

// WaitNextFrameFor suspends me until the next frame.
func (p *Scheduler) WaitNextFrameFor(me Thread) {
	p.yieldAtFrame(me, waitFrame)
}

// YieldLoopFor yields until the next eligible script round.
func (p *Scheduler) YieldLoopFor(me Thread) {
	if !p.resumeLoop(me) {
		p.yieldAtFrame(me, waitLoop)
	}
}

// YieldToNextRoundFor waits for the next frame or a round admitted by a loop continuation.
func (p *Scheduler) YieldToNextRoundFor(me Thread) {
	p.yieldAtFrame(me, waitNextRound)
}

// RequestRedraw ends additional script rounds after the current round finishes.
func (p *Scheduler) RequestRedraw() {
	p.redrawFrame.Store(clock.Frame())
}

func (p *Scheduler) yieldAtFrame(me Thread, kind waitKind) {
	p.enqueueAndYield(&waitJob{thread: me, kind: kind, frame: clock.Frame()})
}

// Admit a new round only after all runnable scripts have yielded.
func (p *Scheduler) queueNextRound(state *updateState) bool {
	if p.redrawFrame.Load() == state.frame ||
		!time.Now().Before(state.workDeadline) || !p.hasLoopContinuation() {
		return false
	}
	// A script round does not advance the frame clock.
	p.scriptRound.Add(1)
	for job := p.roundJobs.head; job != nil; job = job.next {
		job.kind = waitYield
	}
	p.schedulerMu.Lock()
	p.currentJobs.appendFrom(&p.roundJobs)
	p.schedulerMu.Unlock()
	return true
}

func (p *Scheduler) hasLoopContinuation() bool {
	for job := p.roundJobs.head; job != nil; job = job.next {
		if job.kind == waitLoop && !job.thread.canceled() {
			return true
		}
	}
	return false
}
