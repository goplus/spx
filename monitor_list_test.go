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
	"testing"

	"github.com/goplus/spbase/mathf"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/internal/engine/ui"
	"github.com/goplus/spx/v4/internal/engine/wrap"
	gdx "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

type listTestManager struct {
	*gameWidgetUiMgr
	onTake                  func()
	onScale, onReset        func()
	pending                 string
	items                   []string
	editable                bool
	resets, reads, finishes int
}

func (m *listTestManager) SetListState(_ gdx.Object, _ string, items gdx.Array, _ mathf.Color, editable bool) {
	m.items = slices.Clone(items.([]string))
	m.editable = editable
	m.pending = ""
	m.resets++
	if m.onReset != nil {
		m.onReset()
	}
}

func (m *listTestManager) SetScale(gdx.Object, mathf.Vec2) {
	if m.onScale != nil {
		m.onScale()
	}
}

func (m *listTestManager) TakeListOperations(_ gdx.Object, finish bool) string {
	m.reads++
	if finish {
		m.finishes++
	}
	raw := m.pending
	m.pending = ""
	if m.onTake != nil {
		m.onTake()
	}
	return raw
}

func setupListMonitor(t *testing.T, game any, target, val string) (*Monitor, *listTestManager) {
	t.Helper()
	mgr := &listTestManager{gameWidgetUiMgr: setupGameWidgetUi(t)}
	gdx.UiMgr = mgr
	config, err := prepareMonitor(coreproject.StageShape{"name": "test", "label": "items", "x": 0.0, "y": 0.0, "target": target, "val": val, "mode": "list", "visible": true})
	if err != nil {
		t.Fatal(err)
	}
	m, err := newMonitor(reflect.ValueOf(game).Elem(), config)
	if err != nil {
		t.Fatal(err)
	}
	m.onUpdate(0)
	return m, mgr
}

func TestListMonitorInputRefresh(t *testing.T) {
	game := &ListMonitorGame{items: NewList(1)}
	m, mgr := setupListMonitor(t, game, "", "items")
	panel := &monitorPanelSpy{}
	m.panel = panel
	eval, calls := m.eval, 0
	m.eval = func() ui.MonitorValue {
		calls++
		return eval()
	}
	edit := func(text string) {
		mgr.pending = `[{"op":"set","index":0,"text":"` + text + `"}]`
		m.onUpdate(monitorUpdateIntervalS / 4)
	}
	edit("first")
	if calls != 0 || len(panel.events) != 0 || game.items.At(0).Raw() != "first" {
		t.Fatalf("ordinary edit: evaluations=%d events=%v", calls, panel.events)
	}
	m.SetSize(125)
	edit("second")
	if calls != 1 || panel.scale != 125 || !slices.Contains(panel.events, "render") {
		t.Fatalf("dirty edit: evaluations=%d panel=%+v", calls, panel)
	}
	panel.events = nil
	m.onUpdate(monitorUpdateIntervalS / 4)
	edit("third")
	if calls != 2 || !slices.Contains(panel.events, "render") || m.updateTimer != 0 {
		t.Fatalf("periodic edit: evaluations=%d events=%v timer=%v", calls, panel.events, m.updateTimer)
	}
}

func TestListMonitorFIFO(t *testing.T) {
	game := &ListMonitorGame{items: NewList(1, true, 3.5, "old")}
	m, mgr := setupListMonitor(t, game, "", "getVar:items")
	if !mgr.editable || !slices.Equal(mgr.items, []string{"1", "true", "3.5", "old"}) {
		t.Fatalf("initial: %+v", mgr)
	}
	initial := mgr.resets
	// Include literal escape sequences beside the corresponding control characters.
	const edited = "中文🙂\"\\v\\u001b\\\v\x1b\x1f\t"
	mgr.pending = `[
		{"op":"set","index":0,"text":"1"},
		{"op":"append","index":4,"text":""},
		{"op":"set","index":4,"text":"中文🙂\"\\v\\u001b\\\u000b\u001b\u001f\t"},
		{"op":"delete","index":1,"text":""},
		{"op":"set","index":2,"text":"001"}
	]`
	m.onUpdate(0)
	m.onUpdate(monitorUpdateIntervalS)
	if mgr.reads != 2 || mgr.resets != initial || game.items.Len() != 4 {
		t.Fatalf("cache or duplicate drain: %+v", mgr)
	}
	for i, want := range []any{1, 3.5, "001", edited} {
		if got := game.items.At(i).Raw(); got != want {
			t.Errorf("%d: got %#v want %#v", i, got, want)
		}
	}
	game.items.Append(false)
	m.onUpdate(monitorUpdateIntervalS)
	if mgr.resets != initial+1 || !slices.Equal(mgr.items, []string{"1", "3.5", "001", edited, "false"}) {
		t.Fatal("Go update not rendered")
	}
}

