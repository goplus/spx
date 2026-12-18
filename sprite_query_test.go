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
	"testing"

	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/core/clock"
	"github.com/goplus/spx/v4/internal/core/collision"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	internalengine "github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/internal/engine/wrap"
	pkgengine "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

// Touch geometry, targets, and scene ordering.

func TestBoundsWithoutColliderPreserveFractionalCostumeGeometry(t *testing.T) {
	sprite := newTestTransformSprite(10, 20)
	sprite.costumes = []*costume{newCostume(&coreproject.CostumeConfig{
		ImageWidth:       10.5,
		ImageHeight:      6.25,
		X:                2,
		Y:                1.5,
		BitmapResolution: 2,
	})}
	sprite.runtimeState.scale = 1.5
	sprite.transform().direction = 90
	sprite.transform().pivot = mathf.NewVec2(0.5, -0.25)
	sprite.physics().triggerCollider.Type = collision.ColliderNone

	got := sprite.bubbleBounds()
	want := mathf.Rect2{
		Position: mathf.NewVec2(7.75, 16.8125),
		Size:     mathf.NewVec2(7.875, 4.6875),
	}
	if got == nil || *got != want {
		t.Fatalf("bounds() = %v, want %v", got, want)
	}
}

func TestTouchingSpriteSyncsDirtyTransformImmediately(t *testing.T) {
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)

	mover := newTouchingTestSprite("mover", 0, 0, 1)
	target := newTouchingTestSprite("target", 10, 0, 2)

	mgr.positions[1] = mathf.NewVec2(0, 0)
	mgr.positions[2] = mathf.NewVec2(10, 0)

	mover.transform().direction = 90
	mover.Step__0(10)

	if !mover.touchingSprite(target) {
		t.Fatal("touchingSprite() = false, want true after immediate step sync")
	}
	if got := mgr.setTransformCalls[1]; got != 1 {
		t.Fatalf("SetTransform calls after first touching = %d, want 1", got)
	}
	if got := mgr.setPositionCalls[1]; got != 0 {
		t.Fatalf("SetPosition calls after first touching = %d, want 0", got)
	}
	if got := mgr.setRotationCalls[1]; got != 0 {
		t.Fatalf("SetRotation calls after first touching = %d, want 0", got)
	}
	if got := mgr.setScaleCalls[1]; got != 0 {
		t.Fatalf("SetScale calls after first touching = %d, want 0", got)
	}
	if got := mgr.setPivotCalls[1]; got != 0 {
		t.Fatalf("SetPivot calls after first touching = %d, want 0", got)
	}
	if got := mgr.setVisibleCalls[1]; got != 0 {
		t.Fatalf("SetVisible calls after first touching = %d, want 0", got)
	}

	if !mover.touchingSprite(target) {
		t.Fatal("second touchingSprite() = false, want cached proxy sync to remain valid")
	}
	if got := mgr.setTransformCalls[1]; got != 1 {
		t.Fatalf("SetTransform calls after second touching = %d, want 1", got)
	}

	buffer := internalengine.NewSpriteSyncBuffer(1)
	mover.collectProxyUpdate(buffer)
	if got := buffer.UpdateCount(); got != 0 {
		t.Fatalf("collectProxyUpdate() batched %d updates, want 0 after immediate query sync", got)
	}
}

func TestTouchingAfterMoveOnOffsetTilemap(t *testing.T) {
	game, _, _, path := newPenCanvasTilemapTestGame(t)
	game.LoadTilemap(path)
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)

	// The map spans Y = 32..80 in SPX and -80..-32 in Godot.
	receiver := newTouchingQuerySprite("receiver", 0, 0, 1)
	target := newTouchingQuerySprite("target", 0, 0, 2)
	for _, sprite := range []*touchingQuerySprite{receiver, target} {
		sprite.g = game
		sprite.visualObject.initWithSize(8, 8)
		sprite.transform().direction = 90
		sprite.SetXYpos(100, 56)
	}
	if !receiver.Touching__0(target) || !mgr.lastUsePixels {
		t.Fatal("expected a pixel collision between the overlapping sprites")
	}
	if want := mathf.NewVec2(100, 56); mgr.positions[1] != want || mgr.positions[2] != want {
		t.Fatalf("positions at query = %v and %v, want both at %v", mgr.positions[1], mgr.positions[2], want)
	}

	receiver.SetYpos(0)
	requirePosition(t, &receiver.SpriteImpl, 100, 32)
	receiver.SetYpos(100)
	requirePosition(t, &receiver.SpriteImpl, 100, 80)
}

func TestTouchingModeIsIndependentOfPhysics(t *testing.T) {
	for _, physics := range []bool{false, true} {
		for _, byShape := range []bool{false, true} {
			game, mgr, receiver, target := newTouchingPair(t, byShape)
			game.physicsEnabled = physics
			for _, query := range []func() bool{
				func() bool { return receiver.Touching__0(target) },
				func() bool { return receiver.Touching__1("target") },
			} {
				if !query() || mgr.lastUsePixels == byShape {
					t.Fatalf("physics=%v, touchByShape=%v: query pixel=%v", physics, byShape, mgr.lastUsePixels)
				}
			}
		}
	}
}

func TestShapeTouchingRequiresTriggerGeometry(t *testing.T) {
	for _, missing := range []string{"receiver", "target"} {
		for _, setup := range []string{"initial", "runtime"} {
			t.Run(missing+"/"+setup, func(t *testing.T) {
				game, mgr, receiver, target := newTouchingPair(t, true)
				game.physicsEnabled = true
				for _, sprite := range []*touchingQuerySprite{receiver, target} {
					if err := sprite.SetColliderShape(true, RectCollider, []float64{8, 8}); err != nil {
						t.Fatal(err)
					}
				}
				// Logical none skips queries even if the backend reports overlap.
				mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
				check := func(want bool) {
					t.Helper()
					before := mgr.collisionChecks
					for _, query := range []func() bool{
						func() bool { return receiver.Touching__0(target) },
						func() bool { return receiver.Touching__1("target") },
						func() bool { return target.Touching__0(receiver) },
						func() bool { return target.Touching__1("receiver") },
					} {
						if got := query(); got != want {
							t.Fatalf("touching = %v, want %v", got, want)
						}
					}
					if !want && mgr.collisionChecks != before {
						t.Fatal("none reached the native shape query")
					}
				}
				sprite := receiver
				if missing == "target" {
					sprite = target
				}
				if setup == "initial" {
					sprite.physics().initTriggerConfig(&coreproject.SpriteConfig{TriggerShapeType: "none"})
					sprite.physics().triggerCollider.initializeShape(sprite.runtimeState.proxy, true, &sprite.SpriteImpl)
				} else {
					check(true)
					if err := sprite.SetColliderShape(true, collision.ColliderNone, nil); err != nil {
						t.Fatal(err)
					}
				}
				check(false)
				sprite.SetTriggerEnabled(true)
				check(false) // Notification enablement does not create geometry.
				game.touchByShape = false
				check(true) // Pixel sensing needs no trigger shape.
				game.touchByShape = true
				if err := sprite.SetColliderShape(true, RectCollider, []float64{8, 8}); err != nil {
					t.Fatal(err)
				}
				sprite.SetTriggerEnabled(false)
				check(true) // Geometry remains queryable without notifications.
			})
		}
	}
}

