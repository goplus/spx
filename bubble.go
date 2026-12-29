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
	"fmt"
	"sync"

	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/base"
	"github.com/goplus/spx/v4/internal/core/clock"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/ui"
)

type bubbleComponent struct {
	sprite *SpriteImpl
	mu     sync.Mutex

	textObj  *textBubble  // Text bubble object (Say/Think).
	quoteObj *quoteBubble // Quote bubble object.
}

type bubbleShape interface {
	destroyPanel()
	onUpdate()
	flushPendingRemoval(int64)
}

// bubbleBase provides common functionality for all bubble types.
type bubbleBase struct {
	sprite  *SpriteImpl
	isDirty bool

	// Removal state is protected by the owning bubbleComponent.mu.
	timedRemovalPending bool
	timedRemovalFrame   int64
	generation          uint64
}

// bubbleToken limits timed removal to one displayed generation.
type bubbleToken struct {
	bubble     *bubbleBase
	generation uint64
}

type textBubble struct {
	bubbleBase     // Embedded common bubble functionality
	msg            string
	style          int // styleSay, styleThink
	speechSequence int64
	panel          *ui.UiSay

	speaker                    engine.Object
	observedSpriteVersion      uint64
	centerOffset, anchorOffset mathf.Vec2
	offsetsPending             bool
}

type quoteBubble struct {
	camera                *cameraImpl
	observedSpriteVersion uint64
	observedCameraVersion uint64
	bubbleBase            // Embedded common bubble functionality
	message               string
	description           string
	panel                 *ui.UiQuote
}

// bubbleVisuals tracks the bubble shapes rendered at the end of each frame.
type bubbleVisuals struct {
	bubbles []bubbleShape
}

func (b *bubbleComponent) onDestroy() {
	b.stopAll()
}

func (b *bubbleComponent) upsertText(msg string, style int) bubbleToken {
	b.sprite.requestRedrawIfVisible()
	speechSequence := b.sprite.g.sayBubbleSequence.Add(1)
	b.mu.Lock()
	textObj := b.textObj
	created := textObj == nil
	if created {
		textObj = &textBubble{
			bubbleBase:     b.sprite.newBubbleBase(),
			msg:            msg,
			style:          style,
			speechSequence: speechSequence,
			panel:          ui.NewUiSay(),
		}
		b.textObj = textObj
	} else {
		textObj.msg = msg
		textObj.style = style
		textObj.speechSequence = speechSequence
		textObj.markDirty()
	}
	token := textObj.renew()
	b.mu.Unlock()

	if created {
		b.sprite.g.scene.add(textObj)
		return token
	}
	b.sprite.g.scene.activateShape(textObj)
	return token
}

func (b *bubbleComponent) upsertQuote(message, description string) bubbleToken {
	b.sprite.requestRedrawIfVisible()
	b.mu.Lock()
	quoteObj := b.quoteObj
	created := quoteObj == nil
	if created {
		quoteObj = &quoteBubble{
			camera:      b.sprite.g.camera,
			bubbleBase:  b.sprite.newBubbleBase(),
			message:     message,
			description: description,
			panel:       ui.NewUiQuote(),
		}
		b.quoteObj = quoteObj
	} else {
		quoteObj.message = message
		quoteObj.description = description
		quoteObj.markDirty()
	}
	token := quoteObj.renew()
	b.mu.Unlock()

	if created {
		b.sprite.g.scene.add(quoteObj)
		return token
	}
	b.sprite.g.scene.activateShape(quoteObj)
	return token
}

func (b *bubbleComponent) stopText() {
	b.stopTextIf(bubbleToken{})
}

// A zero token stops any text; an Ask only retires its own displayed generation.
func (b *bubbleComponent) stopTextIf(token bubbleToken) {
	b.mu.Lock()
	textObj := b.textObj
	if textObj == nil || (token.bubble != nil && !textObj.matches(token)) {
		b.mu.Unlock()
		return
	}
	b.textObj = nil
	textObj.timedRemovalPending = false
	b.mu.Unlock()
	b.stopBubble(textObj)
}

