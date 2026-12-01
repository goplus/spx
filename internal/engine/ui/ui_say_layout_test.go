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
}

type uiRenderCamera struct{ gdx.ICameraMgr }

func TestSayBubbleContentIsPreservedForGodot(t *testing.T) {
	message := "  Ahhhhhhhh!!!!  \nsecond line"
	content := NewSayBubbleContent(message, StyleSay)
	if content.message != message || content.style != StyleSay {
		t.Fatalf("content = %+v, want exact message and style", content)
	}
}

func TestSayBubbleLayoutResolvesAnchorDirectionAndWidthLimit(t *testing.T) {
	context := newSayBubbleLayoutContext(
		mathf.NewVec2(480, 360),
		mathf.NewVec2(480, 360),
		mathf.NewVec2(10, 20),
		mathf.NewVec2(2, 2),
		2,
		true,
	)

	say := context.NewLayout(
		mathf.NewVec2(30, 40),
		mathf.NewVec2(20, 30),
		NewSayBubbleContent("hello", StyleSay),
	)
	assertVec2Near(t, "tail anchor", say.position, mathf.NewVec2(20, 35))
	assertVec2Near(t, "say scale", say.renderScale, mathf.NewVec2(1, 1))
	if say.isLeft {
		t.Fatal("an anchor on the right half must use the right-tail template")
	}
	if say.maxTextWidth != 482 {
		t.Fatalf("say max text width = %v, want 482", say.maxTextWidth)
	}

	think := context.NewLayout(
		mathf.NewVec2(-30, 40),
		mathf.NewVec2(20, 30),
		NewSayBubbleContent("hello", StyleThink),
	)
	assertVec2Near(t, "think scale", think.renderScale, mathf.NewVec2(0.8, 0.8))
	if !think.isLeft {
		t.Fatal("an anchor on the left half must use the left-tail template")
	}
	if think.maxTextWidth != 626 {
		t.Fatalf("think max text width = %v, want 626", think.maxTextWidth)
	}
}

func TestSayBubbleLayoutClampsOnlyTheTailAnchor(t *testing.T) {
	context := newSayBubbleLayoutContext(
		mathf.NewVec2(100, 80),
		mathf.NewVec2(100, 80),
		mathf.Vec2{},
		mathf.NewVec2(1, 1),
		1,
		true,
	)
	layout := context.NewLayout(
		mathf.NewVec2(200, 300),
		mathf.NewVec2(20, 20),
		NewSayBubbleContent("hello", StyleSay),
	)
	if layout.position != mathf.NewVec2(46, 310) {
		t.Fatalf("clamped anchor = %v, want (46, 310)", layout.position)
	}
	if layout.maxTextWidth != 62 {
		t.Fatalf("max text width = %v, want 62", layout.maxTextWidth)
	}
}

func TestSayBubbleLayoutEqualityTracksRenderedInputs(t *testing.T) {
	base := SayBubbleLayout{
		position:     mathf.NewVec2(1, 2),
		isLeft:       true,
		content:      NewSayBubbleContent("hello", StyleSay),
		renderScale:  mathf.NewVec2(1, 1),
		maxTextWidth: 200,
	}
	changes := []func(*SayBubbleLayout){
		func(l *SayBubbleLayout) { l.position.X++ },
		func(l *SayBubbleLayout) { l.isLeft = false },
		func(l *SayBubbleLayout) { l.content.message = "other" },
		func(l *SayBubbleLayout) { l.content.style = StyleThink },
		func(l *SayBubbleLayout) { l.renderScale.X++ },
		func(l *SayBubbleLayout) { l.maxTextWidth++ },
	}
	if !base.Equal(base) {
		t.Fatal("identical layouts must compare equal")
	}
	for _, change := range changes {
		other := base
		change(&other)
		if base.Equal(other) {
			t.Fatalf("changed layout compared equal: %+v", other)
		}
	}
}