func TestListMonitorConflicts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*List)
	}{
		{"delete", func(l *List) { l.Delete(0) }},
		{"insert", func(l *List) { l.Insert(0, "before") }},
		{"clear", func(l *List) { l.Clear() }},
		{"same text changed type", func(l *List) { l.Set(0, "1") }},
		{"same values new storage", func(l *List) { *l = NewList(1, "two", "three") }},
		{"shared storage", func(l *List) { copy := *l; copy.Set(0, 2) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := &ListMonitorGame{items: NewList(1, "two", "three")}
			m, mgr := setupListMonitor(t, game, "", "items")
			initial := mgr.resets
			tc.change(&game.items)
			want := listMonitorItems(game.items)
			mgr.pending = `[{"op":"set","index":1,"text":"stale"}]`
			m.onUpdate(0)
			if mgr.resets != initial+1 || !slices.Equal(mgr.items, want) || !slices.Equal(listMonitorItems(game.items), want) {
				t.Fatalf("stale batch: %+v", mgr)
			}
		})
	}
}

func TestListMonitorSnapshotComparison(t *testing.T) {
	var list *List
	input := &listMonitorInput{source: func() *List { return list }}
	m := Monitor{listInput: input, panel: &monitorPanelSpy{}}
	checkReset := func() bool {
		value := input.evaluate()
		m.render(value)
		return value.ResetList
	}
	if !checkReset() || checkReset() {
		t.Fatal("missing source should reset only once")
	}
	nan := math.Float32frombits(0x7fc00001)
	values := NewList(nan)
	list = &values
	if !checkReset() || checkReset() {
		t.Fatal("unchanged float32 NaN should not trigger repeated resets")
	}
	list.Set(0, math.Float32frombits(0x7fc00002))
	if !checkReset() {
		t.Fatal("different float32 NaN payloads have identical text but distinct values")
	}
}

func TestListMonitorInvalidBatch(t *testing.T) {
	game := &ListMonitorGame{items: NewList(true)}
	m, mgr := setupListMonitor(t, game, "", "items")
	for _, batch := range []string{
		`[{"op":"set","index":0,"text":"bad"},{"op":"delete","index":-3,"text":""}]`,
		`[{"op":"append","index":2,"text":""}]`,
		`[{"op":"set","text":"bad"}]`,
		`[{"op":"set","index":1,"text":"bad"}]`,
		`[{"op":"delete","index":1,"text":""}]`,
		`[{"op":"unknown","index":0,"text":""}]`,
		"!",
	} {
		resets := mgr.resets
		mgr.pending = batch
		m.onUpdate(0)
		if mgr.resets != resets+1 || game.items.Len() != 1 || game.items.At(0).Raw() != true {
			t.Fatalf("partial write or missing recovery: %s", batch)
		}
	}
}