// expireText defers removal so the next frame can renew the bubble.
func (b *bubbleComponent) expireText(token bubbleToken) {
	b.mu.Lock()
	if b.textObj == nil || !b.textObj.scheduleRemoval(token, clock.Frame()) {
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()

	engine.RequestRedraw()
}

// flushPendingTextRemoval commits expirations after their grace frame.
func (b *bubbleComponent) flushPendingTextRemoval(textObj *textBubble, frame int64) {
	b.mu.Lock()
	if b.textObj != textObj || !textObj.removalDue(frame) {
		b.mu.Unlock()
		return
	}
	b.textObj = nil
	textObj.timedRemovalPending = false
	b.mu.Unlock()

	b.stopBubble(textObj)
}

// expireQuote defers removal so the next frame can renew the bubble.
func (b *bubbleComponent) expireQuote(token bubbleToken) {
	b.mu.Lock()
	if b.quoteObj == nil || !b.quoteObj.scheduleRemoval(token, clock.Frame()) {
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()

	engine.RequestRedraw()
}

// flushPendingQuoteRemoval commits expirations after their grace frame.
func (b *bubbleComponent) flushPendingQuoteRemoval(quoteObj *quoteBubble, frame int64) {
	b.mu.Lock()
	if b.quoteObj != quoteObj || !quoteObj.removalDue(frame) {
		b.mu.Unlock()
		return
	}
	b.quoteObj = nil
	quoteObj.timedRemovalPending = false
	b.mu.Unlock()

	b.stopBubble(quoteObj)
}

func (b *bubbleComponent) stopQuote() {
	b.mu.Lock()
	quoteObj := b.quoteObj
	b.quoteObj = nil
	if quoteObj != nil {
		quoteObj.timedRemovalPending = false
	}
	b.mu.Unlock()
	if quoteObj == nil {
		return
	}
	b.stopBubble(quoteObj)
}

func (b *bubbleComponent) stopAll() {
	b.stopText()
	b.stopQuote()
}

func (b *bubbleComponent) stopBubble(obj bubbleShape) {
	engine.RequestRedraw()
	obj.destroyPanel()
	b.sprite.g.scene.removeShape(obj)
}

// renew supersedes older timed removals, even when the content is unchanged.
func (b *bubbleBase) renew() bubbleToken {
	b.generation++
	if b.generation == 0 {
		// Zero represents an invalid token.
		b.generation++
	}
	b.timedRemovalPending = false
	return bubbleToken{bubble: b, generation: b.generation}
}

func (b *bubbleBase) matches(token bubbleToken) bool {
	return token.bubble == b && token.generation == b.generation
}

// scheduleRemoval validates the token against the component's current bubble.
func (b *bubbleBase) scheduleRemoval(token bubbleToken, frame int64) bool {
	if !b.matches(token) {
		return false
	}
	b.timedRemovalPending = true
	b.timedRemovalFrame = frame
	return true
}

func (b *bubbleBase) removalDue(frame int64) bool {
	return b.timedRemovalPending && b.timedRemovalFrame < frame
}

// needsUpdate checks if the bubble needs to be refreshed.
func (b *quoteBubble) needsUpdate() bool {
	if !b.sprite.Visible() {
		return false
	}
	return b.isDirty ||
		b.observedSpriteVersion != b.sprite.spriteState.visualVersion ||
		b.observedCameraVersion != b.camera.dirtyVersion
}

// getBounds returns the sprite's bounds information.
func (b *quoteBubble) getBounds() (center, size mathf.Vec2) {
	bound := b.sprite.bubbleBounds()
	center = bound.Center()
	size = bound.Size
	return
}

func (b *quoteBubble) markClean() {
	b.observedSpriteVersion = b.sprite.spriteState.visualVersion
	b.observedCameraVersion = b.camera.dirtyVersion
	b.isDirty = false
}

func (b *bubbleBase) markDirty() {
	b.isDirty = true
}

func (p *textBubble) destroyPanel() {
	panel := p.panel
	p.panel = nil
	if panel != nil {
		panel.Destroy()
	}
}

func (p *textBubble) flushPendingRemoval(frame int64) {
	p.sprite.bubble().flushPendingTextRemoval(p, frame)
}

// Collect after costume/trigger preparation and before the single transform
// batch is sent. Pure translations change neither world-axis offset.
func (p *textBubble) collectSpeechOffsets(buffer *engine.SpriteSyncBuffer) {
	sprite := p.sprite
	if p.panel == nil || !sprite.Visible() || sprite.runtimeState.proxy == nil {
		return
	}
	id := sprite.proxyID()
	if p.speaker != id || p.observedSpriteVersion != sprite.spriteState.visualVersion {
		center, anchor := sprite.speechOffsets()
		p.offsetsPending = p.offsetsPending || p.speaker != id || center != p.centerOffset || anchor != p.anchorOffset
		p.centerOffset, p.anchorOffset = center, anchor
		p.observedSpriteVersion = sprite.spriteState.visualVersion
	}
	if p.offsetsPending {
		buffer.AddSpeechOffsets(id, p.centerOffset, p.anchorOffset)
	}
}

func (p *textBubble) onUpdate() {
	if !p.sprite.Visible() {
		return
	}
	if p.panel == nil {
		p.isDirty = false
		return
	}
	if p.sprite.runtimeState.proxy == nil {
		return
	}
	// This phase only runs after successful transform submission.
	p.offsetsPending = false
	speaker := p.sprite.proxyID()
	if !p.isDirty && p.speaker == speaker {
		return
	}
	p.panel.UpdateContent(speaker, p.msg, p.style, p.speechSequence)
	p.speaker = speaker
	p.isDirty = false
}

func (p *quoteBubble) destroyPanel() {
	panel := p.panel
	p.panel = nil
	if panel != nil {
		panel.Destroy()
	}
}

func (p *quoteBubble) flushPendingRemoval(frame int64) {
	p.sprite.bubble().flushPendingQuoteRemoval(p, frame)
}

func (p *quoteBubble) onUpdate() {
	if p.needsUpdate() {
		p.refresh()
		p.markClean()
	}
}

func (p *quoteBubble) refresh() {
	if p.panel == nil {
		return
	}

	center, size := p.getBounds()
	extSize := 10.0
	p.panel.SetText(center, size.Divf(2).Addf(extSize), p.message, p.description)
}

func (s *bubbleVisuals) reset() {
	s.bubbles = base.Reset(s.bubbles, 0)
}

func (s *bubbleVisuals) flushBubbleVisuals(items []Shape) {
	s.collectBubbles(items)

	frame := clock.Frame()
	// Remove expired bubbles before updating this frame's visuals.
	for _, bubble := range s.bubbles {
		bubble.flushPendingRemoval(frame)
	}

	for _, bubble := range s.bubbles {
		bubble.onUpdate()
	}
}

func (s *bubbleVisuals) collectBubbles(items []Shape) {
	s.bubbles = base.Reset(s.bubbles, 0)
	for _, item := range items {
		bubble, ok := item.(bubbleShape)
		if !ok {
			continue
		}
		s.bubbles = append(s.bubbles, bubble)
	}
}

func dialogText(msg any) string {
	if msgStr, ok := msg.(string); ok {
		return msgStr
	}
	return fmt.Sprint(msg)
}
