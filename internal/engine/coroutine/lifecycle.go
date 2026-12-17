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
	sdebug "runtime/debug"

	"github.com/visualfc/gid"
)

// Task describes a coroutine's owner, invocation registration, and execution.
type Task struct {
	Owner any
	// RegisterInvocation runs synchronously after the thread is registered and
	// returns optional cleanup.
	// Cleanup runs once on thread exit, even if Run never starts.
	RegisterInvocation func(Thread) (cleanup func())
	Run                func(Thread)
}

type threadAdmission struct {
	epoch        uint64
	allowed      bool
	externalWait bool
}

// Create creates a coroutine without explicitly yielding execution to it.
func (p *Scheduler) Create(owner any, fn func(me Thread)) Thread {
	return p.createThread(p.captureAdmission(), Task{
		Owner: owner,
		Run:   fn,
	})
}

// LastThreadID returns the most recently allocated thread ID.
func (p *Scheduler) LastThreadID() int64 {
	return p.nextThreadID.Load()
}

func (p *Scheduler) createThread(admission threadAdmission, task Task) Thread {
	th := p.registerTask(admission, task)
	p.publishThreads([]Thread{th})
	return th
}

// registerTask admits a thread before its registration callback. Its body waits
// for publication; canceled work can unwind once registration returns.
func (p *Scheduler) registerTask(admission threadAdmission, task Task) Thread {
	th := p.newThread(task.Owner)
	th.externalWait = admission.externalWait
	p.admissionMu.RLock()
	if !admission.valid(p.admissionEpoch.Load()) {
		p.admissionMu.RUnlock()
		// The rejected thread has not been published, so it has no waiters to wake.
		th.Cancel()
		th.firstSlice.complete()
		th.finished.complete()
		return th
	}
	p.registerThread(th)
	if task.RegisterInvocation != nil {
		p.pendingSetups.Add(1)
	}
	p.admissionMu.RUnlock()

	var cleanup func()
	// Registered threads also need async cleanup if setup panics or calls Goexit.
	defer func() {
		if th.canceled() {
			// Update must observe executable cleanup before its goroutine starts.
			p.trackCleanup(th)
		}
		go p.runThread(th, task.Run, cleanup)
	}()
	if task.RegisterInvocation != nil {
		cleanup = p.runRegistration(th, task.RegisterInvocation)
	}
	return th
}

// runRegistration finishes an admitted setup even if it panics or calls Goexit.
func (p *Scheduler) runRegistration(th Thread, register func(Thread) func()) func() {
	id, previous := p.enterCallback(callbackNoDrain)
	defer p.leaveCallback(id, previous)
	setupReturned := false
	defer func() {
		if !setupReturned {
			th.Cancel()
		}
		p.finishSetup()
	}()
	cleanup := register(th)
	setupReturned = true
	return cleanup
}

// publishThreads publishes each newly registered thread once, as a batch.
func (p *Scheduler) publishThreads(threads []Thread) {
	p.schedulerMu.Lock()
	for _, th := range threads {
		th.published = true
		p.markPendingLocked(th)
	}
	p.scheduleLocked()
	p.schedulerCond.Signal()
	p.schedulerMu.Unlock()
}

func (p *Scheduler) runThread(th Thread, fn func(Thread), cleanup func()) {
	gid := gid.Get()
	p.goroutineThreads.Store(gid, th)
	p.acquire(th)
	defer func() {
		p.finishThread(th, gid, recover())
	}()
	if cleanup != nil {
		// Keep cleanup a callback so it cannot recover the script's panic.
		defer func() {
			cleanup()
		}()
	}

	th.checkStopped()
	fn(th)
}

func (p *Scheduler) finishThread(th Thread, gid uint64, recovered any) {
	p.schedulerMu.Lock()
	// Both waiter groups participate in the same scheduler selection.
	p.markWaitersPendingLocked(th.firstSlice.complete())
	// Publish context cancellation before any caller observes thread completion.
	th.cancelFunc()
	p.markWaitersPendingLocked(th.finished.complete())
	th.removeReadyLocked()
	delete(p.pendingExecution, th)
	delete(p.waitBatch.runnable.pendingExecution, th)
	p.releaseLocked(th)
	p.schedulerCond.Signal()
	p.schedulerMu.Unlock()
	p.current.Store(nil)
	// Draining also waits for the panic handler below.
	defer p.unregisterThread(th)
	p.runMu.Unlock()
	p.goroutineThreads.Delete(gid)
	p.handleThreadPanic(th, recovered)
}

func (p *Scheduler) handleThreadPanic(th Thread, recovered any) {
	if recovered == nil || recovered == ErrAbortThread || recovered == ErrStopThisScript {
		return
	}
	if p.onPanic != nil {
		id, previous := p.enterCallback(callbackNoDrain)
		defer p.leaveCallback(id, previous)
		p.onPanic(PanicReport{
			Value: recovered,
			Name:  th.name,
			Stack: string(sdebug.Stack()),
		})
		return
	}
	panic(recovered)
}

func (p *Scheduler) captureAdmission() threadAdmission {
	return p.captureAdmissionFor(BatchAsync)
}

func (p *Scheduler) captureAdmissionFor(mode BatchMode) threadAdmission {
	epoch := p.admissionEpoch.Load()
	caller := p.Caller()
	return threadAdmission{
		epoch:        epoch,
		allowed:      epoch&1 == 0 && !caller.canceled(),
		externalWait: mode == BatchWaitDone && (caller == nil || caller.externalWait),
	}
}

func (p *Scheduler) finishSetup() {
	p.admissionMu.Lock()
	if p.pendingSetups.Add(-1) == 0 && !p.stopping {
		p.openAdmissionLocked()
	}
	p.admissionMu.Unlock()
}

func (p *Scheduler) closeAdmissionLocked() {
	if !p.admissionClosed() {
		p.admissionEpoch.Add(1)
	}
}

func (p *Scheduler) openAdmissionLocked() {
	if p.admissionClosed() {
		p.admissionEpoch.Add(1)
	}
}

func (p *Scheduler) admissionClosed() bool {
	return p.admissionEpoch.Load()&1 != 0
}

func (p *Scheduler) registerThread(th Thread) {
	p.threadsMu.Lock()
	p.allThreads[th] = struct{}{}
	p.threadsMu.Unlock()
}

func (p *Scheduler) unregisterThread(th Thread) {
	p.threadsMu.Lock()
	delete(p.allThreads, th)
	p.notifyDrainLocked()
	p.threadsMu.Unlock()
}

func (p *Scheduler) snapshotThreads() []Thread {
	p.threadsMu.Lock()
	threads := make([]Thread, 0, len(p.allThreads))
	for th := range p.allThreads {
		threads = append(threads, th)
	}
	p.threadsMu.Unlock()
	return threads
}

func (p *Scheduler) notifyDrainLocked() {
	if p.drainDone != nil && !p.hasPendingWorkLocked() {
		close(p.drainDone)
		p.drainDone = nil
	}
}

func (a threadAdmission) valid(epoch uint64) bool {
	return a.allowed && a.epoch == epoch
}