func TestListMonitorSources(t *testing.T) {
	g := &ListMonitorGame{items: NewList(1)}
	g.Monkey.ListMonitorGame = g
	g.Monkey.items = NewList("sprite")
	m, mgr := setupListMonitor(t, g, "Monkey", "items")
	mgr.pending = `[{"op":"set","index":0,"text":"local"}]`
	m.onUpdate(0)
	if g.Monkey.items.At(0).Raw() != "local" || g.items.At(0).Raw() != 1 {
		t.Fatal("wrong sprite scope")
	}
	for _, name := range []string{"Current", "current", "values"} {
		b, err := bindMonitor(reflect.ValueOf(g).Elem(), "", name, ui.MonitorAppearanceList)
		if err != nil || b.list != nil {
			t.Fatalf("expected read-only %q", name)
		}
	}
	type holder struct {
		Game
		items *List
		array [2]int
	}
	h := &holder{}
	b, err := bindMonitor(reflect.ValueOf(h).Elem(), "", "array", ui.MonitorAppearanceList)
	if err != nil || b.list != nil {
		t.Fatal("array must be read-only")
	}
	t.Run("pointer", func(t *testing.T) {
		m, mgr := setupListMonitor(t, h, "", "items")
		if mgr.editable {
			t.Fatal("nil pointer editable")
		}
		h.items = &g.items
		m.onUpdate(monitorUpdateIntervalS)
		if !mgr.editable {
			t.Fatal("list not enabled")
		}
		copy := g.items
		h.items = &copy
		mgr.pending = `[{"op":"delete","index":0,"text":""}]`
		m.onUpdate(0)
		if copy.Len() != 1 {
			t.Fatal("stale delete applied to replacement")
		}
		h.items = nil
		m.onUpdate(monitorUpdateIntervalS)
		if mgr.editable || len(mgr.items) != 0 {
			t.Fatal("nil pointer not cleared")
		}
	})
}

func TestListMonitorLifecycle(t *testing.T) {
	g := &ListMonitorGame{}
	m, mgr := setupListMonitor(t, g, "", "items")
	g.scene.add(m)
	mgr.pending = `[{"op":"append","index":0,"text":"one"}]`
	m.Hide()
	m.onUpdate(0)
	m.onUpdate(monitorUpdateIntervalS)
	if mgr.finishes != 1 || g.items.At(0).Raw() != "one" {
		t.Fatal("lost pending hide operation")
	}
	g.items.Set(0, 2)
	m.Show()
	m.onUpdate(0)
	if !slices.Equal(mgr.items, []string{"2"}) {
		t.Fatal("stale after show")
	}
	mgr.pending = `[{"op":"set","index":0,"text":"final"}]`
	g.OnEngineDestroy()
	if g.items.At(0).Raw() != "final" || mgr.finishes != 2 {
		t.Fatal("lost final operation")
	}
}

func TestListMonitorDrainSurvivesCancellation(t *testing.T) {
	game := &ListMonitorGame{items: NewList(math.NaN())}
	m, mgr := setupListMonitor(t, game, "", "items")
	current := setupRuntimeScheduler(t)
	wrap.Init(engine.WaitMainThread)
	mgr.pending = `[{"op":"append","index":1,"text":"saved"}]`
	current.RunSync(game, func(me coroutine.Thread) {
		mgr.onTake = me.Cancel
		m.updateInput()
	})
	if mgr.pending != "" || game.items.Len() != 2 || game.items.At(1).Raw() != "saved" {
		t.Fatal("cancellation discarded the drained batch")
	}
}

