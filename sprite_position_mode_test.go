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

package spx

import (
	"fmt"
	"testing"

	"github.com/goplus/spbase/mathf"
	pkgengine "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

type modePositionMgr struct {
	*positionSyncSpriteMgr
	mode PhysicsMode
}

func (m *modePositionMgr) SetPhysicsMode(_ pkgengine.Object, mode int64) { m.mode = mode }
func (m *modePositionMgr) BatchRetrievePositions(_ []int64, out []float32) bool {
	out[0], out[1] = float32(m.position.X), float32(m.position.Y)
	return true
}

func setupModePosition(t *testing.T, mode PhysicsMode) (*SpriteImpl, *modePositionMgr) {
	t.Helper()
	s, base := setupPositionSyncSprite(t)
	mgr := &modePositionMgr{positionSyncSpriteMgr: base, mode: mode}
	pkgengine.SpriteMgr = mgr
	s.physics().physicsMode = mode
	s.SetXYpos(50.5, -60.5)
	s.g.flushSpriteProxyChanges(s.g.scene.items)
	return s, mgr
}

func TestPhysicsModePositionTransition(t *testing.T) {
	for from := NoPhysics; from <= StaticPhysics; from++ {
		for to := NoPhysics; to <= StaticPhysics; to++ {
			t.Run(fmt.Sprintf("%d-to-%d", from, to), func(t *testing.T) {
				s, m := setupModePosition(t, from)
				s.SetPhysicsMode(to)
				if wantDirty := (from == NoPhysics) != (to == NoPhysics); s.needsProxyUpdate() != wantDirty {
					t.Fatalf("dirty = %v, want %v", s.needsProxyUpdate(), wantDirty)
				}
				if m.mode != to {
					t.Fatal("mode not forwarded")
				}
				s.g.pullPhysicsPositions()
				requirePosition(t, s, 50.5, -60.5)
				s.g.flushSpriteProxyChanges(s.g.scene.items)
				want := mathf.NewVec2(50.5, -60.5)
				if to == NoPhysics {
					want = mathf.NewVec2(51, -60)
				}
				if m.position != want {
					t.Fatalf("proxy = %v, want %v", m.position, want)
				}
			})
		}
	}
}

func TestNoPhysicsMirrorSingleAxis(t *testing.T) {
	s, _ := setupModePosition(t, NoPhysics)
	s.runtimeState.proxy.SetPosX(7)
	requirePosition(t, s, 7, -60.5)
	s.SetXYpos(50.5, -60.5)
	s.g.flushSpriteProxyChanges(s.g.scene.items)
	s.runtimeState.proxy.SetPosY(9)
	requirePosition(t, s, 50.5, 9)
}

func TestPhysicsModePositionQueryRoundTrip(t *testing.T) {
	s, m := setupModePosition(t, NoPhysics)
	for range 10 {
		s.SetPhysicsMode(DynamicPhysics)
		s.submitProxyForQueryOnMainThread()
		if m.position != mathf.NewVec2(50.5, -60.5) {
			t.Fatalf("physics query submitted %v", m.position)
		}
		s.g.pullPhysicsPositions()
		s.SetPhysicsMode(NoPhysics)
		s.submitProxyForQueryOnMainThread()
		if m.position != mathf.NewVec2(51, -60) {
			t.Fatalf("non-physics query submitted %v", m.position)
		}
		requirePosition(t, s, 50.5, -60.5)
	}
}

func TestPhysicsModePositionAcceptsMotionAfterCommit(t *testing.T) {
	s, m := setupModePosition(t, NoPhysics)
	s.SetPhysicsMode(DynamicPhysics)
	s.SetXpos(7.25)
	s.g.pullPhysicsPositions()
	requirePosition(t, s, 7.25, -60.5)
	s.g.flushSpriteProxyChanges(s.g.scene.items)
	m.position = mathf.NewVec2(-3.75, 9.25)
	s.SetPhysicsMode(KinematicPhysics)
	s.g.pullPhysicsPositions()
	requirePosition(t, s, -3.75, 9.25)
}

type positionInitMgr struct {
	*spyCloneSpriteMgr
	initial mathf.Vec2
}

func (m *positionInitMgr) CreateBareSprite(pos mathf.Vec2) pkgengine.Object {
	m.initial = pos
	return m.spyCloneSpriteMgr.CreateBareSprite(pos)
}

func TestProxyPositionInitialization(t *testing.T) {
	var game Game
	game.scene.init()
	m := &positionInitMgr{spyCloneSpriteMgr: setupCloneSpriteMgr(t)}
	pkgengine.SpriteMgr = m
	for _, tt := range []struct {
		mode         PhysicsMode
		x, y, px, py float64
	}{
		{NoPhysics, 0.5, -0.5, 1, 0},
		{NoPhysics, 1.49, -1.51, 1, -2},
		{NoPhysics, -2.5, 2.5, -2, 3},
		{KinematicPhysics, 0.5, -0.5, 0.5, -0.5},
		{DynamicPhysics, -2.25, 3.75, -2.25, 3.75},
		{StaticPhysics, 0.5, -0.5, 0.5, -0.5},
	} {
		s := &newCloneAwakeOrderSprite(&game, "init").SpriteImpl
		s.physics().physicsMode = tt.mode
		s.transform().x, s.transform().y = tt.x, tt.y
		s.initRuntimeProxy()
		want := mathf.NewVec2(tt.px, tt.py)
		if m.initial != want || s.snapshotProxy().transform.Position != want {
			t.Fatalf("mode %d initial %v, snapshot %v, want %v", tt.mode, m.initial, s.snapshotProxy().transform.Position, want)
		}
		requirePosition(t, s, tt.x, tt.y)
	}
}
