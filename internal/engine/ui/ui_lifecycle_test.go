/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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
	"fmt"
	"slices"
	"testing"

	"github.com/goplus/spbase/mathf"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	gdx "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

type uiLifecycleBinding struct {
	parent gdx.Object
	path   string
}

type uiLifecycleMgr struct {
	*uiRenderSpy
	next        gdx.Object
	prefabs     map[gdx.Object]string
	bindings    map[gdx.Object]uiLifecycleBinding
	calls       []string
	missingPath string
}

type uiLifecyclePlatform struct{ gdx.IPlatformMgr }

func TestUIPrefabsBindChildrenBeforeFirstUse(t *testing.T) {
	for _, test := range []struct {
		name   string
		create func() gdx.IUiNode
	}{
		{"UiAsk", func() gdx.IUiNode { return engine.CreateEngineUIForType[UiAsk]("") }},
		{"UiDebug", func() gdx.IUiNode { return engine.CreateEngineUIForType[UiDebug]("") }},
		{"UiMeasure", func() gdx.IUiNode { return engine.CreateEngineUIForType[UiMeasure]("") }},
		{"UiQuote", func() gdx.IUiNode { return engine.CreateEngineUIForType[UiQuote]("") }},
		{"UiSay", func() gdx.IUiNode { return engine.CreateEngineUIForType[UiSay]("") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			mgr := setupUILifecycle(t)
			node := test.create()
			if got, want := mgr.prefabs[node.GetId()], "res://engine/ui/"+test.name+".tscn"; got != want {
				t.Fatalf("loaded prefab = %q, want %q", got, want)
			}
			if gdx.UiNodes()[node.GetId()] != node {
				t.Fatal("constructor did not register the live UI instance")
			}
			var children map[string]*UiNode
			switch panel := node.(type) {
			case *UiAsk:
				children = map[string]*UiNode{
					"MF/Frame/AskBody": panel.askBody, "MF/Frame/AskBody/LabelAsk": panel.askLabel,
					"M/Input": panel.input, "M/Input/Check": panel.checkBtn,
				}
			case *UiDebug:
				children = map[string]*UiNode{"Label": panel.input}
			case *UiMeasure:
				children = map[string]*UiNode{"C": panel.container, "C/Line": panel.imageLine, "LC": panel.labelContainer, "LC/Label": panel.labelValue}
			case *UiQuote:
				children = map[string]*UiNode{
					"C":          panel.container,
					"C/LabelDes": panel.labelDes, "C/LabelMsg": panel.labelMsg,
				}
			}
			if len(mgr.bindings) != len(children) {
				t.Fatalf("bound %d nodes, want %d", len(mgr.bindings), len(children))
			}
			for path, child := range children {
				if child == nil {
					t.Fatalf("child %q was not bound", path)
				}
				if got, want := mgr.bindings[child.GetId()], (uiLifecycleBinding{node.GetId(), path}); got != want {
					t.Errorf("child binding = %+v, want %+v", got, want)
				}
				if gdx.UiNodes()[child.GetId()] != child || child.OnUiClickEvent == nil {
					t.Errorf("child %q is not fully initialized", path)
				}
			}
		})
	}
}

func TestUiSayDelegatesVariantSelectionToGodot(t *testing.T) {
	mgr := setupUILifecycle(t)
	panel := NewUiSay()
	if len(mgr.bindings) != 0 {
		t.Fatalf("UiSay bound %d child nodes, want none", len(mgr.bindings))
	}

	for _, test := range []struct {
		name       string
		left       bool
		style      int
		bubbleType int64
	}{
		{"left say", true, StyleSay, 0},
		{"right say", false, StyleSay, 1},
		{"left think", true, StyleThink, 2},
		{"right think", false, StyleThink, 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			mgr.calls = nil
			placement := SayBubblePlacement{
				position: mathf.NewVec2(5, 7), renderScale: mathf.NewVec2(2, 3),
				isLeft: test.left,
			}
			panel.UpdatePlacement(placement)
			wantCalls := []string{"scale", "position"}
			if !slices.Equal(mgr.calls, wantCalls) {
				t.Fatalf("placement calls = %v, want %v", mgr.calls, wantCalls)
			}

			mgr.calls = nil
			panel.UpdateContent("first\nsecond", test.style, placement.TailOnLeft(), 42)
			wantCalls = []string{fmt.Sprintf("bubble:%d", test.bubbleType)}
			if !slices.Equal(mgr.calls, wantCalls) {
				t.Fatalf("content calls = %v, want %v", mgr.calls, wantCalls)
			}
			if mgr.text[panel.GetId()] != "first\nsecond" || mgr.bubbleTypes[panel.GetId()] != test.bubbleType {
				t.Fatal("render did not pass the selected type and original text to Godot")
			}
			if got := mgr.positions[panel.GetId()]; got != mathf.NewVec2(240, 146) {
				t.Fatalf("position = %v, want (240, 146)", got)
			}
		})
	}
}

