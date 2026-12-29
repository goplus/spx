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
	"github.com/goplus/spbase/mathf"
	spxlog "github.com/goplus/spx/v4/internal/base/log"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/ui"
)

const noBubbleTimeout Seconds = -1

func (p *SpriteImpl) Ask(question any) {
	if isDebugInstrEnabled() {
		spxlog.Debug("Ask: sprite=%s, msg=%v", p.name, question)
	}
	p.g.ask(p, question)
}

// XGo optional parameters default to zero, so only explicit overloads treat zero as a duration.
func (p *SpriteImpl) Say__0(word any) {
	p.Say__1(word, noBubbleTimeout)
}

func (p *SpriteImpl) Say__1(word any, seconds Seconds) {
	if isDebugInstrEnabled() {
		spxlog.Debug("Say: sprite=%s, msg=%v, secs=%v",
			p.name, word, seconds)
	}
	token := p.sayOrThink(word, ui.StyleSay)
	if seconds >= 0 {
		p.waitAndExpireText(seconds, token)
	}
}

func (p *SpriteImpl) SayWith(word any, __xgo_optional_seconds Seconds) {
	p.Say__1(word, optionalBubbleDuration(__xgo_optional_seconds))
}

func (p *SpriteImpl) Think__0(word any) {
	p.Think__1(word, noBubbleTimeout)
}

func (p *SpriteImpl) Think__1(word any, seconds Seconds) {
	if isDebugInstrEnabled() {
		spxlog.Debug("Think: sprite=%s, msg=%v, secs=%v", p.name, word, seconds)
	}
	token := p.sayOrThink(word, ui.StyleThink)
	if seconds >= 0 {
		p.waitAndExpireText(seconds, token)
	}
}

func (p *SpriteImpl) ThinkWith(word any, __xgo_optional_seconds Seconds) {
	p.Think__1(word, optionalBubbleDuration(__xgo_optional_seconds))
}

func (p *SpriteImpl) Quote__0(message string) {
	p.Quote__1(message, noBubbleTimeout)
}

func (p *SpriteImpl) Quote__1(message string, secs Seconds) {
	if message == "" {
		p.stopQuoteBubble()
		return
	}
	p.Quote__3(message, "", secs)
}

func (p *SpriteImpl) Quote__2(message, description string) {
	p.Quote__3(message, description, noBubbleTimeout)
}

func (p *SpriteImpl) Quote__3(message, description string, secs Seconds) {
	if isDebugInstrEnabled() {
		spxlog.Debug("Quote: sprite=%s, message=%s, description=%s, secs=%v", p.name, message, description, secs)
	}
	token := p.bubble().upsertQuote(message, description)
	if secs >= 0 {
		p.waitAndExpireQuote(secs, token)
	}
}

func (p *SpriteImpl) QuoteMsg(message string, __xgo_optional_secs Seconds) {
	p.Quote__1(message, optionalBubbleDuration(__xgo_optional_secs))
}

func (p *SpriteImpl) QuoteMsgEx(message, description string, __xgo_optional_secs Seconds) {
	p.Quote__3(message, description, optionalBubbleDuration(__xgo_optional_secs))
}

func (p *SpriteImpl) sayOrThink(msg any, style int) bubbleToken {
	msgStr := dialogText(msg)
	if msgStr == "" {
		p.stopTextBubble()
		return bubbleToken{}
	}

	bubble := p.bubble()
	return bubble.upsertText(msgStr, style)
}

func (p *SpriteImpl) waitAndExpireText(secs float64, token bubbleToken) {
	engine.Wait(secs)
	bubble := p.components.bubble
	if bubble != nil {
		// Expire only the generation displayed by this call.
		bubble.expireText(token)
	}
}

func (p *SpriteImpl) stopTextBubble() {
	bubble := p.components.bubble
	if bubble != nil {
		bubble.stopText()
	}
}

func (p *SpriteImpl) waitAndExpireQuote(secs float64, token bubbleToken) {
	engine.Wait(secs)
	bubble := p.components.bubble
	if bubble != nil {
		bubble.expireQuote(token)
	}
}

func (p *SpriteImpl) stopQuoteBubble() {
	bubble := p.components.bubble
	if bubble != nil {
		bubble.stopQuote()
	}
}

func (p *SpriteImpl) newBubbleBase() bubbleBase {
	return bubbleBase{sprite: p, isDirty: true}
}

// speechOffsets uses the original bubble geometry with the body at (0,0).
// Rotation, flips, pivot and size are already included. Godot adds the live
// body position to both SPX points, including motion driven by physics.
func (p *SpriteImpl) speechOffsets() (center, anchor mathf.Vec2) {
	if !p.hasCostume() {
		return
	}
	_, height := p.adjustPositionAndGetDimensions(&center.X, &center.Y)
	anchor = center
	anchor.Y += height / 2
	return
}

func (p *SpriteImpl) bubbleBounds() *mathf.Rect2 {
	if !p.hasCostume() {
		return nil
	}

	x, y := p.getXY()
	w, h := p.adjustPositionAndGetDimensions(&x, &y)

	return &mathf.Rect2{
		Position: mathf.Vec2{X: x - w*0.5, Y: y - h*0.5},
		Size:     mathf.Vec2{X: w, Y: h},
	}
}

// XGo supplies zero for an omitted optional duration.
func optionalBubbleDuration(seconds Seconds) Seconds {
	if seconds == 0 {
		return noBubbleTimeout
	}
	return seconds
}