func TestTouchingNameUsesVisualBoundsWithPhysics(t *testing.T) {
	game, mgr, receiver, target := newTouchingPair(t, false)
	game.physicsEnabled = true
	for _, sprite := range []*touchingQuerySprite{receiver, target} {
		sprite.costumes = []*costume{{atlas: true, frame: costumeFrame{Width: 40, Height: 40, BitmapResolution: 1}}}
		sprite.physics().triggerCollider = colliderConfig{Type: collision.ColliderRect, Params: []float64{1, 1}}
		sprite.physics().bodyCollider.Type = collision.ColliderNone
	}
	target.SetXpos(20)
	mgr.collisionResult = func(_, _ pkgengine.Object) bool { return true }
	if !receiver.Touching__1("target") || !mgr.lastUsePixels {
		t.Fatal("physics or small trigger shapes excluded an overlapping visual candidate")
	}
}

func TestSpriteSensingWithoutProxyAndInvalidTargets(t *testing.T) {
	var game Game
	if game.touchingSpriteBy(nil, "target") != nil || game.touchingSpriteBy(&SpriteImpl{}, "target") != nil {
		t.Fatal("unbound receiver participated in collision query")
	}
	sprite := newTestTransformSprite(0, 0)
	if sprite.bubbleBounds() != nil {
		t.Fatal("sprite without costume has bounds")
	}
	if sprite.touchPoint(1, 2) || sprite.touchingColor(mathf.Color{}) || sprite.touchingColors(mathf.Color{}, mathf.Color{}) || sprite.touchingSprite(newTestTransformSprite(0, 0)) || sprite.checkTouchingScreen(int(Edge), edgeAreaStage) != 0 || sprite.checkNearestTouchedBoundary(edgeAreaStage) != 0 {
		t.Fatal("unbound sprite reported a collision")
	}
	if sprite.TouchingWith(&spriteWithoutImplementation{}) {
		t.Fatal("sprite without implementation participated in sensing")
	}
	target := &cloneLimitSprite{}
	target.spriteState.isDying = true
	if sprite.TouchingWith(target) {
		t.Fatal("dying target participated in sensing")
	}
	sprite.spriteState.isDying = true
	if sprite.TouchingWith("target") {
		t.Fatal("dying receiver participated in sensing")
	}
	sprite.spriteState.isDying = false
	defer func() {
		if recover() == nil {
			t.Fatal("unsupported collision target did not panic")
		}
	}()
	sprite.TouchingWith(struct{}{})
}

func TestSpriteMouseSensingUsesWorldPointWithoutVisibilityFilter(t *testing.T) {
	game, mgr, sprite, _ := newTouchingPair(t, false)
	pointMgr := &mouseSensingSpriteMgr{touchingSyncSpriteMgr: mgr}
	pkgengine.SpriteMgr = pointMgr
	game.inputMgr.mousePos = mathf.NewVec2(12, 34)
	sprite.Hide()
	if !sprite.TouchingWith(Mouse) || pointMgr.point != mathf.NewVec2(12, 34) || pointMgr.visibleOnly {
		t.Fatalf("mouse query point=%v visibleOnly=%v", pointMgr.point, pointMgr.visibleOnly)
	}
}

func TestTouchingNameReadsCurrentState(t *testing.T) {
	game, mgr, receiver, target := newTouchingPair(t, false)
	target.SetXYpos(10, 0)
	for range 2 {
		if receiver.Touching__1("target") {
			t.Fatal("far target touched receiver")
		}
	}
	if mgr.collisionChecks != 0 {
		t.Fatalf("far target caused %d native checks", mgr.collisionChecks)
	}

	target.SetXYpos(0, 0)
	if !receiver.Touching__1("target") {
		t.Fatal("same-frame move was missed")
	}
	if got := mgr.positions[2]; got != (mathf.Vec2{}) {
		t.Fatalf("native target position = %v, want origin", got)
	}
	target.Hide()
	if receiver.Touching__1("target") {
		t.Fatal("hidden target touched receiver")
	}
	target.Show()
	if !receiver.Touching__1("target") {
		t.Fatal("same-frame show was missed")
	}
	game.scene.removeShape(&target.SpriteImpl)
	if receiver.Touching__1("target") {
		t.Fatal("removed target touched receiver")
	}
	game.scene.add(&target.SpriteImpl)
	if !receiver.Touching__1("target") {
		t.Fatal("re-added target was missed")
	}
}

func TestTouchingNameRoundsPixelOriginsBeforeCulling(t *testing.T) {
	_, mgr, receiver, target := newTouchingPair(t, false)
	receiver.runtimeState.scale = 0.01
	target.runtimeState.scale = 0.01
	mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }

	target.SetXYpos(-0.5, -0.5)
	if !receiver.Touching__1("target") {
		t.Fatal("subpixel costumes on the same sample point were culled")
	}
	if got := mgr.positions[2]; got != mathf.NewVec2(-0.5, -0.5) {
		t.Fatalf("pixel query moved the native sprite to %v", got)
	}
	target.SetXYpos(0.5, 0.5)
	if receiver.Touching__1("target") || mgr.collisionChecks != 1 {
		t.Fatal("distinct sample points should be culled before the native query")
	}

	// The native transform receives (0.5, -0.5) and samples (1, 0).
	receiver.SetXYpos(1, 0)
	target.SetXYpos(0.4999999999, -0.5000000001)
	if !receiver.Touching__0(target) || !receiver.Touching__1("target") {
		t.Fatal("name and direct queries should both reach the native sample at (1, 0)")
	}
	target.SetXYpos(float64(math.Nextafter32(0.5, 0)), 0)
	if receiver.Touching__1("target") {
		t.Fatal("the float32 immediately below 0.5 must still round to 0")
	}
}

func TestTouchingNameUsesRotatedCostume(t *testing.T) {
	_, mgr, receiver, target := newTouchingPair(t, false)
	receiver.SetXYpos(4, 0)
	target.costumes = []*costume{
		{name: "small", atlas: true, frame: costumeFrame{Width: 2, Height: 10, BitmapResolution: 1}},
		{name: "wide", atlas: true, frame: costumeFrame{Width: 10, Height: 2, BitmapResolution: 1}},
	}
	target.transform().direction = 90
	mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
	if receiver.Touching__1("target") {
		t.Fatal("unrotated narrow costume touched receiver")
	}
	target.transform().direction = 0
	target.markProxyDirty()
	if !receiver.Touching__1("target") {
		t.Fatal("rotated costume overlap was culled")
	}
	target.transform().direction = 90
	target.markProxyDirty()
	if receiver.Touching__1("target") {
		t.Fatal("unrotated costume unexpectedly touched receiver")
	}
	target.SetCostume__0("wide")
	if !receiver.Touching__1("target") {
		t.Fatal("same-frame costume enlargement was missed")
	}
	target.SetCostume__0("small")
	target.SetSize(5)
	if !receiver.Touching__1("target") {
		t.Fatal("same-frame scale change was missed")
	}
}

