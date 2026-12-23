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
	"math"
	"reflect"
	"slices"

	"github.com/goplus/spx/v4/internal/core/scratch"
	"github.com/goplus/spx/v4/internal/engine/ui"
)

// Writable list monitors remember both the raw values and the displayed
// strings. Equal strings alone cannot distinguish 1 from "1".
type listMonitorInput struct {
	source  func() *scratch.List
	panel   *ui.UiMonitor
	ready   bool
	target  *scratch.List
	storage scratch.List
	values  []any
	texts   []string
}

func (m *listMonitorInput) matches(list *scratch.List, texts []string) bool {
	if !m.ready || m.target != list || !slices.Equal(m.texts, texts) {
		return false
	}
	if list == nil {
		return true
	}
	if !scratch.SameListStorage(m.storage, *list) || len(m.values) != list.Len() {
		return false
	}
	for i, old := range m.values {
		current := list.At(i).Raw()
		if !sameListValue(old, current) {
			return false
		}
	}
	return true
}

// Compare float bits so unchanged NaNs do not cause perpetual conflicts.
func sameListValue(old, current any) bool {
	switch a := old.(type) {
	case float64:
		b, ok := current.(float64)
		return ok && math.Float64bits(a) == math.Float64bits(b)
	case float32:
		b, ok := current.(float32)
		return ok && math.Float32bits(a) == math.Float32bits(b)
	default:
		return reflect.DeepEqual(old, current)
	}
}

func (m *listMonitorInput) remember(list *scratch.List, texts []string) {
	m.target = list
	m.texts = texts
	m.storage = scratch.List{}
	m.values = nil
	if list != nil {
		m.storage = *list
		m.values = make([]any, list.Len())
		for i := range m.values {
			m.values[i] = list.At(i).Raw()
		}
	}
}

func (m *listMonitorInput) evaluate() ui.MonitorValue {
	list := m.source()
	texts := listMonitorItems(list)
	reset := !m.matches(list, texts)
	if reset {
		m.ready = false
		m.remember(list, texts)
	}
	return ui.MonitorValue{Items: texts, ListEditable: list != nil, ResetList: reset}
}

// Validate against the evolving length before making any writes. Negative
// indexes have special meanings to Scratch, including delete-all.
func validListOperations(ops []ui.ListOperation, n int) bool {
	for _, op := range ops {
		if op.Index == nil || op.Text == nil || *op.Index < 0 {
			return false
		}
		i := *op.Index
		switch op.Op {
		case "set":
			if i >= n {
				return false
			}
		case "append":
			if i != n {
				return false
			}
			n++
		case "delete":
			if i >= n {
				return false
			}
			n--
		default:
			return false
		}
	}
	return true
}

// consume reports whether the monitor needs a refresh to restore Go state.
func (m *listMonitorInput) consume(finish bool) bool {
	if !m.ready || m.target == nil {
		return false
	}
	// A normal main-thread wait can discard its return value on cancellation
	// after the C++ queue has already been cleared.
	var ops []ui.ListOperation
	var ok bool
	scheduler.CleanupMainThread(func() {
		ops, ok = m.panel.TakeListOperations(finish)
	})
	if ok && len(ops) == 0 {
		return false
	}
	list := m.source()
	if !ok || list == nil || !m.matches(list, listMonitorItems(list)) || !validListOperations(ops, list.Len()) {
		// Force a reset even if Go's display cache still matches the source.
		m.ready = false
		return true
	}
	for _, op := range ops {
		i := *op.Index
		switch op.Op {
		case "set":
			if m.texts[i] != *op.Text {
				list.Set(i, *op.Text)
				m.texts[i] = *op.Text
			}
		case "append":
			list.Append(*op.Text)
			m.texts = append(m.texts, *op.Text)
		case "delete":
			list.Delete(i)
			m.texts = slices.Delete(m.texts, i, i+1)
		}
	}
	m.remember(list, m.texts)
	m.panel.AcceptListItems(m.texts)
	return false
}

func (m *listMonitorInput) finish() {
	m.consume(true)
	*m = listMonitorInput{source: m.source, panel: m.panel}
}

// The engine invokes reset/destroy before tearing down the UI managers.
func (p *Game) finishListInputs() {
	for _, shape := range p.scene.all() {
		if monitor, ok := shape.(*Monitor); ok && monitor.listInput != nil {
			monitor.listInput.finish()
		}
	}
}