func TestListMonitorResetSurvivesCancellation(t *testing.T) {
	for _, tc := range []struct {
		name                  string
		conflict, duringReset bool
	}{
		{"conflict before render", true, false},
		{"Go change before render", false, false},
		{"Go change during reset", false, true},
		{"conflict during reset", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game := &ListMonitorGame{items: NewList(1)}
			m, mgr := setupListMonitor(t, game, "", "items")
			current := setupRuntimeScheduler(t)
			wrap.Init(engine.WaitMainThread)
			initial := mgr.resets
			// Equal text cannot repair a missed reset through the UI cache.
			game.items = NewList(1)
			if tc.conflict {
				mgr.items[0] = "edited"
				mgr.pending = `[{"op":"set","index":0,"text":"edited"}]`
			}
			if tc.duringReset {
				// Different text also verifies that Render advanced the UI cache.
				game.items.Set(0, 2)
			}
			canceled := false
			current.RunSync(game, func(me coroutine.Thread) {
				cancel := func() {
					if m.listInput.ready {
						t.Error("reset confirmed before Render returned")
					}
					canceled = true
					me.Cancel()
				}
				if tc.duringReset {
					mgr.onReset = cancel
				} else {
					mgr.onScale = cancel
				}
				m.onUpdate(monitorUpdateIntervalS)
			})
			mgr.onScale, mgr.onReset = nil, nil
			if !canceled || (mgr.resets > initial) != tc.duringReset {
				t.Fatalf("unexpected cancellation point: canceled=%v resets=%d", canceled, mgr.resets-initial)
			}
			if m.listInput.ready != tc.duringReset {
				t.Errorf("ready=%v after cancellation", m.listInput.ready)
			}
			// In the completed conflict case, queue the edit before the next frame.
			if !tc.duringReset || !tc.conflict {
				m.onUpdate(monitorUpdateIntervalS)
			}
			if mgr.resets != initial+1 || !m.listInput.ready || !slices.Equal(mgr.items, listMonitorItems(game.items)) {
				t.Fatalf("expected one completed reset, got %d, UI=%v", mgr.resets-initial, mgr.items)
			}
			mgr.items = append(mgr.items, "next")
			mgr.pending = `[{"op":"append","index":1,"text":"next"}]`
			m.onUpdate(0)
			m.onUpdate(monitorUpdateIntervalS)
			if mgr.resets != initial+1 || game.items.Len() != 2 || game.items.At(1).Raw() != "next" ||
				!slices.Equal(mgr.items, listMonitorItems(game.items)) {
				t.Fatal("repeated reset or lost edit after recovery")
			}
		})
	}
}

func TestListMonitorReadOnlyGetter(t *testing.T) {
	game := &ListMonitorGame{items: NewList(10)}
	m, mgr := setupListMonitor(t, game, "", "current")
	game.items.Append(20)
	m.onUpdate(monitorUpdateIntervalS)
	if m.updateInput != nil || mgr.editable || mgr.reads != 0 || !slices.Equal(mgr.items, []string{"10", "20"}) {
		t.Fatalf("getter must only render: %+v", mgr)
	}
}

func TestListMonitorSharedSource(t *testing.T) {
	game := &ListMonitorGame{items: NewList("a", "b")}
	first, mgr := setupListMonitor(t, game, "", "items")
	second := &listMonitorInput{source: first.listInput.source, panel: first.listInput.panel}
	other := Monitor{listInput: second, panel: second.panel}
	other.render(second.evaluate())
	mgr.pending = `[{"op":"delete","index":0,"text":""}]`
	first.onUpdate(0)
	mgr.pending = `[{"op":"set","index":0,"text":"stale"}]`
	if !second.consume(false) || !second.evaluate().ResetList || game.items.At(0).Raw() != "b" {
		t.Fatal("second monitor wrote through a stale snapshot")
	}
}

func TestListMonitorEmptyReplacement(t *testing.T) {
	game := &ListMonitorGame{}
	m, mgr := setupListMonitor(t, game, "", "items")
	game.items = NewList()
	mgr.pending = `[{"op":"append","index":0,"text":"stale"}]`
	m.onUpdate(0)
	if game.items.Len() != 0 {
		t.Fatal("append applied to a replacement list")
	}
}

func TestListMonitorInputArrivingAfterDrain(t *testing.T) {
	for _, first := range []string{"", `[{"op":"set","index":0,"text":"edited"}]`} {
		t.Run("first="+first, func(t *testing.T) {
			game := &ListMonitorGame{items: NewList(1)}
			m, mgr := setupListMonitor(t, game, "", "items")
			resets := mgr.resets
			mgr.pending = first
			mgr.onTake = func() {
				mgr.onTake = nil
				// Simulate another event after the engine has detached the batch,
				// before the due periodic render in this same update.
				mgr.pending = `[{"op":"append","index":1,"text":"next"}]`
			}
			m.onUpdate(monitorUpdateIntervalS)
			if mgr.pending == "" || mgr.resets != resets {
				t.Fatal("render discarded an operation queued after the drain")
			}
			m.onUpdate(0)
			m.onUpdate(monitorUpdateIntervalS)
			if game.items.Len() != 2 || game.items.At(1).Raw() != "next" || mgr.resets != resets {
				t.Fatal("late append should be applied exactly once without resetting the view")
			}
		})
	}
}