func TestSayBubbleRenderingDelegatesTextMeasurementToGodot(t *testing.T) {
	mgr := setupUIRendering(t)
	node := func(id gdx.Object) *UiNode { n := &UiNode{}; n.SetId(id); return n }
	say := &UiSay{variants: [4]sayNodes{
		{node(2), node(3)}, {node(4), node(5)}, {node(6), node(7)}, {node(8), node(9)},
	}}
	say.SetId(1)
	message := "Ahhhhhhhh!!!!  keep spaces"
	layout := SayBubbleLayout{
		position:     mathf.NewVec2(5, 7),
		isLeft:       false,
		content:      NewSayBubbleContent(message, StyleSay),
		renderScale:  mathf.NewVec2(2, 3),
		maxTextWidth: 123.5,
	}

	say.SetTextLayout(layout)
	if mgr.text[5] != message || mgr.maxTextWidth[5] != 123.5 {
		t.Fatalf("Godot layout input = text %q, width %v", mgr.text[5], mgr.maxTextWidth[5])
	}
	if got := mgr.positions[1]; got != mathf.NewVec2(240, 146) {
		t.Fatalf("rendered anchor = %v, want (240, 146)", got)
	}
	if mgr.scales[1] != layout.renderScale {
		t.Fatalf("rendered scale = %v, want %v", mgr.scales[1], layout.renderScale)
	}
	for id, visible := range map[gdx.Object]bool{2: false, 4: true, 6: false, 8: false} {
		if mgr.visible[id] != visible {
			t.Fatalf("variant %d visibility = %v, want %v", id, mgr.visible[id], visible)
		}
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

func (m *uiRenderSpy) SetPosition(id gdx.Object, v mathf.Vec2) { m.positions[id] = v }

func (m *uiRenderSpy) SetScale(id gdx.Object, v mathf.Vec2) { m.scales[id] = v }

func (m *uiRenderSpy) SetGlobalPosition(id gdx.Object, v mathf.Vec2) { m.positions[id] = v }

func (m *uiRenderSpy) SetSize(id gdx.Object, v mathf.Vec2) { m.sizes[id] = v }

func (m *uiRenderSpy) SetColor(id gdx.Object, v mathf.Color) { m.colors[id] = v }

func (m *uiRenderSpy) SetRotation(id gdx.Object, v float64) { m.rotations[id] = v }

func (uiRenderCamera) GetViewportRect() mathf.Rect2 {
	return mathf.Rect2{Position: mathf.NewVec2(10, 20), Size: mathf.NewVec2(480, 360)}
}

func (uiRenderCamera) GetCameraPosition() mathf.Vec2 { return mathf.NewVec2(10, 20) }

func (uiRenderCamera) GetCameraZoom() mathf.Vec2 { return mathf.NewVec2(2, 2) }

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
	oldWidth, oldHeight, oldClamp := baseScreenWidth, baseScreenHeight, clampUIPositionInScreen
	wrap.Init(func(f func()) { f() })
	mgr := &uiRenderSpy{
		askShowUiMgr: askShowUiMgr{visible: map[gdx.Object]bool{}, text: map[gdx.Object]string{}},
		positions:    map[gdx.Object]mathf.Vec2{}, scales: map[gdx.Object]mathf.Vec2{},
		sizes: map[gdx.Object]mathf.Vec2{}, colors: map[gdx.Object]mathf.Color{},
		rotations: map[gdx.Object]float64{}, maxTextWidth: map[gdx.Object]float64{},
	}
	gdx.UiMgr, gdx.CameraMgr = mgr, uiRenderCamera{}
	engine.SetWindowScale(2)
	SetBaseScreenSize(480, 360)
	ClampUIPositionInScreen(true)
	t.Cleanup(func() {
		gdx.UiMgr, gdx.CameraMgr = oldUI, oldCamera
		engine.SetWindowScale(oldScale)
		SetBaseScreenSize(oldWidth, oldHeight)
		ClampUIPositionInScreen(oldClamp)
		wrap.Init(engine.WaitMainThread)
	})
	return mgr
}
