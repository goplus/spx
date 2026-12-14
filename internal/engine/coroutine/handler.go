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

import "sync"

// HandlerPolicy determines how a registration handles an overlapping invocation.
type HandlerPolicy uint8

const (
	// RestartExisting cancels the prior invocation when a new one is registered.
	RestartExisting HandlerPolicy = iota
	// IgnoreWhileRunning cancels new invocations until the current one finishes.
	IgnoreWhileRunning
)

// HandlerState owns execution admission for a single registration.
// It must not be copied after its first use.
type HandlerState struct {
	mu sync.Mutex
	// active is the current registered invocation, including after its
	// handler starts. mu protects it through replacement and cleanup.
	active Thread
	policy HandlerPolicy
}

// NewHandlerState creates unstarted execution state for a handler policy.
func NewHandlerState(policy HandlerPolicy) HandlerState {
	return HandlerState{policy: policy}
}

// RegisterInvocation admits or cancels an invocation and returns its cleanup.
// Cleanup from an older invocation cannot release a newer invocation's state.
func (p *HandlerState) RegisterInvocation(thread Thread) func() {
	return p.registerInvocation(thread, nil)
}

// RegisterInvocationWithHandoff applies RegisterInvocation and moves managed
// waiters before cancellation when shouldHandoffWaiters accepts the active
// invocation. Pass a fresh, unpublished thread from the same scheduler.
// The callback runs under HandlerState.mu. It must not block, yield, or
// reenter this state (including cleanup). A panic leaves active unchanged
// but cannot roll back the callback's own side effects.
func (p *HandlerState) RegisterInvocationWithHandoff(thread Thread, shouldHandoffWaiters func(previous Thread) bool) func() {
	return p.registerInvocation(thread, shouldHandoffWaiters)
}

// InvocationStarted releases callers inherited from an invocation that was
// replaced before it entered the handler body.
func (p *HandlerState) InvocationStarted(thread Thread) {
	if thread != nil {
		thread.manager.markInvocationStarted(thread)
	}
}

func (p *HandlerState) registerInvocation(thread Thread, shouldHandoffWaiters func(previous Thread) bool) func() {
	if !p.admitInvocation(thread, shouldHandoffWaiters) {
		if thread != nil {
			thread.Cancel()
		}
		return nil
	}
	return func() {
		p.mu.Lock()
		if p.active == thread {
			p.active = nil
		}
		p.mu.Unlock()
	}
}

// Keep the admission decision and retirement atomic, including when the
// callback unwinds. Rejected threads are canceled outside the lock.
func (p *HandlerState) admitInvocation(thread Thread, shouldHandoffWaiters func(Thread) bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	previous := p.active
	if p.policy == IgnoreWhileRunning && previous != nil && !previous.Stopped() {
		return false
	}
	if p.policy == RestartExisting && thread != nil {
		transferPreviousWaiters := shouldHandoffWaiters != nil && shouldHandoffWaiters(previous)
		if previous != nil && !previous.canceled() {
			thread.resumeOrder = previous.resumeOrder
			if transferPreviousWaiters {
				// Cancel can lead to finishThread releasing the old waiters.
				// Move them to the replacement before that can happen.
				thread.manager.handoffPendingWaiters(previous, thread)
			}
		}
	}
	// Retire the previous invocation before another registration can inherit
	// its position, keeping at most one live invocation at that position.
	if previous != nil && previous != thread {
		previous.Cancel()
	}
	p.active = thread
	return true
}
