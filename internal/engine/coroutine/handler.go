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
	mu     sync.Mutex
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

// RegisterInvocationWithHandoff applies RegisterInvocation and, when handoff
// accepts the active invocation, moves its managed completion waiters to the
// replacement before cancellation.
func (p *HandlerState) RegisterInvocationWithHandoff(thread Thread, handoff func(previous Thread) bool) func() {
	return p.registerInvocation(thread, handoff)
}

// InvocationStarted releases callers inherited from an invocation that was
// replaced before it entered the handler body.
func (p *HandlerState) InvocationStarted(thread Thread) {
	if thread != nil {
		thread.manager.markInvocationStarted(thread)
	}
}

func (p *HandlerState) registerInvocation(thread Thread, handoff func(previous Thread) bool) func() {
	p.mu.Lock()
	previous := p.active
	if p.policy == IgnoreWhileRunning && previous != nil && !previous.Stopped() {
		p.mu.Unlock()
		if thread != nil {
			thread.Cancel()
		}
		return nil
	}
	if p.policy == RestartExisting && thread != nil {
		handoffPrevious := handoff != nil && handoff(previous)
		if previous != nil && !previous.canceled() {
			thread.resumeOrder = previous.resumeOrder
			if handoffPrevious {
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
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		if p.active == thread {
			p.active = nil
		}
		p.mu.Unlock()
	}
}
