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
		p.blockThreadLocked(me)
	}
	p.schedulerCond.Signal()
	p.schedulerMu.Unlock()

	if registered {
		// Cancellation unregisters even when yield panics.
		defer signal.remove(me)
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
// until it enters the handler body. Repeated pending replacements carry both
// the original completion waiters and waiters inherited by an earlier restart.
func (p *Scheduler) handoffPendingWaiters(previous, replacement Thread) {
	if previous == nil || replacement == nil || previous.manager != p || replacement.manager != p {
		return
	}

	p.schedulerMu.Lock()
	defer p.schedulerMu.Unlock()

	previousStarted := previous.invocationStarted
	if previousStarted != nil {
		previousStarted.mu.Lock()
	}
	previous.finished.mu.Lock()
	if replacement.invocationStarted == nil {
		started := newCompletion()
		replacement.invocationStarted = &started
	}
	replacementStarted := replacement.invocationStarted
	replacementStarted.mu.Lock()
	if replacementStarted.closed {
		replacementStarted.mu.Unlock()
		previous.finished.mu.Unlock()
		if previousStarted != nil {
			previousStarted.mu.Unlock()
		}
		return
	}
	previousStartedWaiters := 0
	if previousStarted != nil {
		previousStartedWaiters = len(previousStarted.threads)
	}
	if replacementStarted.threads == nil &&
		(previousStartedWaiters != 0 || len(previous.finished.threads) != 0) {
		replacementStarted.threads = make(map[Thread]struct{})
	}
	if previousStarted != nil {
		for waiter := range previousStarted.threads {
			replacementStarted.threads[waiter] = struct{}{}
		}
		previousStarted.threads = nil
	}
	for waiter := range previous.finished.threads {
		replacementStarted.threads[waiter] = struct{}{}
	}
	previous.finished.threads = nil
	replacementStarted.mu.Unlock()
	previous.finished.mu.Unlock()
	if previousStarted != nil {
		previousStarted.mu.Unlock()
	}
}

func (p *Scheduler) markInvocationStarted(thread Thread) {
	if thread == nil || thread.manager != p {
		return
	}
	p.schedulerMu.Lock()
	p.completeInvocationStartedLocked(thread)
	p.scheduleLocked()
	p.schedulerCond.Signal()
	p.schedulerMu.Unlock()
}

func (p *Scheduler) completeInvocationStartedLocked(thread Thread) {
	if thread.invocationStarted == nil {
		return
	}
	p.markWaitersPendingLocked(thread.invocationStarted.complete())
	thread.invocationStarted = nil
}
