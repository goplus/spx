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
	requestedPosition mathf.Vec2
}

type uiFallbackRenderCamera struct {
	uiRenderCamera
}

func (uiFallbackRenderCamera) GetGlobalCameraRect() mathf.Rect2 {
	return mathf.Rect2{}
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

func TestSayBubblePlacementResolvesAnchorDirectionAndScale(t *testing.T) {
	say := newSayBubblePlacement(
		mathf.NewVec2(480, 360),
		mathf.NewVec2(480, 360),
		mathf.NewVec2(30, 40),
		mathf.NewVec2(20, 30),
		StyleSay,
		mathf.NewVec2(10, 20),
		mathf.NewVec2(2, 2),
		2,
	)
	assertVec2Near(t, "tail anchor", say.position, mathf.NewVec2(20, 35))
	assertVec2Near(t, "say scale", say.renderScale, mathf.NewVec2(1, 1))
	if say.isLeft {
		t.Fatal("an anchor on the right half must use the right-tail template")
	}
	think := newSayBubblePlacement(
		mathf.NewVec2(480, 360),
		mathf.NewVec2(480, 360),
		mathf.NewVec2(-30, 40),
		mathf.NewVec2(20, 30),
		StyleThink,
		mathf.NewVec2(10, 20),
		mathf.NewVec2(2, 2),
		2,
	)
	assertVec2Near(t, "think scale", think.renderScale, mathf.NewVec2(0.8, 0.8))
	if !think.isLeft {
		t.Fatal("an anchor on the left half must use the left-tail template")
	}
}

func TestSayBubblePlacementDoesNotClampTheTailAnchor(t *testing.T) {
	placement := newSayBubblePlacement(
		mathf.NewVec2(100, 80),
		mathf.NewVec2(100, 80),
		mathf.NewVec2(200, 300),
		mathf.NewVec2(20, 20),
		StyleSay,
		mathf.Vec2{},
		mathf.NewVec2(1, 1),
		1,
	)
	if placement.position != mathf.NewVec2(200, 310) {
		t.Fatalf("tail anchor = %v, want the unclamped sprite anchor (200, 310)", placement.position)
	}
}

func TestRenderedCameraPositionUsesActualViewportCenter(t *testing.T) {
	actual, ok := getRenderedCameraPosition(
		mathf.NewRect2(-140, -230, 480, 360))
	if !ok {
		t.Fatal("valid camera viewport did not produce a rendered position")
	}
	if actual != mathf.NewVec2(100, 50) {
		t.Fatalf("rendered camera position = %v, want (100, 50)", actual)
	}

	if _, ok := getRenderedCameraPosition(mathf.Rect2{}); ok {
		t.Fatal("empty camera viewport unexpectedly produced a rendered position")
	}
}

func TestSayBubblePlacementDirectionUsesCenterHysteresis(t *testing.T) {
	previous := SayBubblePlacement{isLeft: true}

	nearRight := SayBubblePlacement{position: mathf.NewVec2(4, 0), isLeft: false}
	nearRight = nearRight.StabilizeDirection(previous, true)
	if !nearRight.isLeft {
		t.Fatal("direction changed inside the center hysteresis band")
	}

	farRight := SayBubblePlacement{position: mathf.NewVec2(9, 0), isLeft: false}
	farRight = farRight.StabilizeDirection(nearRight, true)
	if farRight.isLeft {
		t.Fatal("direction did not change after leaving the center hysteresis band")
	}

	centered := SayBubblePlacement{position: mathf.Vec2{}, isLeft: true}
	centered = centered.StabilizeDirection(farRight, true)
	if centered.isLeft {
		t.Fatal("returning to the center changed the previous direction")
	}

	farLeft := SayBubblePlacement{position: mathf.NewVec2(-9, 0), isLeft: true}
	farLeft = farLeft.StabilizeDirection(centered, true)
	if !farLeft.isLeft {
		t.Fatal("direction did not change after leaving the opposite side of the band")
	}
}

func TestNewSayBubblePlacementUsesRenderedCameraPosition(t *testing.T) {
	setupUIRendering(t)
	gdx.CameraMgr = uiRenderCamera{requestedPosition: mathf.NewVec2(300, 400)}
	placement := NewSayBubblePlacement(
		mathf.NewVec2(480, 360),
		mathf.NewVec2(30, 40),
		mathf.NewVec2(20, 30),
		StyleSay,
	)
	assertVec2Near(t, "rendered camera tail anchor", placement.position,
		mathf.NewVec2(20, 35))
}

func TestNewSayBubblePlacementFallsBackToRequestedCameraPosition(t *testing.T) {
	setupUIRendering(t)
	gdx.CameraMgr = uiFallbackRenderCamera{uiRenderCamera{
		requestedPosition: mathf.NewVec2(300, 400),
	}}
	placement := NewSayBubblePlacement(
		mathf.NewVec2(480, 360),
		mathf.NewVec2(30, 40),
		mathf.NewVec2(20, 30),
		StyleSay,
	)
	assertVec2Near(t, "requested camera tail anchor", placement.position,
		mathf.NewVec2(-270, -345))
}

func TestSayBubblePlacementEqualityTracksPlacementInputs(t *testing.T) {
	base := SayBubblePlacement{
		position:    mathf.NewVec2(1, 2),
		isLeft:      true,
		renderScale: mathf.NewVec2(1, 1),
	}
	changes := []func(*SayBubblePlacement){
		func(p *SayBubblePlacement) { p.position.X++ },
		func(p *SayBubblePlacement) { p.isLeft = false },
		func(p *SayBubblePlacement) { p.renderScale.X++ },
	}
	if !base.Equal(base) {
		t.Fatal("identical placements must compare equal")
	}
	for _, change := range changes {
		other := base
		change(&other)
		if base.Equal(other) {
			t.Fatalf("changed placement compared equal: %+v", other)
		}
	}
}

func TestSayBubbleRenderingDelegatesTextMeasurementToGodot(t *testing.T) {
	mgr := setupUIRendering(t)
	say := &UiSay{}
	say.SetId(1)
	message := "Ahhhhhhhh!!!!  keep spaces"
	placement := SayBubblePlacement{
		position:    mathf.NewVec2(5, 7),
		isLeft:      false,
		renderScale: mathf.NewVec2(2, 3),
	}

	say.UpdatePlacement(placement)
	say.UpdateContent(message, StyleSay, placement.TailOnLeft(), 42)
	if mgr.text[1] != message || mgr.bubbleTypes[1] != 1 || mgr.speechSeqs[1] != 42 {
		t.Fatalf("Godot bubble input = text %q, type %d, sequence %d", mgr.text[1], mgr.bubbleTypes[1], mgr.speechSeqs[1])
	}
	if got := mgr.positions[1]; got != mathf.NewVec2(240, 146) {
		t.Fatalf("rendered anchor = %v, want (240, 146)", got)
	}
	if mgr.scales[1] != placement.renderScale {
		t.Fatalf("rendered scale = %v, want %v", mgr.scales[1], placement.renderScale)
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

func (m *uiRenderSpy) SetSayBubbleText(id gdx.Object, bubbleType int64, text string, speechSequence int64) {
	m.SetText(id, text)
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

func (c uiRenderCamera) GetCameraPosition() mathf.Vec2 {
	if c.requestedPosition != (mathf.Vec2{}) {
		return c.requestedPosition
	}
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
	oldWidth, oldHeight := baseScreenWidth, baseScreenHeight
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
	SetBaseScreenSize(480, 360)
	t.Cleanup(func() {
		gdx.UiMgr, gdx.CameraMgr = oldUI, oldCamera
		engine.SetWindowScale(oldScale)
		SetBaseScreenSize(oldWidth, oldHeight)
		wrap.Init(engine.WaitMainThread)
	})
	return mgr
}
