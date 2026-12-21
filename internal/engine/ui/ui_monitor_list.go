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

import (
	"encoding/json"
	"slices"

	"github.com/goplus/spx/v4/internal/engine"
)

type ListOperation struct {
	Op    string  `json:"op"`
	Index *int    `json:"index"`
	Text  *string `json:"text"`
}

// TakeListOperations drains the queue in a single synchronous engine call.
func (p *UiMonitor) TakeListOperations(finish bool) ([]ListOperation, bool) {
	raw := engine.Managers().UiMgr.TakeListOperations(p.view.root.GetId(), finish)
	if raw == "" {
		return nil, true
	}
	var ops []ListOperation
	if err := json.Unmarshal([]byte(raw), &ops); err != nil || len(ops) == 0 {
		return nil, false
	}
	return ops, true
}

// AcceptListItems advances the display cache without rebinding live editors.
func (p *UiMonitor) AcceptListItems(items []string) {
	p.listItems = slices.Replace(p.listItems, 0, len(p.listItems), items...)
}
