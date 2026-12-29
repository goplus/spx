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
	"math"
	"testing"

	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/wrap"
	gdx "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

type uiRenderSpy struct {
	speaker gdx.Object
	askShowUiMgr
	positions    map[gdx.Object]mathf.Vec2
	scales       map[gdx.Object]mathf.Vec2
	sizes        map[gdx.Object]mathf.Vec2
	colors       map[gdx.Object]mathf.Color
	rotations    map[gdx.Object]float64
	maxTextWidth map[gdx.Object]float64
	bubbleTypes  map[gdx.Object]int64
	speechSeqs   map[gdx.Object]int64
}

type uiRenderCamera struct {
	gdx.ICameraMgr
}

func TestUiSaySceneUsesNativeBubbleControls(t *testing.T) {
	parsed := parseMonitorScene(t, readUITemplateScene(t, "UiSay"))
	if got := parsed.nodeTypes["."]; got != "SpxSayBubble" {
		t.Fatalf("UiSay root type = %q, want SpxSayBubble", got)
	}
	for _, path := range []string{"VL", "VR", "VLThink", "VRThink"} {
		if got := parsed.nodeTypes[path]; got != "VBoxContainer" {
			t.Errorf("%s type = %q, want VBoxContainer", path, got)
		}
	}
	if _, ok := parsed.nodeTypes["LayoutClamp"]; ok {
		t.Fatal("UiSay scene must not add a LayoutClamp node")
	}
	for _, path := range []string{"VL/BG", "VR/BG"} {
		if got := parsed.nodeTypes[path]; got != "PanelContainer" {
			t.Errorf("%s type = %q, want PanelContainer", path, got)
		}
	}
	for _, path := range []string{"VLThink/BG", "VRThink/BG"} {
		if got := parsed.nodeTypes[path]; got != "SpxCloudBackground" {
			t.Errorf("%s type = %q, want SpxCloudBackground", path, got)
		}
	}
	for _, path := range []string{"VLThink/HC", "VRThink/HC"} {
		if got := parsed.nodeTypes[path]; got != "HBoxContainer" {
			t.Errorf("%s type = %q, want HBoxContainer", path, got)
		}
	}
	for _, path := range []string{"VLThink/HC/Tail", "VRThink/HC/Tail"} {
		if got := parsed.nodeTypes[path]; got != "SpxThinkTail" {
			t.Errorf("%s type = %q, want SpxThinkTail", path, got)
		}
	}
}

func TestThinkBubbleOutlinesMatchDefaultMonitor(t *testing.T) {
	monitor := parseMonitorScene(t, readUITemplateScene(t, "UiMonitor"))
	frame := monitorSceneResource(t, monitor, monitor.nodes["BG"], "theme_override_styles/panel")
	want := monitorSceneProperty(frame, "border_color")

	say := parseMonitorScene(t, readUITemplateScene(t, "UiSay"))
	for _, path := range []string{"VLThink/BG", "VLThink/HC/Tail", "VRThink/BG", "VRThink/HC/Tail"} {
		// At 0.8 scale Godot's antialiased polyline adds about one pixel
		// of coverage to the scaled width, matching the 2.25 px SVG stroke.
		if got := monitorSceneProperty(say.nodes[path], "outline_width"); got != "1.55" {
			t.Errorf("%s outline width = %q, want 1.55", path, got)
		}
		if got := monitorSceneProperty(say.nodes[path], "outline_color"); got != want {
			t.Errorf("%s outline = %q, want %q", path, got, want)
		}
	}
}

func TestSayBubbleRenderingDelegatesTextMeasurementToGodot(t *testing.T) {
	mgr := setupUIRendering(t)
	say := &UiSay{}
	say.SetId(1)
	message := "Ahhhhhhhh!!!!  keep spaces"
	say.UpdateContent(77, message, StyleSay, 42)
	if mgr.speaker != 77 || mgr.text[1] != message || mgr.bubbleTypes[1] != StyleSay || mgr.speechSeqs[1] != 42 || len(mgr.positions)+len(mgr.scales) != 0 {
		t.Fatal("speech must only send speaker and content")
	}
}