func TestTouchingNameUsesTriggerShape(t *testing.T) {
	_, mgr, receiver, target := newTouchingPair(t, true)
	receiver.physics().triggerCollider = colliderConfig{Type: collision.ColliderRect, Params: []float64{1, 1}}
	target.physics().triggerCollider = colliderConfig{Type: collision.ColliderRect, Params: []float64{2, 10}}
	for _, sprite := range []*touchingQuerySprite{receiver, target} {
		sprite.physics().bodyCollider = colliderConfig{Type: collision.ColliderRect, Params: []float64{1, 1}}
	}
	receiver.SetXYpos(4, 0)
	target.transform().direction = 90
	mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
	if receiver.Touching__1("target") {
		t.Fatal("unrotated trigger touched receiver")
	}
	target.transform().direction = 0
	target.markProxyDirty()
	if !receiver.Touching__1("target") {
		t.Fatal("rotated trigger overlap was culled")
	}
	target.physics().triggerCollider = colliderConfig{
		Type:   collision.ColliderPolygon,
		Params: []float64{-5, -1, 5, -1, 0, 1},
	}
	target.transform().direction = 90
	target.markProxyDirty()
	if !receiver.Touching__1("target") {
		t.Fatal("polygon overlap was culled")
	}
}

func TestTouchingNameIncludesAutoTriggerPadding(t *testing.T) {
	for _, tc := range []struct {
		name           string
		scale, heading float64
		style          RotationStyle
	}{
		{"unrotated", 1, 90, Normal},
		{"scaled and rotated", 2, 45, Normal},
		{"left right", 2, -45, LeftRight},
		{"no rotation", 0.5, 45, None},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, mgr, receiver, target := newTouchingPair(t, true)
			for _, sprite := range []*touchingQuerySprite{receiver, target} {
				sprite.runtimeState.scale = tc.scale
				sprite.transform().direction = tc.heading
				sprite.transform().rotationStyle = tc.style
				sprite.physics().triggerCollider.Params = []float64{1 + TriggerExtraPixel, 1 + TriggerExtraPixel}
			}
			bounds := target.fenceBounds()
			if bounds == nil {
				t.Fatal("missing render bounds")
			}
			rotation, _, _ := renderRotationAndFlip(&target.SpriteImpl)
			sin, cos := math.Sincos(toRadian(rotation))
			padding := TriggerExtraPixel * tc.scale * (math.Abs(sin) + math.Abs(cos))
			// Rendered costumes are apart, but their inflated trigger boxes overlap.
			target.SetXYpos(bounds.Size.X+padding*0.9, 0)
			mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
			if !receiver.Touching__0(target) || !receiver.Touching__1("target") {
				t.Fatal("auto-trigger overlap was culled")
			}
			checks := mgr.collisionChecks
			target.SetXYpos(bounds.Size.X+padding+1, 0)
			if receiver.Touching__1("target") || mgr.collisionChecks != checks {
				t.Fatal("separated auto triggers were not culled")
			}
		})
	}
}

func TestTouchingNameUsesCurrentAutoTriggerBounds(t *testing.T) {
	t.Run("explicit shape and pivot", func(t *testing.T) {
		_, mgr, receiver, target := newTouchingPair(t, true)
		receiver.physics().triggerCollider.Params = []float64{3, 3}
		target.physics().triggerCollider.Params = []float64{3, 3}
		receiver.SetXYpos(100, 0)
		target.transform().direction = 90
		target.SetColliderPivot(true, 100, 0)
		mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
		if !receiver.Touching__1("target") {
			t.Fatal("explicit auto-trigger pivot was culled")
		}
		target.SetColliderPivot(true, 0, 0)
		shape, _ := target.ColliderShape(true)
		if err := target.SetColliderShape(true, shape, []float64{220, 3}); err != nil {
			t.Fatal(err)
		}
		if !receiver.Touching__1("target") {
			t.Fatal("explicit auto-trigger dimensions were culled")
		}
	})
	t.Run("pending costume refresh", func(t *testing.T) {
		_, mgr, receiver, target := newTouchingPair(t, true)
		receiver.physics().triggerCollider.Params = []float64{3, 3}
		target.physics().triggerCollider.Params = []float64{3, 3}
		target.costumes = []*costume{
			{name: "small", atlas: true, frame: newSizedCostumeFrame(1, 1)},
			{name: "wide", atlas: true, frame: newSizedCostumeFrame(40, 1)},
		}
		target.transform().direction = 90
		target.SetXYpos(20, 0)
		mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
		if receiver.Touching__1("target") {
			t.Fatal("small trigger touched receiver")
		}
		target.SetCostume__0("wide")
		if !receiver.Touching__1("target") {
			t.Fatal("same-frame auto-trigger enlargement was culled")
		}
	})
}

func TestTouchingNameFallsBackWithoutCostume(t *testing.T) {
	for _, tc := range []struct {
		name         string
		breakCostume func(*touchingQuerySprite)
	}{
		{"missing", func(sp *touchingQuerySprite) { sp.costumes = nil }},
		{"negative index", func(sp *touchingQuerySprite) { sp.costumeIndex = -1 }},
		{"past end", func(sp *touchingQuerySprite) { sp.costumeIndex = len(sp.costumes) }},
		{"nil costume", func(sp *touchingQuerySprite) { sp.costumes[0] = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, mgr, receiver, target := newTouchingPair(t, true)
			target.physics().triggerCollider = colliderConfig{Type: collision.ColliderRect, Params: []float64{2, 2}}
			target.runtimeState.isCostumeDirty = false
			tc.breakCostume(target)
			mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
			if _, bounded := target.touchBounds(false); bounded {
				t.Fatal("invalid costume produced a query bound")
			}
			if !receiver.Touching__1("target") {
				t.Fatal("native collision fallback was skipped")
			}
		})
	}
}

func TestTriggerQueryBoundsRespectRotationStyle(t *testing.T) {
	sp := newTouchingQuerySprite("target", 100, 50, 2)
	sp.runtimeState.scale = 2
	sp.physics().triggerCollider = colliderConfig{
		Type:   collision.ColliderRect,
		Pivot:  mathf.NewVec2(10, 2),
		Params: []float64{2, 4},
	}
	for _, tc := range []struct {
		name  string
		style RotationStyle
		want  collision.AABB
	}{
		{"left right", LeftRight, collision.AABB{MinX: 78, MinY: 50, MaxX: 82, MaxY: 58}},
		{"none", None, collision.AABB{MinX: 118, MinY: 50, MaxX: 122, MaxY: 58}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sp.transform().rotationStyle = tc.style
			sp.transform().direction = -30
			got, bounded := sp.touchBounds(false)
			if !bounded || got != tc.want {
				t.Fatalf("trigger query bounds = %+v, %t; want %+v, true", got, bounded, tc.want)
			}
		})
	}
}