func TestMonitorIndependentValueColors(t *testing.T) {
	for appearance, path := range map[MonitorAppearance]string{
		MonitorAppearanceDefault:      "BG/H/C",
		MonitorAppearanceDefaultLarge: "ValueOnly",
	} {
		t.Run(path, func(t *testing.T) {
			mgr := setupUILifecycle(t)
			want := make(map[gdx.Object]mathf.Color)
			for _, color := range []mathf.Color{
				mathf.NewColorRGBAi(255, 0, 0, 255),
				mathf.NewColorRGBAi(0, 255, 0, 255),
			} {
				panel := NewUiMonitor(MonitorStyle{Appearance: appearance, Color: color})
				panel.Render(MonitorValue{Text: "42"})
				want[panel.GetId()] = color
			}
			for id, binding := range mgr.bindings {
				if binding.path == path && mgr.colors[id] == want[binding.parent] {
					delete(want, binding.parent)
				}
			}
			if len(want) != 0 {
				t.Errorf("missing value colors: %v", want)
			}
		})
	}
}

func TestUiMonitorFactoryInitializesFirstRender(t *testing.T) {
	for appearance := MonitorAppearanceDefault; appearance < monitorAppearanceCount; appearance++ {
		t.Run(monitorViewSpecs[appearance].root, func(t *testing.T) {
			mgr := setupUILifecycle(t)
			panel := NewUiMonitor(MonitorStyle{Appearance: appearance, Label: "score", Slider: MonitorSlider{0, 100, 1}})
			if mgr.prefabs[panel.GetId()] != "res://engine/ui/UiMonitor.tscn" || gdx.UiNodes()[panel.GetId()] != panel {
				t.Fatal("monitor factory did not create and register its prefab")
			}
			if _, changed := panel.ReadSliderChange(); changed {
				t.Fatal("new monitor reported slider input before first render")
			}
			spec := monitorViewSpecs[appearance]
			paths := map[string]bool{spec.root: true}
			for _, path := range []string{spec.label, spec.value, spec.colorTarget, spec.input} {
				if path != "" {
					paths[path] = true
				}
			}
			if appearance != MonitorAppearanceDefault {
				paths["BG"] = true
			}
			if len(mgr.bindings) != len(paths) {
				t.Fatalf("bound %d nodes, want only %d needed nodes", len(mgr.bindings), len(paths))
			}
			for id, binding := range mgr.bindings {
				if binding.parent != panel.GetId() || !paths[binding.path] || gdx.UiNodes()[id] == nil {
					t.Fatalf("unexpected or incomplete monitor binding %+v", binding)
				}
				if binding.path == spec.root && !mgr.visible[id] {
					t.Fatal("selected monitor root is hidden")
				}
				if binding.path == "BG" && appearance != MonitorAppearanceDefault && mgr.visible[id] {
					t.Fatal("default monitor root remained visible")
				}
			}
			// Scalar rendering and initialization use real engine manager wrappers.
			if appearance < MonitorAppearanceList {
				panel.Render(MonitorValue{Text: "42"})
				if mgr.text[panel.view.value.GetId()] != "42" {
					t.Fatal("first monitor render lost its value")
				}
			}
		})
	}
}

func TestUIAskBoundButtonSubmitsCurrentAnswer(t *testing.T) {
	mgr := setupUILifecycle(t)
	panel := engine.CreateEngineUIForType[UiAsk]("")
	for _, answer := range []string{"first answer", "下一题", ""} {
		calls := 0
		panel.Show(true, "Question", func(got string) {
			calls++
			if got != answer || mgr.visible[panel.GetId()] {
				t.Errorf("submitted %q with visible=%v", got, mgr.visible[panel.GetId()])
			}
		})
		mgr.text[panel.input.GetId()] = answer
		panel.checkBtn.V_OnUiClick()
		panel.checkBtn.V_OnUiClick() // A second confirmation must not submit again.
		if calls != 1 {
			t.Fatalf("button invoked callback %d times, want once", calls)
		}
	}
}

