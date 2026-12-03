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

// SetTextLayout passes only the anchor, direction, style, and original text.
// SpxSayBubble owns variant selection, font measurement, wrapping, and sizing.
func (s *UiSay) SetTextLayout(layout SayBubbleLayout) {
	engine.Managers().UiMgr.SetScale(s.GetId(), layout.renderScale)
	engine.Managers().UiMgr.SetPosition(s.GetId(), ViewToUI(layout.position))
	engine.Managers().UiMgr.SetSayBubbleFitTextToViewport(s.GetId(), layout.fitTextToViewport)
	engine.Managers().UiMgr.SetSayBubbleText(
		s.GetId(),
		sayBubbleType(layout.content.style, layout.isLeft),
		layout.content.message,
	)
}

// sayBubbleType maps the Go layout decision to SpxSayBubbleType.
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