func TestTouchingNameUsesMinimumCircleRadius(t *testing.T) {
	for _, tc := range []struct {
		name          string
		radius, scale float64
	}{
		{"small radius", 0.001, 1},
		{"small scale", 1, 0.001},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, mgr, receiver, target := newTouchingPair(t, true)
			for _, sp := range []*touchingQuerySprite{receiver, target} {
				sp.physics().triggerCollider = colliderConfig{Type: collision.ColliderCircle, Params: []float64{tc.radius}}
				sp.runtimeState.scale = tc.scale
			}
			target.SetXYpos(0.015, 0)
			mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
			if !receiver.Touching__1("target") {
				t.Fatal("minimum-radius circle overlap was culled")
			}
		})
	}
}

func TestTouchBoundsGeometryEdgeCases(t *testing.T) {
	_, _, receiver, _ := newTouchingPair(t, true)
	sprite := &receiver.SpriteImpl
	for _, cfg := range []colliderConfig{
		{Type: collision.ColliderRect, Params: []float64{0, 1}},
		{Type: collision.ColliderCircle, Params: []float64{0}},
		{Type: collision.ColliderPolygon, Params: []float64{0, 0, 1, 1}},
		{Type: collision.ColliderPolygon, Params: []float64{0, 0, 1, 1, 2, 2, 3}},
	} {
		sprite.physics().triggerCollider = cfg
		if _, bounded := sprite.touchBounds(false); bounded {
			t.Errorf("invalid geometry %v produced usable bounds", cfg)
		}
	}
	sprite.physics().triggerCollider = colliderConfig{Type: collision.ColliderCapsule, Params: []float64{3, 2}}
	sprite.runtimeState.scale = 1
	sprite.transform().direction = 90
	box, bounded := sprite.touchBounds(false)
	if !bounded || box != (collision.AABB{MinX: -3, MinY: -3, MaxX: 3, MaxY: 3}) {
		t.Fatalf("short capsule bounds = %v, %v, want diameter-sized square", box, bounded)
	}
	sprite.costumes = nil
	if _, bounded := sprite.touchBounds(true); bounded {
		t.Fatal("pixel bounds without costume should be unavailable")
	}
}

func TestTouchingNameSeesCloneImmediately(t *testing.T) {
	game, mgr, receiver, target := newTouchingPair(t, false)
	target.SetXYpos(20, 0)
	clone := newTouchingQuerySprite("target", 0, 0, 3)
	clone.g = game
	clone.spriteState.cloned = true
	mgr.positions[3] = mathf.NewVec2(0, 0)
	game.scene.add(&clone.SpriteImpl)
	if !receiver.Touching__1("target") {
		t.Fatal("new clone was missed")
	}
	game.scene.removeShape(&clone.SpriteImpl)
	if receiver.Touching__1("target") {
		t.Fatal("removed clone still touched receiver")
	}
}

func TestTouchingNameFollowsShapeOrder(t *testing.T) {
	game, mgr, receiver, target := newTouchingPair(t, false)
	mgr.collisionResult = func(pkgengine.Object, pkgengine.Object) bool { return true }
	first := func(want *SpriteImpl) {
		t.Helper()
		if got := game.touchingSpriteBy(&receiver.SpriteImpl, "target"); got != want {
			t.Fatalf("first touching sprite = %p, want %p", got, want)
		}
	}
	first(&target.SpriteImpl)
	clone := newTouchingQuerySprite("target", 0, 0, 3)
	clone.g = game
	clone.spriteState.cloned = true
	game.scene.addClonedShape(&target.SpriteImpl, &clone.SpriteImpl)
	first(&clone.SpriteImpl)
	game.scene.activateShape(&clone.SpriteImpl)
	first(&target.SpriteImpl)
	game.scene.goBackLayers(&target.SpriteImpl, -1)
	first(&clone.SpriteImpl)
	game.scene.removeShape(&target.SpriteImpl)
	first(&clone.SpriteImpl)
	game.scene.init()
	if game.scene.named != nil {
		t.Fatal("scene reset retained the name index")
	}
	first(nil)
	game.scene.spritesNamed("missing-a")
	game.scene.spritesNamed("missing-b")
	if game.scene.named != nil {
		t.Fatal("empty scene allocated a name index")
	}
}

func BenchmarkTouchingName(b *testing.B) {
	for _, tc := range []struct {
		name    string
		start   int
		rebuild bool
	}{
		{"none", 300, false},
		{"first", 0, false},
		{"last", 299, false},
		{"all", -1, false},
		{"none/rebuild", 300, true},
		{"last/rebuild", 299, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			mgr := newTouchingSyncSpriteMgr()
			installTouchingSyncSpriteMgr(b, mgr)
			game := &Game{}
			game.scene.init()
			receiver := newTouchingQuerySprite("receiver", 0, 0, 1)
			receiver.g = game
			game.scene.add(&receiver.SpriteImpl)
			mgr.positions[1] = mathf.NewVec2(0, 0)
			for i := range 300 {
				name := "other"
				if i == tc.start || tc.start == -1 {
					name = "target"
				}
				target := newTouchingQuerySprite(name, float64(1000+i*10), 0, int64(i+2))
				target.g = game
				game.scene.add(&target.SpriteImpl)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if tc.rebuild {
					clear(game.scene.named)
				}
				if receiver.Touching__1("target") {
					b.Fatal("unexpected collision")
				}
			}
		})
	}
}

type mouseSensingSpriteMgr struct {
	*touchingSyncSpriteMgr
	point       mathf.Vec2
	visibleOnly bool
}

func (m *mouseSensingSpriteMgr) CheckCollisionWithPoint(_ pkgengine.Object, p mathf.Vec2, visibleOnly bool) bool {
	m.point = p
	m.visibleOnly = visibleOnly
	return true
}

// Pending clone sensing, visibility leases, and cleanup.

func TestPendingCloneSensingIsIndependentFromRenderPublication(t *testing.T) {
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)

	receiver := newTouchingQuerySprite("receiver", 0, 0, 1)
	target := newTouchingQuerySprite("target", 0, 0, 2)
	mgr.positions[1] = mathf.NewVec2(0, 0)
	mgr.positions[2] = mathf.NewVec2(0, 0)

	target.beginCloneProxyPublication()
	mgr.visible[2] = false
	if !receiver.Touching__0(target) {
		t.Fatal("published sprite could not sense a logically visible pending clone")
	}
	if mgr.visible[2] {
		t.Fatal("pending target remained render-visible after sensing")
	}
	if mgr.collisionChecks != 1 {
		t.Fatalf("pending target collision checks = %d, want 1", mgr.collisionChecks)
	}

	target.proxyPublication = nil
	mgr.visible[2] = true
	receiver.beginCloneProxyPublication()
	receiver.proxyPublication.pendingBatch.Store(new(coroutine.Batch))
	mgr.visible[1] = false
	visibilityCalls := mgr.setVisibleCalls[1]
	if !receiver.Touching__0(target) {
		t.Fatal("pending clone could not sense a published sprite")
	}
	if mgr.visible[1] {
		t.Fatal("pending clone remained natively visible after sensing")
	}
	if got := mgr.setVisibleCalls[1] - visibilityCalls; got != 2 {
		t.Fatalf("pending sensing visibility calls = %d, want one show and one restore", got)
	}
	if receiver.proxyPublication.state.Load() != cloneProxyPending {
		t.Fatal("sensing advanced clone publication before the render pass")
	}
}

