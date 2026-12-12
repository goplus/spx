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

package spx

import (
	"slices"

	spxlog "github.com/goplus/spx/v4/internal/base/log"
	coreevent "github.com/goplus/spx/v4/internal/core/event"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
)

func (p *SpriteImpl) OnCloned__0(onCloned func()) {
	p.OnCloned__1(coreevent.Ignore1[any](onCloned))
}

func (p *SpriteImpl) OnCloned__1(onCloned func(data any)) {
	p.spriteState.hasOnCloned = true
	p.register(coreevent.BucketCloned, onCloned)
}

func (p *SpriteImpl) OnTouchStart__0(name SpriteName, onTouchStart func()) {
	p.OnTouchStart__1(name, coreevent.Ignore1[Sprite](onTouchStart))
}

func (p *SpriteImpl) OnTouchStart__1(name SpriteName, onTouchStart func(Sprite)) {
	p.OnTouchStart__3([]SpriteName{name}, onTouchStart)
}

func (p *SpriteImpl) OnTouchStart__2(names []SpriteName, onTouchStart func()) {
	p.OnTouchStart__3(names, coreevent.Ignore1[Sprite](onTouchStart))
}

func (p *SpriteImpl) OnTouchStart__3(names []SpriteName, onTouchStart func(Sprite)) {
	names = slices.Clone(names)
	p.physics().addTouchTargets(names...)
	p.addTouchStartHandler(onTouchStart, func(data any) bool {
		return slices.Contains(names, data.(*SpriteImpl).name)
	})
}

func (p *SpriteImpl) doWhenCloned(data any) {
	if !p.spriteState.hasOnCloned {
		p.finishCloneInitialization()
		return
	}
	var batch coroutine.Batch
	// Rendering can inspect the handler batch once registration is complete.
	defer p.proxyPublication.pendingBatch.Store(&batch)
	p.dispatchTarget(coreevent.BucketCloned, p, scriptEventDispatch{
		mode:      coroutine.BatchAsync,
		batch:     &batch,
		matchData: p,
		run: func(_ coroutine.Thread, ev *eventSink) {
			if isDebugEventEnabled() {
				spxlog.Debug("OnCloned: %s", p.name)
			}
			ev.Handler.(func(any))(data)
		},
	})
}

func (p *SpriteImpl) doWhenTouchStart(obj *SpriteImpl) {
	if !p.spriteState.hasOnTouchStart || obj == nil || obj.sprite == nil {
		return
	}
	p.dispatchTarget(coreevent.BucketTouchStart, p, scriptEventDispatch{
		mode:      coroutine.BatchAsync,
		matchData: obj,
		run: func(_ coroutine.Thread, ev *eventSink) {
			if isDebugEventEnabled() {
				spxlog.Debug("OnTouchStart: %s, %s", p.name, obj.name)
			}
			ev.Handler.(func(Sprite))(obj.sprite)
		},
	})
}

func (p *SpriteImpl) addTouchStartHandler(onTouchStart func(Sprite), cond ...func(any) bool) {
	p.spriteState.hasOnTouchStart = true
	p.register(coreevent.BucketTouchStart, onTouchStart, cond...)
}
