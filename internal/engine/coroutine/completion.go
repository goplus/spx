package coroutine

import "sync"

// completion owns a one-shot signal and its managed waiters.
// It must be initialized with newCompletion and not copied after first use.
type completion struct {
	done    chan struct{}
	mu      sync.Mutex
	closed  bool
	threads map[Thread]struct{}
}

func newCompletion() completion {
	return completion{done: make(chan struct{})}
}

func (p *completion) add(thread Thread) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	if p.threads == nil {
		p.threads = make(map[Thread]struct{})
	}
	p.threads[thread] = struct{}{}
	return true
}

func (p *completion) remove(thread Thread) {
	p.mu.Lock()
	delete(p.threads, thread)
	if len(p.threads) == 0 {
		p.threads = nil
	}
	p.mu.Unlock()
}

// complete publishes completion once and transfers the waiters to the caller,
// which must wake them outside the lock.
func (p *completion) complete() map[Thread]struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	close(p.done)
	waiters := p.threads
	p.threads = nil
	return waiters
}

// Completed waits return immediately. Other callers block; managed callers
// publish blocking and registration under schedulerMu, then completion.mu.
func (p *Scheduler) waitOn(me Thread, signal *completion) {
	select {
	case <-signal.done:
		return
	default:
	}
	p.requireCanWait()
	if me == nil {
		<-signal.done
		return
	}
	p.schedulerMu.Lock()
	registered := signal.add(me)
	if registered {
		me.waitSignal = signal
		p.blockThreadLocked(me)
	}
	p.schedulerCond.Signal()
	p.schedulerMu.Unlock()

	if registered {
		// A restart may move the registration while yield is suspended.
		// Unregister from its latest signal even if cancellation panics.
		defer func() {
			p.schedulerMu.Lock()
			me.waitSignal.remove(me)
			me.waitSignal = nil
			p.schedulerMu.Unlock()
		}()
		p.yield(me)
	}
}

func (p *Scheduler) wakeWaiters(waiters map[Thread]struct{}) {
	p.schedulerMu.Lock()
	p.markWaitersPendingLocked(waiters)
	p.scheduleLocked()
	p.schedulerCond.Signal()
	p.schedulerMu.Unlock()
}

// handoffPendingWaiters keeps managed completion callers behind a replacement
// until it enters the handler body or exits. Transfer both direct waiters on
// previous.finished and waiters inherited by previous from an earlier restart
// so neither group can resume while the latest replacement is still waiting
// to enter user code. schedulerMu guards the signal pointers, and each
// completion's mu guards its waiter set.
func (p *Scheduler) handoffPendingWaiters(previous, replacement Thread) {
	if previous == nil || replacement == nil || previous == replacement ||
		previous.manager != p || replacement.manager != p {
		return
	}

	p.schedulerMu.Lock()
	defer p.schedulerMu.Unlock()

	// A canceled replacement can still release waiters in finishThread.
	// Once finished, it can never complete a newly installed signal.
	select {
	case <-replacement.finished.done:
		return
	default:
	}

	previousStartSignal := previous.invocationStartOrExit
	waiterCount := 0
	if previousStartSignal != nil {
		previousStartSignal.mu.Lock()
		waiterCount = len(previousStartSignal.threads)
	}
	previous.finished.mu.Lock()
	defer func() {
		previous.finished.mu.Unlock()
		if previousStartSignal != nil {
			previousStartSignal.mu.Unlock()
		}
	}()
	waiterCount += len(previous.finished.threads)
	if waiterCount == 0 {
		return
	}

	if replacement.invocationStartOrExit == nil {
		signal := newCompletion()
		replacement.invocationStartOrExit = &signal
	}
	replacementStartSignal := replacement.invocationStartOrExit
	replacementStartSignal.mu.Lock()
	defer replacementStartSignal.mu.Unlock()
	if replacementStartSignal.closed {
		return
	}
	if replacementStartSignal.threads == nil {
		replacementStartSignal.threads = make(map[Thread]struct{}, waiterCount)
	}
	if previousStartSignal != nil {
		for waiter := range previousStartSignal.threads {
			replacementStartSignal.threads[waiter] = struct{}{}
			waiter.waitSignal = replacementStartSignal
		}
		previousStartSignal.threads = nil
	}
	for waiter := range previous.finished.threads {
		replacementStartSignal.threads[waiter] = struct{}{}
		waiter.waitSignal = replacementStartSignal
	}
	previous.finished.threads = nil
}

func (p *Scheduler) markInvocationStarted(thread Thread) {
	if thread == nil || thread.manager != p {
		return
	}
	p.schedulerMu.Lock()
	p.completeInvocationStartOrExitLocked(thread)
	p.scheduleLocked()
	p.schedulerCond.Signal()
	p.schedulerMu.Unlock()
}

func (p *Scheduler) completeInvocationStartOrExitLocked(thread Thread) {
	if thread.invocationStartOrExit == nil {
		return
	}
	p.markWaitersPendingLocked(thread.invocationStartOrExit.complete())
	thread.invocationStartOrExit = nil
}