func TestPendingCloneSensingByNameIsIndependentFromRenderPublication(t *testing.T) {
	_, mgr, receiver, target := newTouchingPair(t, false)

	target.beginCloneProxyPublication()
	mgr.visible[2] = false
	if !receiver.Touching__1("target") {
		t.Fatal("named sensing could not observe a logically visible pending clone")
	}
	if mgr.visible[2] {
		t.Fatal("pending named target remained render-visible after sensing")
	}
	if mgr.collisionChecks != 1 {
		t.Fatalf("pending named target collision checks = %d, want 1", mgr.collisionChecks)
	}

	target.proxyPublication = nil
	mgr.visible[2] = true
	receiver.beginCloneProxyPublication()
	mgr.visible[1] = false
	if !receiver.Touching__1("target") {
		t.Fatal("pending clone could not sense a published named target")
	}
}

func TestLogicallyHiddenPendingCloneDoesNotAcquireSensingVisibility(t *testing.T) {
	mgr, receiver, target := newPendingCloneSensingPair(t)
	receiver.spriteState.isVisible = false

	if receiver.Touching__0(target) {
		t.Fatal("logically hidden pending clone participated in sensing")
	}
	if got := mgr.setVisibleCalls[1]; got != 0 {
		t.Fatalf("hidden pending clone visibility calls = %d, want 0", got)
	}
	if mgr.collisionChecks != 0 {
		t.Fatalf("hidden pending clone collision checks = %d, want 0", mgr.collisionChecks)
	}
}

func TestPendingCloneSensingVisibilityLeaseIsReentrant(t *testing.T) {
	mgr, receiver, target := newPendingCloneSensingPair(t)

	var nestedTouching bool
	var hiddenBeforeOuterQueryReturned bool
	mgr.onCollision = func() {
		// Exercise the nested query-sync path: SetTransform must retain the
		// visibility owned by the outer lease.
		receiver.markProxyDirty()
		nestedTouching = receiver.Touching__0(target)
		hiddenBeforeOuterQueryReturned = !mgr.visible[1]
	}
	if !receiver.Touching__0(target) {
		t.Fatal("outer pending-clone sensing query returned false")
	}
	if !nestedTouching {
		t.Fatal("nested pending-clone sensing query returned false")
	}
	if hiddenBeforeOuterQueryReturned {
		t.Fatal("nested query released the outer visibility lease")
	}
	if mgr.visible[1] {
		t.Fatal("outer query did not restore pending clone visibility")
	}
	if got := mgr.setVisibleCalls[1]; got != 2 {
		t.Fatalf("nested sensing visibility calls = %d, want one show and one restore", got)
	}
	if mgr.collisionChecks != 2 {
		t.Fatalf("nested collision checks = %d, want 2", mgr.collisionChecks)
	}
}

func TestPendingCloneSensingShowPanicRestoresLease(t *testing.T) {
	mgr, receiver, target := newPendingCloneSensingPair(t)
	mgr.panicVisibleTrue = "temporary sensing show failed"

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		receiver.Touching__0(target)
	}()
	if recovered != "temporary sensing show failed" {
		t.Fatalf("sensing panic = %v, want original show failure", recovered)
	}
	if mgr.visible[1] {
		t.Fatal("pending clone remained visible after partial show failure")
	}
	if got := receiver.proxyPublication.sensingVisibilityLeases.Load(); got != 0 {
		t.Fatalf("visibility leases after show failure = %d, want 0", got)
	}
	if !receiver.Touching__0(target) {
		t.Fatal("sensing lease did not recover after show failure")
	}
}

func TestPendingCloneSensingQueryPanicPreservesFailureAndRestoresVisibility(t *testing.T) {
	mgr, receiver, target := newPendingCloneSensingPair(t)
	mgr.panicCollision = "sensing query failed"
	mgr.panicVisibleFalse = "sensing visibility restore failed"

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		receiver.Touching__0(target)
	}()
	if recovered != "sensing query failed" {
		t.Fatalf("sensing panic = %v, want query failure", recovered)
	}
	if mgr.visible[1] {
		t.Fatal("pending clone remained visible after query failure")
	}
	if mgr.panicVisibleFalse != nil {
		t.Fatal("query failure skipped visibility restoration")
	}
	if got := receiver.proxyPublication.sensingVisibilityLeases.Load(); got != 0 {
		t.Fatalf("visibility leases after query failure = %d, want 0", got)
	}
}

func TestShortLivedGroundClonesRemainTouchableAcrossFrames(t *testing.T) {
	for _, front := range []string{"Player", "Ground"} {
		t.Run(front+"InFront", func(t *testing.T) {
			currentScheduler, game := setupRuntimeEventGame(t)
			game.scene.init()
			game.displayState.WorldWidth, game.displayState.WorldHeight = 480, 360
			mgr := &cloneCollisionSpriteMgr{
				spyCloneSpriteMgr: setupCloneSpriteMgr(t),
				visible:           make(map[pkgengine.Object]bool),
				ghost:             make(map[pkgengine.Object]float64),
			}
			pkgengine.SpriteMgr = mgr
			clock.Start()

			ground := newCloneLimitSprite(game, "Ground")
			player := newCloneLimitSprite(game, "Player")
			if front == "Ground" {
				game.scene.items[0], game.scene.items[1] = game.scene.items[1], game.scene.items[0]
			}
			for _, sprite := range []*cloneLimitSprite{ground, player} {
				sprite.runtimeState.scale = 1
				sprite.Show()
				sprite.initRuntimeProxy()
			}
			player.SetXYpos(100, 0)
			if player.Touching__1("Ground") {
				t.Fatal("the original Ground must not overlap Player")
			}

			created, deleted := 0, 0
			ground.onClone = func(clone *cloneLimitSprite) {
				clone.SetXYpos(100, 0)
				clone.SetGraphicEffect(GhostEffect, 100)
				created++
				game.Wait(0.01)
				deleted++
				clone.DeleteThisClone()
			}
			ground.OnStart(func() { ground.Clone__0() })
			ground.OnStart(func() { Forever(func() { ground.Clone__0() }) })
			var samples, missedFrames []int64
			player.OnStart(func() {
				Forever(func() {
					frame := clock.Frame()
					touching := player.Touching__1("Ground")
					if frame > 0 {
						samples = append(samples, frame)
						if !touching {
							missedFrames = append(missedFrames, frame)
						}
					}
					internalengine.RequestRedraw()
				})
			})

			game.handleEvent(&eventStart{generation: game.lifecycle.generation()})
			const frames = 12
			for range frames {
				currentScheduler.Update()
				flushCloneProxyUpdates(game)
				clock.Update(1.0/30, 30)
			}
			if len(samples) != frames-1 {
				t.Fatalf("collision samples = %v, want one per frame after startup", samples)
			}
			if len(missedFrames) != 0 {
				t.Errorf("Player missed Ground clones at frames %v", missedFrames)
			}
			if created < frames || deleted < frames-1 {
				t.Errorf("created/deleted clones = %d/%d, want continuous replacement", created, deleted)
			}
			if !mgr.sensedGhost {
				t.Error("collision queries never sensed a clone with GhostEffect 100")
			}
		})
	}
}