func TestDecorativeUIRenderingUsesViewportAndScale(t *testing.T) {
	mgr := setupUIRendering(t)
	node := func(id engine.Object) *UiNode { n := &UiNode{}; n.SetId(id); return n }
	debug := &UiDebug{input: node(2)}
	debug.SetId(1)
	for _, text := range []string{"diagnostic", ""} {
		debug.Show(text)
		if mgr.visible[2] != (text != "") || mgr.text[2] != text || mgr.scales[1] != mathf.NewVec2(2, 2) {
			t.Fatal("debug panel did not update visibility, text and scale")
		}
	}
	measure := &UiMeasure{container: node(3), imageLine: node(4), labelContainer: node(5), labelValue: node(6)}
	measure.SetId(7)
	color := mathf.NewColorRGBAi(255, 0, 0, 255)
	measure.UpdateInfo(mathf.NewVec2(5, 7), 10, 90, "10", color)
	if mgr.positions[3] != mathf.NewVec2(233, 146) || mgr.positions[5] != mathf.NewVec2(240, 146) || mgr.sizes[3] != mathf.NewVec2(18, 26) || mgr.rotations[3] != 0 || mgr.colors[3] != color || mgr.colors[5] != color || mgr.text[6] != "10" || mgr.scales[7] != mathf.NewVec2(2, 2) {
		t.Fatalf("measurement rendering mismatch:%+v", mgr)
	}
	quote := &UiQuote{container: node(8), labelMsg: node(9), labelDes: node(10)}
	quote.SetId(11)
	quote.SetText(mathf.NewVec2(30, 40), mathf.NewVec2(5, 6), "message", "description")
	if mgr.positions[8] != mathf.NewVec2(260, 108) || mgr.sizes[8] != mathf.NewVec2(10, 12) || mgr.text[9] != "message" || mgr.text[10] != "description" || mgr.scales[11] != mathf.NewVec2(2, 2) {
		t.Fatalf("quote rendering mismatch:%+v", mgr)
	}
}

func (m *uiRenderSpy) SetTextMaxWidth(id gdx.Object, text string, maxWidth float64) float64 {
	m.SetText(id, text)
	m.maxTextWidth[id] = maxWidth
	return maxWidth
}

func (m *uiRenderSpy) SetSayBubbleText(id, speaker gdx.Object, bubbleType int64, text string, speechSequence int64) {
	m.SetText(id, text)
	m.speaker = speaker
	m.bubbleTypes[id] = bubbleType
	m.speechSeqs[id] = speechSequence
}

func (m *uiRenderSpy) SetPosition(id gdx.Object, v mathf.Vec2) { m.positions[id] = v }

func (m *uiRenderSpy) SetScale(id gdx.Object, v mathf.Vec2) { m.scales[id] = v }

func (m *uiRenderSpy) SetGlobalPosition(id gdx.Object, v mathf.Vec2) { m.positions[id] = v }

func (m *uiRenderSpy) SetSize(id gdx.Object, v mathf.Vec2) { m.sizes[id] = v }

func (m *uiRenderSpy) SetColor(id gdx.Object, v mathf.Color) { m.colors[id] = v }

func (m *uiRenderSpy) SetRotation(id gdx.Object, v float64) { m.rotations[id] = v }

func (uiRenderCamera) GetViewportRect() mathf.Rect2 {
	return mathf.Rect2{Position: mathf.NewVec2(10, 20), Size: mathf.NewVec2(480, 360)}
}

func (uiRenderCamera) GetCameraPosition() mathf.Vec2 {
	return mathf.NewVec2(10, 20)
}

func (uiRenderCamera) GetCameraZoom() mathf.Vec2 { return mathf.NewVec2(2, 2) }

func (uiRenderCamera) GetGlobalCameraRect() mathf.Rect2 {
	return mathf.NewRect2(-230, -200, 480, 360)
}

func assertVec2Near(t *testing.T, name string, got, want mathf.Vec2) {
	t.Helper()
	const epsilon = 1e-9
	if math.Abs(float64(got.X-want.X)) > epsilon || math.Abs(float64(got.Y-want.Y)) > epsilon {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
}

func setupUIRendering(t *testing.T) *uiRenderSpy {
	t.Helper()
	oldUI, oldCamera := gdx.UiMgr, gdx.CameraMgr
	oldScale := engine.WindowScale()
	wrap.Init(func(f func()) { f() })
	mgr := &uiRenderSpy{
		askShowUiMgr: askShowUiMgr{visible: map[gdx.Object]bool{}, text: map[gdx.Object]string{}},
		positions:    map[gdx.Object]mathf.Vec2{}, scales: map[gdx.Object]mathf.Vec2{},
		sizes: map[gdx.Object]mathf.Vec2{}, colors: map[gdx.Object]mathf.Color{},
		rotations: map[gdx.Object]float64{}, maxTextWidth: map[gdx.Object]float64{},
		bubbleTypes: map[gdx.Object]int64{}, speechSeqs: map[gdx.Object]int64{},
	}
	gdx.UiMgr, gdx.CameraMgr = mgr, uiRenderCamera{}
	engine.SetWindowScale(2)
	t.Cleanup(func() {
		gdx.UiMgr, gdx.CameraMgr = oldUI, oldCamera
		engine.SetWindowScale(oldScale)
		wrap.Init(engine.WaitMainThread)
	})
	return mgr
}
