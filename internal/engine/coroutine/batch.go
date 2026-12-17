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

// BatchMode controls how long StartBatch waits.
type BatchMode uint8

const (
	_ BatchMode = iota
	BatchAsync
	BatchWaitFirstSlice
	BatchWaitDone
)

// Batch contains the threads started together in script order.
type Batch []Thread

// FirstSlicesDone reports whether every thread has yielded or finished at least once.
func (threads Batch) FirstSlicesDone() bool {
	for _, thread := range threads {
		select {
		case <-thread.firstSlice.done:
		default:
			return false
		}
	}
	return true
}

// StartBatch registers all tasks before publishing them in script order.
// BatchWaitFirstSlice requires a managed caller for non-empty batches.
// BatchWaitDone waits for completion; managed callers resume in script order.
// RegisterInvocation may cancel work but must not wait for its task.
func (p *Scheduler) StartBatch(tasks []Task, mode BatchMode) Batch {
	if mode != BatchAsync && mode != BatchWaitFirstSlice && mode != BatchWaitDone {
		panic("coroutine: invalid batch mode")
	}
	if len(tasks) == 0 {
		return nil
	}
	if mode == BatchWaitFirstSlice && p.Caller() == nil {
		panic("coroutine: FirstSlice requires a managed caller")
	}
	if mode != BatchAsync {
		p.requireCanWait()
	}

	threads := p.registerBatch(tasks, mode)
	p.publishThreads(threads)
	switch mode {
	case BatchWaitFirstSlice:
		for _, thread := range threads {
			p.JoinFirstSlice(thread)
		}
	case BatchWaitDone:
		p.JoinAll(threads)
	}
	return threads
}

func (p *Scheduler) registerBatch(tasks []Task, mode BatchMode) []Thread {
	threads := make([]Thread, len(tasks))
	registered := false
	defer func() {
		if !registered {
			for _, thread := range threads {
				p.Stop(thread)
			}
		}
	}()
	admission := p.captureAdmissionFor(mode)
	for i, task := range tasks {
		threads[i] = p.registerTask(admission, task)
	}
	registered = true
	return threads
}