func TestPendingCloneSensingReportsCleanupFailureAndDoubleRelease(t *testing.T) {
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)
	sprite := newTouchingQuerySprite("receiver", 0, 0, 1)
	sprite.beginCloneProxyPublication()
	mgr.panicVisibleFalse = "cleanup failure"
	failure := capturePendingCloneSensingPanic(func() { withPendingCloneSensingVisibility([]*SpriteImpl{&sprite.SpriteImpl}, func() {}) })
	if failure != "cleanup failure" || sprite.proxyPublication.sensingVisibilityLeases.Load() != 0 {
		t.Fatalf("cleanup failure=%v leases=%d", failure, sprite.proxyPublication.sensingVisibilityLeases.Load())
	}
	failure = capturePendingCloneSensingPanic(func() {
		releasePendingCloneSensingVisibility(pendingCloneSensingVisibilityLease{sprite: &sprite.SpriteImpl, publication: sprite.proxyPublication, proxy: sprite.runtimeState.proxy})
	})
	if failure != "spx: negative pending clone sensing visibility lease count" {
		t.Fatalf("double release failure=%v", failure)
	}
}

type cloneCollisionSpriteMgr struct {
	*spyCloneSpriteMgr
	visible     map[pkgengine.Object]bool
	ghost       map[pkgengine.Object]float64
	sensedGhost bool
}

func (m *cloneCollisionSpriteMgr) SetVisible(id pkgengine.Object, visible bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.visible[id] = visible
}

func (m *cloneCollisionSpriteMgr) SetTransform(id pkgengine.Object, _ mathf.Vec2, _ float64, _ mathf.Vec2, visible bool, _ mathf.Vec2) {
	m.SetVisible(id, visible)
}

func (m *cloneCollisionSpriteMgr) SetMaterialParams(id pkgengine.Object, effect string, amount float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if effect == GhostEffect.String() {
		m.ghost[id] = amount
	}
}

func (m *cloneCollisionSpriteMgr) BatchUpdateTransforms(buffer []float32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	idx := 2
	for range int(buffer[0]) {
		m.visible[pkgengine.Object(buffer[idx])] = buffer[idx+internalengine.SyncFieldsPerSprite-1] != 0
		idx += internalengine.SyncFieldsPerSprite
	}
	for range int(buffer[1]) {
		id := pkgengine.Object(buffer[idx])
		delete(m.visible, id)
		delete(m.ghost, id)
		idx++
	}
}

func (m *cloneCollisionSpriteMgr) CheckCollisionWithSprite(a, b pkgengine.Object, _ float64, _ bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Broad phase checked overlap; ghost does not affect sensing.
	if !m.visible[a] || !m.visible[b] {
		return false
	}
	if m.ghost[a] == 1 || m.ghost[b] == 1 {
		m.sensedGhost = true
	}
	return true
}

func newPendingCloneSensingPair(t *testing.T) (*touchingSyncSpriteMgr, *touchingQuerySprite, *touchingQuerySprite) {
	t.Helper()
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)
	receiver := newTouchingQuerySprite("receiver", 0, 0, 1)
	target := newTouchingQuerySprite("target", 0, 0, 2)
	receiver.beginCloneProxyPublication()
	mgr.positions[1] = mathf.NewVec2(0, 0)
	mgr.positions[2] = mathf.NewVec2(0, 0)
	mgr.visible[1] = false
	return mgr, receiver, target
}

// Color queries and immediate scene synchronization.

func TestTouchingColorSyncsDirtyCostumeImmediately(t *testing.T) {
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)

	sprite := newTouchingTestSprite("mover", 0, 0, 1)
	sprite.costumes = []*costume{
		{name: "idle", path: "idle.png", frame: costumeFrame{BitmapResolution: 1, Width: 1, Height: 1}},
		{name: "hit", path: "hit.png", frame: costumeFrame{BitmapResolution: 1, Width: 1, Height: 1}},
	}
	sprite.costumeIndex = 0
	sprite.runtimeState.isCostumeDirty = false
	sprite.runtimeState.isAnimating = false

	mgr.texturePaths[1] = internalengine.ToAssetPath("idle.png")
	mgr.expectedTexturePaths[1] = internalengine.ToAssetPath("hit.png")

	sprite.SetCostume__0("hit")

	if !sprite.touchingColor(mathf.Color{}) {
		t.Fatal("touchingColor() = false, want true after immediate costume sync")
	}
	if got := mgr.setTextureCalls[1]; got != 1 {
		t.Fatalf("SetTexture calls after first touchingColor = %d, want 1", got)
	}
	if got := mgr.checkedTexturePaths[1]; got != internalengine.ToAssetPath("hit.png") {
		t.Fatalf("collision used texture %q, want %q", got, internalengine.ToAssetPath("hit.png"))
	}
	if sprite.runtimeState.isCostumeDirty {
		t.Fatal("runtimeState.isCostumeDirty = true, want false after immediate query sync")
	}

	if !sprite.touchingColor(mathf.Color{}) {
		t.Fatal("second touchingColor() = false, want synced costume to remain valid")
	}
	if got := mgr.setTextureCalls[1]; got != 1 {
		t.Fatalf("SetTexture calls after second touchingColor = %d, want 1", got)
	}
}

func TestTouchingColorSyncsDirtySceneSpritesImmediately(t *testing.T) {
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)

	game := &Game{}
	game.displayState.WorldWidth = 480
	game.displayState.WorldHeight = 360
	game.scene.init()
	receiver := newTouchingTestSprite("receiver", 0, 0, 1)
	target := newTouchingTestSprite("target", 0, 0, 2)
	receiver.g = game
	target.g = game
	game.scene.add(receiver)
	game.scene.add(target)
	mgr.positions[1] = mathf.NewVec2(0, 0)
	mgr.positions[2] = mathf.NewVec2(0, 0)

	target.SetXpos(42)
	var queriedTargetPosition mathf.Vec2
	mgr.onColorCollision = func() {
		queriedTargetPosition = mgr.positions[2]
	}
	receiver.touchingColor(mathf.Color{})

	if queriedTargetPosition != (mathf.Vec2{X: 42, Y: 0}) {
		t.Fatalf("color query saw target at %v, want (42,0)", queriedTargetPosition)
	}
	firstTargetSyncs := mgr.setTransformCalls[2]
	receiver.touchingColor(mathf.Color{})
	if got := mgr.setTransformCalls[2]; got != firstTargetSyncs {
		t.Fatalf("unchanged target was synchronized %d extra times, want 0", got-firstTargetSyncs)
	}
	target.SetXpos(84)
	receiver.touchingColor(mathf.Color{})
	if got := mgr.positions[2]; got != (mathf.Vec2{X: 84, Y: 0}) {
		t.Fatalf("second color query saw target at %v, want (84,0)", got)
	}
	target.setLayer(7)
	receiver.touchingColor(mathf.Color{})
	if target.runtimeState.isLayerDirty {
		t.Fatal("color query did not synchronize the target's dirty layer")
	}
}

