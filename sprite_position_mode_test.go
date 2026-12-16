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
	mode  PhysicsMode
	reads int
}

func (m *modePositionMgr) SetPhysicsMode(_ pkgengine.Object, mode int64) { m.mode = mode }
func (m *modePositionMgr) GetPosition(pkgengine.Object) mathf.Vec2 {
	m.reads++
	return m.position
}
func (m *modePositionMgr) BatchRetrievePositions(_ []int64, out []float32) bool {
	m.reads++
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
				if s.needsProxyUpdate() {
					t.Fatal("mode switch dirtied the continuous transform")
				}
				if m.mode != to {
					t.Fatal("mode not forwarded")
				}
				s.g.pullPhysicsPositions()
				requirePosition(t, s, 50.5, -60.5)
				s.g.flushSpriteProxyChanges(s.g.scene.items)
				want := mathf.NewVec2(50.5, -60.5)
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
		if m.position != mathf.NewVec2(50.5, -60.5) {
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
	snapped pkgengine.Object
}

func (m *positionInitMgr) CreateBareSprite(pos mathf.Vec2) pkgengine.Object {
	m.initial = pos
	return m.spyCloneSpriteMgr.CreateBareSprite(pos)
}

func (m *positionInitMgr) EnablePixelSnap(id pkgengine.Object) { m.snapped = id }

func TestProxyPositionInitialization(t *testing.T) {
	var game Game
	game.scene.init()
	m := &positionInitMgr{spyCloneSpriteMgr: setupCloneSpriteMgr(t)}
	pkgengine.SpriteMgr = m
	for _, tt := range []struct {
		mode PhysicsMode
		x, y float64
	}{
		{NoPhysics, 0.5, -0.5},
		{NoPhysics, 1.49, -1.51},
		{NoPhysics, -2.5, 2.5},
		{KinematicPhysics, 0.5, -0.5},
		{DynamicPhysics, -2.25, 3.75},
		{StaticPhysics, 0.5, -0.5},
	} {
		s := &newCloneAwakeOrderSprite(&game, "init").SpriteImpl
		s.physics().physicsMode = tt.mode
		s.transform().x, s.transform().y = tt.x, tt.y
		s.initRuntimeProxy()
		want := mathf.NewVec2(tt.x, tt.y)
		if m.initial != want || s.snapshotProxy().transform.Position != want {
			t.Fatalf("mode %d initial %v, snapshot %v, want %v", tt.mode, m.initial, s.snapshotProxy().transform.Position, want)
		}
		if m.snapped != s.runtimeState.proxy.Id || m.snapped == 0 {
			t.Fatal("SPX proxy did not opt into visual pixel snapping")
		}
		requirePosition(t, s, tt.x, tt.y)
	}
}

func TestNoPhysicsRelativeProxyWrites(t *testing.T) {
	s, m := setupModePosition(t, NoPhysics)
	proxy := s.runtimeState.proxy
	check := func(x, y, px, py float64) {
		t.Helper()
		requirePosition(t, s, x, y)
		if m.position != mathf.NewVec2(px, py) {
			t.Fatalf("proxy = %v, want (%v, %v)", m.position, px, py)
		}
	}
	proxy.AddPosX(0)
	check(50.5, -60.5, 50.5, -60.5)
	proxy.AddPosX(0.25)
	check(50.75, -60.5, 50.75, -60.5)
	proxy.AddPosY(-0.25)
	check(50.75, -60.75, 50.75, -60.75)
	proxy.AddPos(-0.5, 0.5)
	check(50.25, -60.25, 50.25, -60.25)
	s.SetYpos(7.25)
	proxy.AddPosX(0.25)
	check(50.5, 7.25, 50.5, -60.25)
	if s.transform().pendingPosition.y == 0 {
		t.Fatal("relative X write cleared the pending Y write")
	}
	s.g.flushSpriteProxyChanges(s.g.scene.items)
	check(50.5, 7.25, 50.5, 7.25)
}

func TestPhysicsRelativeProxyWritesUseEngineMotion(t *testing.T) {
	s, m := setupModePosition(t, DynamicPhysics)
	m.position = mathf.NewVec2(10.25, -12.75)
	s.runtimeState.proxy.AddPos(0.25, 0.5)
	requirePosition(t, s, 10.5, -12.25)
}

func TestNoPhysicsAbsoluteProxyWrites(t *testing.T) {
	for _, axis := range []string{"x", "y", "xy"} {
		t.Run(axis, func(t *testing.T) {
			s, m := setupModePosition(t, NoPhysics)
			p := s.runtimeState.proxy
			switch axis {
			case "x":
				p.SetPosX(50.5)
			case "y":
				p.SetPosY(-60.5)
			case "xy":
				p.SetPosition(mathf.NewVec2(50.5, -60.5))
			}
			s.submitProxyForQueryOnMainThread()
			requirePosition(t, s, 50.5, -60.5)
			if m.position != mathf.NewVec2(50.5, -60.5) {
				t.Fatalf("same-value write left proxy at %v", m.position)
			}
		})
	}
}

func TestProxyAbsoluteWritePreservesPendingAxis(t *testing.T) {
	s, m := setupModePosition(t, NoPhysics)
	s.SetYpos(7.25)
	s.runtimeState.proxy.SetPosX(-1.5)
	requirePosition(t, s, -1.5, 7.25)
	if m.position != mathf.NewVec2(-1.5, -60.5) || s.transform().pendingPosition.y == 0 {
		t.Fatalf("proxy %v, pending %v", m.position, s.transform().pendingPosition)
	}
	s.g.flushSpriteProxyChanges(s.g.scene.items)
	if m.position != mathf.NewVec2(-1.5, 7.25) {
		t.Fatalf("flush submitted %v", m.position)
	}
}

func TestNoPhysicsTweenUsesContinuousPosition(t *testing.T) {
	s, m := setupModePosition(t, NoPhysics)
	p := s.runtimeState.proxy
	registry := pkgengine.Sprites()
	old, exists := registry[p.Id]
	registry[p.Id] = p
	defer func() {
		if exists {
			registry[p.Id] = old
		} else {
			delete(registry, p.Id)
		}
	}()
	start := mathf.NewVec2(50.5, -60.5)
	check := func(want mathf.Vec2) {
		t.Helper()
		pkgengine.InternalUpdateFrame(.5, nil)
		if got := mathf.NewVec2(s.getXY()); got != want || p.GetPosition() != want || m.position != want {
			t.Errorf("logical %v proxy %v, want %v", got, m.position, want)
		}
	}

	pkgengine.TweenPos(p, start, 1, func() {})
	check(start)
	check(start)
	end := mathf.NewVec2(51.5, -59.5)
	pkgengine.TweenPos2(p, start, 1, end, 1, func() {})
	check(start)
	check(start)
	check(mathf.NewVec2(51, -60))
	check(end)
}

func TestPositionModeNativeMotion(t *testing.T) {
	for _, path := range []string{"batch", "query", "pull"} {
		t.Run(path, func(t *testing.T) {
			s, m := setupModePosition(t, NoPhysics)
			m.position.X++
			m.position.Y += 2
			s.SetPhysicsMode(KinematicPhysics)
			if s.transform().pendingPosition != (positionVersions{}) {
				t.Fatal("mode change manufactured script writes")
			}
			m.position.X += .25
			switch path {
			case "query":
				s.submitProxyForQueryOnMainThread()
			case "batch":
				s.g.flushSpriteProxyChanges(s.g.scene.items)
			case "pull":
				s.g.pullPhysicsPositions()
			}
			if m.position != mathf.NewVec2(51.75, -58.5) {
				t.Fatalf("native motion lost: %v", m.position)
			}
			s.g.pullPhysicsPositions()
			requirePosition(t, s, 51.75, -58.5)
			m.position.X++
			s.SetPhysicsMode(NoPhysics)
			s.submitProxyForQueryOnMainThread()
			if m.position != mathf.NewVec2(52.75, -58.5) {
				t.Fatalf("reverse switch lost native motion: %v", m.position)
			}
			s.runtimeState.proxy.AddPosX(0.25)
			requirePosition(t, s, 53, -58.5)
		})
	}
}

func TestPositionModePendingAxisAndRestarts(t *testing.T) {
	s, m := setupModePosition(t, NoPhysics)
	s.SetXpos(15)
	m.position = mathf.NewVec2(52.5, -58.5)
	s.SetPhysicsMode(DynamicPhysics)
	s.SetPhysicsMode(NoPhysics)
	s.SetPhysicsMode(StaticPhysics)
	s.g.pullPhysicsPositions()
	requirePosition(t, s, 15, -58.5)
	s.runtimeState.proxy.AddPosY(.25)
	requirePosition(t, s, 15, -58.25)
	s.g.flushSpriteProxyChanges(s.g.scene.items)
	if m.position != mathf.NewVec2(15, -58.25) {
		t.Fatal(m.position)
	}
}

func TestPositionMotionBeforeFirstContinuousCommit(t *testing.T) {
	for _, delta := range []float64{0, .25} {
		s, m := setupModePosition(t, NoPhysics)
		s.SetPhysicsMode(DynamicPhysics)
		p := s.runtimeState.proxy
		p.AddPosX(delta)
		requirePosition(t, s, 50.5+delta, -60.5)
		m.position.X++
		m.position.Y--
		s.g.pullPhysicsPositions()
		s.g.pullPhysicsPositions()
		requirePosition(t, s, 51.5+delta, -61.5)
		s.submitProxyForQueryOnMainThread()
		if m.position != mathf.NewVec2(51.5+delta, -61.5) {
			t.Fatal(m.position)
		}
	}
}

func TestPositionMotionReadDoesNotConsumeDelta(t *testing.T) {
	s, m := setupModePosition(t, NoPhysics)
	p := s.runtimeState.proxy
	m.position.X += 2
	for range 3 {
		if got := p.GetPosition(); got != mathf.NewVec2(52.5, -60.5) {
			t.Fatal(got)
		}
		requirePosition(t, s, 50.5, -60.5)
	}
	p.AddPosX(.25)
	requirePosition(t, s, 52.75, -60.5)
	p.AddPosX(0)
	requirePosition(t, s, 52.75, -60.5)
	s.SetPhysicsMode(DynamicPhysics)
	s.g.pullPhysicsPositions()
	requirePosition(t, s, 52.75, -60.5)
}

func TestNoPhysicsNoIdlePositionReads(t *testing.T) {
	s, m := setupModePosition(t, NoPhysics)
	for range 5 {
		s.g.pullPhysicsPositions()
		s.g.flushSpriteProxyChanges(s.g.scene.items)
		s.submitProxyForQueryOnMainThread()
	}
	if m.reads != 0 {
		t.Fatalf("idle NoPhysics reads = %d", m.reads)
	}
}

func TestDirectAxisEcho(t *testing.T) {
	for _, tc := range []struct {
		name           string
		mode           PhysicsMode
		mixed, pending bool
		want           float64
	}{
		{"continuous", DynamicPhysics, false, false, 25},
		{"snapped", NoPhysics, false, false, 25},
		{"mixed", NoPhysics, true, false, 25},
		{"pending", DynamicPhysics, false, true, 30.25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, m := setupModePosition(t, tc.mode)
			s.SetXYpos(10, 20.25)
			if tc.mode == DynamicPhysics {
				s.SetYpos(20)
			}
			s.g.flushSpriteProxyChanges(s.g.scene.items)
			p := s.runtimeState.proxy
			if tc.mixed {
				s.SetPhysicsMode(DynamicPhysics)
				p.SetPosX(11)
			}
			if tc.pending {
				s.SetYpos(30.25)
			}
			m.position.Y = 25
			pending := s.transform().pendingPosition.y
			p.SetPosX(15)
			requirePosition(t, s, 15, tc.want)
			if s.transform().pendingPosition.y != pending || m.position.Y != 25 {
				t.Fatal("echo committed Y")
			}
			p.AddPosX(1)
			requirePosition(t, s, 16, tc.want)
		})
	}
}