func TestMeasureShapeKeepsLabelInLogicalUnits(t *testing.T) {
	for _, test := range []struct {
		name, text             string
		size, scale, lineWidth float64
	}{
		{"integer", "10", 10, 3, 38},
		{"rounded", "1.3", 1.26, 2, 10.52},
	} {
		t.Run(test.name, func(t *testing.T) {
			mgr := setupUILifecycle(t)
			color := mathf.NewColorRGBAi(20, 40, 60, 255)
			shape := NewMeasureShape(coreproject.MeasureShape{X: 5, Y: 7, Size: test.size, Scale: test.scale, Heading: 90, Color: color}).(*measureShape)
			panel := shape.panel
			if got := mgr.text[panel.labelValue.GetId()]; got != test.text {
				t.Fatalf("measurement label = %q, want %q", got, test.text)
			}
			assertVec2Near(t, "scaled ruler", mgr.sizes[panel.container.GetId()], mathf.NewVec2(test.lineWidth, 26))
			assertVec2Near(t, "label anchor", mgr.positions[panel.labelContainer.GetId()], mathf.NewVec2(240, 146))
			if mgr.colors[panel.container.GetId()] != color || mgr.colors[panel.labelContainer.GetId()] != color {
				t.Fatal("measurement lost its configured color")
			}
		})
	}
}

func (m *uiLifecycleMgr) SetListState(id gdx.Object, label string, items gdx.Array, color mathf.Color, editable bool) {
	m.SetText(id, label)
	m.SetColor(id, color)
}

func (m *uiLifecycleMgr) CreateNode(path string) gdx.Object {
	m.next++
	m.prefabs[m.next] = path
	return m.next
}

func (m *uiLifecycleMgr) BindNode(parent gdx.Object, path string) gdx.Object {
	if path == m.missingPath {
		return 0
	}
	m.next++
	m.bindings[m.next] = uiLifecycleBinding{parent, path}
	m.calls = append(m.calls, "bind:"+path)
	return m.next
}

func (m *uiLifecycleMgr) SetVisible(id gdx.Object, visible bool) {
	m.calls = append(m.calls, fmt.Sprintf("visible:%s:%t", m.bindings[id].path, visible))
	m.uiRenderSpy.SetVisible(id, visible)
}

func (m *uiLifecycleMgr) SetScale(id gdx.Object, scale mathf.Vec2) {
	m.calls = append(m.calls, "scale")
	m.uiRenderSpy.SetScale(id, scale)
}

func (m *uiLifecycleMgr) SetPosition(id gdx.Object, position mathf.Vec2) {
	m.calls = append(m.calls, "position")
	m.uiRenderSpy.SetPosition(id, position)
}

func (m *uiLifecycleMgr) SetText(id gdx.Object, text string) {
	m.calls = append(m.calls, "text:"+m.bindings[id].path)
	m.uiRenderSpy.SetText(id, text)
}

func (m *uiLifecycleMgr) SetTextMaxWidth(id gdx.Object, text string, maxWidth float64) float64 {
	m.calls = append(m.calls, "text:"+m.bindings[id].path)
	return m.uiRenderSpy.SetTextMaxWidth(id, text, maxWidth)
}

func (m *uiLifecycleMgr) SetSayBubbleText(id gdx.Object, bubbleType int64, text string, speechSequence int64) {
	m.calls = append(m.calls, fmt.Sprintf("bubble:%d", bubbleType))
	m.uiRenderSpy.SetSayBubbleText(id, bubbleType, text, speechSequence)
}

func (uiLifecyclePlatform) IsMainThread() bool { return true }

func setupUILifecycle(t *testing.T) *uiLifecycleMgr {
	t.Helper()
	mgr := &uiLifecycleMgr{
		uiRenderSpy: setupUIRendering(t), next: 100000,
		prefabs: make(map[gdx.Object]string), bindings: make(map[gdx.Object]uiLifecycleBinding),
	}
	for id := range gdx.UiNodes() {
		mgr.next = max(mgr.next, id)
	}
	gdx.UiMgr = mgr
	// Public factories cross the engine-thread boundary. The UI package has
	// no running game; install an idle scheduler for them.
	previous := gdx.PlatformMgr
	engine.SetScheduler(coroutine.New(nil))
	gdx.PlatformMgr = uiLifecyclePlatform{}
	t.Cleanup(func() {
		engine.SetScheduler(nil)
		gdx.PlatformMgr = previous
		for id := range mgr.prefabs {
			delete(gdx.UiNodes(), id)
		}
		for id := range mgr.bindings {
			delete(gdx.UiNodes(), id)
		}
	})
	return mgr
}