func TestTouchingColorSyncsDirtyTransientOwnerImmediately(t *testing.T) {
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)

	game := &Game{}
	game.displayState.WorldWidth = 480
	game.displayState.WorldHeight = 360
	game.scene.init()
	owner := newTouchingTestSprite("owner", 0, 0, 1)
	owner.SetXpos(42)
	owner.g = game
	mgr.positions[1] = mathf.NewVec2(0, 0)

	owner.touchingColor(mathf.Color{})

	if got := mgr.positions[1]; got != (mathf.Vec2{X: 42, Y: 0}) {
		t.Fatalf("color query saw transient owner at %v, want (42,0)", got)
	}
	if got := mgr.setTransformCalls[1]; got != 1 {
		t.Fatalf("transient owner was synchronized %d times, want 1", got)
	}
}

func TestHiddenColorQueriesSyncDeferredCostume(t *testing.T) {
	tests := []struct {
		name  string
		query func(*SpriteImpl) bool
	}{
		{name: "color", query: func(sprite *SpriteImpl) bool {
			return sprite.touchingColor(mathf.Color{})
		}},
		{name: "colors", query: func(sprite *SpriteImpl) bool {
			return sprite.touchingColors(mathf.Color{}, mathf.Color{})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sprite, _, mgr := setupPreparedResourceSync(t)
			game := sprite.g
			flush := func() { game.flushSpriteProxyChanges(game.scene.items) }
			flush()
			sprite.Hide()
			flush()
			sprite.SetCostume__0("costume1")
			flush()
			if !sprite.runtimeState.isCostumeDirty || sprite.needsProxyUpdate() || len(game.scene.proxies.dirtySprites) != 0 {
				t.Fatal("hidden frame did not leave only the deferred costume pending")
			}
			mgr.expectedTexturePaths[1] = internalengine.ToAssetPath(sprite.costumes[1].path)

			if !tt.query(sprite) {
				t.Fatal("color query used the stale hidden costume")
			}
			requirePreparedResource(t, sprite, mgr, 1, 1.5)
			if sprite.runtimeState.isCostumeDirty || sprite.needsProxyUpdate() {
				t.Fatal("color query did not finish the deferred costume synchronization")
			}
		})
	}
}

func TestColorQueryIncludesReentrantSceneChanges(t *testing.T) {
	sprite, later, mgr := setupPreparedResourceSync(t)
	game := sprite.g
	game.flushSpriteProxyChanges(game.scene.items)
	sprite.SetXpos(42)
	later.runtimeState.isCostumeDirty = true
	later.markProxyDirty()
	later.runtimeState.proxy.OnFramesSetChangedEvent.Subscribe(func() {
		sprite.SetXpos(84)
	})
	var queriedPosition mathf.Vec2
	mgr.onColorCollision = func() {
		queriedPosition = mgr.positions[1]
	}

	later.touchingColor(mathf.Color{})

	if queriedPosition != (mathf.Vec2{X: 84, Y: 20}) {
		t.Fatalf("color query saw reentrant position %v, want (84,20)", queriedPosition)
	}
	if len(game.scene.proxies.dirtySprites) != 0 || sprite.needsProxyUpdate() {
		t.Fatal("color query left the reentrant scene change pending")
	}
}

func TestTouchingColorUsesConfiguredThreshold(t *testing.T) {
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)
	sprite := newTouchingTestSprite("sensor", 0, 0, 1)

	result := true
	mgr.colorQueryResult = &result
	if !sprite.touchingColor(mathf.NewColorRGB(1, 0, 0)) {
		t.Fatal("touchingColor() = false, want the configured query result")
	}
	if got := mgr.lastColorThreshold; math.Abs(got-0.035) > 1e-12 {
		t.Fatalf("color threshold = %v, want 0.035", got)
	}
	if got := mgr.lastAlphaThreshold; math.Abs(got-alphaThreshold) > 1e-12 {
		t.Fatalf("alpha threshold = %v, want %v", got, alphaThreshold)
	}
}

// Shared fixtures.

type touchingSyncSpriteMgr struct {
	wrap.SpriteMgrImpl
	positions               map[pkgengine.Object]mathf.Vec2
	visible                 map[pkgengine.Object]bool
	texturePaths            map[pkgengine.Object]string
	expectedTexturePaths    map[pkgengine.Object]string
	checkedTexturePaths     map[pkgengine.Object]string
	setTransformCalls       map[pkgengine.Object]int
	setPositionCalls        map[pkgengine.Object]int
	setRotationCalls        map[pkgengine.Object]int
	setScaleCalls           map[pkgengine.Object]int
	setPivotCalls           map[pkgengine.Object]int
	setVisibleCalls         map[pkgengine.Object]int
	setTextureCalls         map[pkgengine.Object]int
	setTextureAtlasCalls    map[pkgengine.Object]int
	setRenderScaleCalls     map[pkgengine.Object]int
	setTextureDirectCalls   map[pkgengine.Object]int
	setTextureAtlasPathByID map[pkgengine.Object]string
	collisionChecks         int
	lastUsePixels           bool
	onCollision             func()
	collisionResult         func(pkgengine.Object, pkgengine.Object) bool
	onColorCollision        func()
	lastColorThreshold      float64
	lastAlphaThreshold      float64
	colorQueryResult        *bool
	panicVisibleTrue        any
	panicVisibleFalse       any
	panicCollision          any
}

