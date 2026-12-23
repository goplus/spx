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

type UiAsk struct {
	UiNode
	input    *UiNode
	checkBtn *UiNode
	OnCheck  func(string)
	askBody  *UiNode
	askLabel *UiNode
}

func NewUiAsk() *UiAsk {
	return engine.NewUiNode[UiAsk]()
}

// OnStart binds UI nodes and subscribes to clicks in the engine callback context.
func (p *UiAsk) OnStart() {
	p.askBody = engine.BindUIForType[UiNode](p.GetId(), "MF/Frame/AskBody")
	p.askLabel = engine.BindUIForType[UiNode](p.GetId(), "MF/Frame/AskBody/LabelAsk")

	p.input = engine.BindUIForType[UiNode](p.GetId(), "M/Input")
	p.checkBtn = engine.BindUIForType[UiNode](p.GetId(), "M/Input/Check")

	p.checkBtn.OnUiClickEvent.Subscribe(p.handleCheck)
}

func (p *UiAsk) Show(showQuestionInPanel bool, question string, onCheck func(string)) {
	p.OnCheck = onCheck
	showQuestion := showQuestionInPanel && question != ""
	engine.Managers().UiMgr.SetVisible(p.askBody.GetId(), showQuestion)
	if showQuestion {
		engine.Managers().UiMgr.SetText(p.askLabel.GetId(), question)
	}
	engine.Managers().UiMgr.SetText(p.input.GetId(), "")
	engine.Managers().UiMgr.SetVisible(p.GetId(), true)
}

// handleCheck hides the dialog before invoking the callback, if present.
func (p *UiAsk) handleCheck() {
	if submit := p.OnCheck; submit != nil {
		p.Dismiss()
		submit(p.input.GetText())
	}
}

// Dismiss releases the active submission handler before hiding its panel.
func (p *UiAsk) Dismiss() {
	if p.OnCheck != nil {
		p.OnCheck = nil
		p.SetVisible(false)
	}
}
