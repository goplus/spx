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

package ui

import "github.com/goplus/spx/v4/internal/engine"

const (
	thinkScale = 0.8
)

const (
	StyleSay   = 1
	StyleThink = 2
)

// UiSay represents the UI component for displaying say and think bubbles
type UiSay struct {
	UiNode
}

// NewUiSay creates a new UiSay instance
func NewUiSay() *UiSay {
	return engine.NewUiNode[UiSay]()
}

// UpdatePlacement passes only the anchor and scale to Godot.
func (s *UiSay) UpdatePlacement(placement SayBubblePlacement) {
	engine.Managers().UiMgr.SetScale(s.GetId(), placement.renderScale)
	engine.Managers().UiMgr.SetPosition(s.GetId(), ViewToUI(placement.position))
}

// UpdateContent passes a new speech event to Godot. SpxSayBubble owns text
// measurement, wrapping, sizing, and overlap promotion.
func (s *UiSay) UpdateContent(message string, style int, tailOnLeft bool, speechSequence int64) {
	engine.Managers().UiMgr.SetSayBubbleText(
		s.GetId(),
		sayBubbleType(style, tailOnLeft),
		message,
		speechSequence,
	)
}

// sayBubbleType maps the Go placement decision to SpxSayBubbleType.
func sayBubbleType(style int, tailOnLeft bool) int64 {
	var bubbleType int64
	if !tailOnLeft {
		bubbleType++
	}
	if style == StyleThink {
		bubbleType += 2
	}
	return bubbleType
}