func (s *touchingSyncSpriteMgr) SetTransform(
	obj pkgengine.Object,
	pos mathf.Vec2,
	rot float64,
	scale mathf.Vec2,
	visible bool,
	pivot mathf.Vec2,
) {
	s.positions[obj] = pos
	s.visible[obj] = visible
	s.setTransformCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetPosition(obj pkgengine.Object, pos mathf.Vec2) {
	s.positions[obj] = pos
	s.setPositionCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetRotation(obj pkgengine.Object, rot float64) {
	s.setRotationCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetScale(obj pkgengine.Object, scale mathf.Vec2) {
	s.setScaleCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetPivot(obj pkgengine.Object, pivot mathf.Vec2) {
	s.setPivotCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetVisible(obj pkgengine.Object, visible bool) {
	s.visible[obj] = visible
	s.setVisibleCalls[obj]++
	if visible && s.panicVisibleTrue != nil {
		failure := s.panicVisibleTrue
		s.panicVisibleTrue = nil
		panic(failure)
	}
	if !visible && s.panicVisibleFalse != nil {
		failure := s.panicVisibleFalse
		s.panicVisibleFalse = nil
		panic(failure)
	}
}

func (s *touchingSyncSpriteMgr) SetTexture(obj pkgengine.Object, path string) {
	s.texturePaths[obj] = path
	s.setTextureCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetTextureAtlas(obj pkgengine.Object, path string, rect2 mathf.Rect2) {
	s.texturePaths[obj] = path
	s.setTextureAtlasPathByID[obj] = path
	s.setTextureAtlasCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetTextureDirect(obj pkgengine.Object, path string) {
	s.texturePaths[obj] = path
	s.setTextureDirectCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetRenderScale(obj pkgengine.Object, scale mathf.Vec2) {
	s.setRenderScaleCalls[obj]++
}

func (s *touchingSyncSpriteMgr) SetMaterialShader(obj pkgengine.Object, path string) {}

func (s *touchingSyncSpriteMgr) SetZIndex(pkgengine.Object, int64) {}

func (s *touchingSyncSpriteMgr) SetMaterialParamsVec(pkgengine.Object, string, float64, float64, float64, float64) {
}

func (s *touchingSyncSpriteMgr) ClearColliderShape(pkgengine.Object, bool) {}

func (s *touchingSyncSpriteMgr) SetTriggerEnabled(pkgengine.Object, bool) {}

func (s *touchingSyncSpriteMgr) SetTriggerRect(pkgengine.Object, mathf.Vec2, mathf.Vec2) {}

func (s *touchingSyncSpriteMgr) SetAutoTriggerRect(pkgengine.Object, mathf.Vec2, mathf.Vec2, float64) {
}

func (s *touchingSyncSpriteMgr) SetCollisionEnabled(pkgengine.Object, bool) {}

func (s *touchingSyncSpriteMgr) SetMaterialParamsVec4(obj pkgengine.Object, effect string, vec4 mathf.Vec4) {
}

func (s *touchingSyncSpriteMgr) CheckCollisionWithSprite(obj, objB pkgengine.Object, alphaThreshold float64, usePixels bool) bool {
	s.collisionChecks++
	s.lastUsePixels = usePixels
	if call := s.onCollision; call != nil {
		s.onCollision = nil
		call()
	}
	if s.panicCollision != nil {
		failure := s.panicCollision
		s.panicCollision = nil
		panic(failure)
	}
	if !s.visible[obj] || !s.visible[objB] {
		return false
	}
	if s.collisionResult != nil {
		return s.collisionResult(obj, objB)
	}
	a, b := s.positions[obj], s.positions[objB]
	return math.Abs(a.X-b.X) < 1e-9 && math.Abs(a.Y-b.Y) < 1e-9
}

func (s *touchingSyncSpriteMgr) CheckCollisionByColor(obj pkgengine.Object, color mathf.Color, colorThreshold, alphaThreshold float64) bool {
	if s.onColorCollision != nil {
		s.onColorCollision()
	}
	s.lastColorThreshold = colorThreshold
	s.lastAlphaThreshold = alphaThreshold
	s.checkedTexturePaths[obj] = s.texturePaths[obj]
	if s.colorQueryResult != nil {
		return *s.colorQueryResult
	}
	expected, ok := s.expectedTexturePaths[obj]
	return !ok || s.texturePaths[obj] == expected
}

func (s *touchingSyncSpriteMgr) CheckCollisionByColors(obj pkgengine.Object, spriteColor, targetColor mathf.Color, colorThreshold, alphaThreshold float64) bool {
	return s.CheckCollisionByColor(obj, targetColor, colorThreshold, alphaThreshold)
}

type touchingQuerySprite struct {
	SpriteImpl
}

func (*touchingQuerySprite) Main() {}

func newTouchingSyncSpriteMgr() *touchingSyncSpriteMgr {
	return &touchingSyncSpriteMgr{
		positions:               map[pkgengine.Object]mathf.Vec2{},
		visible:                 map[pkgengine.Object]bool{},
		texturePaths:            map[pkgengine.Object]string{},
		expectedTexturePaths:    map[pkgengine.Object]string{},
		checkedTexturePaths:     map[pkgengine.Object]string{},
		setTransformCalls:       map[pkgengine.Object]int{},
		setPositionCalls:        map[pkgengine.Object]int{},
		setRotationCalls:        map[pkgengine.Object]int{},
		setScaleCalls:           map[pkgengine.Object]int{},
		setPivotCalls:           map[pkgengine.Object]int{},
		setVisibleCalls:         map[pkgengine.Object]int{},
		setTextureCalls:         map[pkgengine.Object]int{},
		setTextureAtlasCalls:    map[pkgengine.Object]int{},
		setRenderScaleCalls:     map[pkgengine.Object]int{},
		setTextureDirectCalls:   map[pkgengine.Object]int{},
		setTextureAtlasPathByID: map[pkgengine.Object]string{},
	}
}

func installTouchingSyncSpriteMgr(t testing.TB, mgr *touchingSyncSpriteMgr) {
	t.Helper()

	setupImmediateEngineCalls(t)

	original := pkgengine.SpriteMgr
	pkgengine.SpriteMgr = mgr
	t.Cleanup(func() {
		pkgengine.SpriteMgr = original
	})
}

func newTouchingTestSprite(name string, x, y float64, id pkgengine.Object) *SpriteImpl {
	sprite := newTestTransformSprite(x, y)
	sprite.name = name
	sprite.g.displayState.WorldWidth = 480
	sprite.g.displayState.WorldHeight = 360
	sprite.visualObject.initWithSize(1, 1)
	sprite.runtimeState.scale = 1
	sprite.spriteState.isVisible = true
	sprite.runtimeState.proxy = &internalengine.Sprite{}
	sprite.runtimeState.proxy.SetId(id)
	if mgr, ok := pkgengine.SpriteMgr.(*touchingSyncSpriteMgr); ok {
		mgr.visible[id] = true
	}
	return sprite
}

func newTouchingQuerySprite(name string, x, y float64, id pkgengine.Object) *touchingQuerySprite {
	sprite := &touchingQuerySprite{}
	sprite.g = &Game{}
	sprite.name = name
	sprite.components.initComponents(&sprite.SpriteImpl, &coreproject.SpriteConfig{
		X:             x,
		Y:             y,
		RotationStyle: "normal",
		FAnimations:   map[SpriteAnimationName]*coreproject.AniConfig{},
		AnimBindings:  map[string]string{},
	})
	sprite.g.displayState.WorldWidth = 480
	sprite.g.displayState.WorldHeight = 360
	sprite.visualObject.initWithSize(1, 1)
	sprite.runtimeState.scale = 1
	sprite.spriteState.isVisible = true
	sprite.runtimeState.proxy = &internalengine.Sprite{}
	sprite.runtimeState.proxy.SetId(id)
	sprite.sprite = sprite
	if mgr, ok := pkgengine.SpriteMgr.(*touchingSyncSpriteMgr); ok {
		mgr.visible[id] = true
	}
	return sprite
}

func newTouchingPair(t *testing.T, byShape bool) (*Game, *touchingSyncSpriteMgr, *touchingQuerySprite, *touchingQuerySprite) {
	t.Helper()
	mgr := newTouchingSyncSpriteMgr()
	installTouchingSyncSpriteMgr(t, mgr)
	game := &Game{touchByShape: byShape}
	game.scene.init()
	receiver := newTouchingQuerySprite("receiver", 0, 0, 1)
	target := newTouchingQuerySprite("target", 0, 0, 2)
	receiver.g, target.g = game, game
	game.scene.add(&receiver.SpriteImpl)
	game.scene.add(&target.SpriteImpl)
	mgr.positions[1] = mathf.NewVec2(0, 0)
	mgr.positions[2] = mathf.NewVec2(0, 0)
	return game, mgr, receiver, target
}
