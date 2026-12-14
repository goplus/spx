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

package engine

import (
	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/base/numeric"
	gdx "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

// Sprite methods must run on the main thread.
type Sprite struct {
	gdx.Sprite
	Target any
	// CallbackAlive also rejects callbacks while logical deletion awaits a commit.
	CallbackAlive func() bool
	// MirrorPosition receives successful direct writes without movement effects.
	MirrorPosition func(*Sprite, mathf.Vec2, PositionAxes)
	// ResolvePositionDelta separates the submitted and mirrored positions
	// for sprites whose proxy loses precision.
	ResolvePositionDelta func(proxy *Sprite, current, delta mathf.Vec2, axes PositionAxes) (submitted, logical mathf.Vec2)
}

// PositionAxes identifies the coordinates explicitly written by a position helper.
type PositionAxes uint8

const (
	PositionX PositionAxes = 1 << iota
	PositionY
	PositionXY = PositionX | PositionY
)

func (s *Sprite) SetPosition(position mathf.Vec2) {
	s.setPosition(position, PositionXY)
}

func (s *Sprite) AddPos(deltaX, deltaY float64) {
	s.addPosition(deltaX, deltaY, PositionXY)
}

func (s *Sprite) AddPosX(delta float64) {
	s.addPosition(delta, 0, PositionX)
}

func (s *Sprite) AddPosY(delta float64) {
	s.addPosition(0, delta, PositionY)
}

func (s *Sprite) SetPosX(value float64) {
	position := s.GetPosition()
	position.X = value
	s.setPosition(position, PositionX)
}

func (s *Sprite) SetPosY(value float64) {
	position := s.GetPosition()
	position.Y = value
	s.setPosition(position, PositionY)
}

func (s *Sprite) UpdateTexture(path string, renderScale float64, updateTexture bool) {
	if path == "" {
		return
	}
	assetPath := ToAssetPath(path)
	if updateTexture {
		s.SetTexture(assetPath)
	}
	s.SetRenderScale(UniformVec2(renderScale))
}

func (s *Sprite) UpdateTextureAtlas(path string, rect mathf.Rect2, renderScale float64, updateTexture bool) {
	if path == "" {
		return
	}
	assetPath := ToAssetPath(path)
	if updateTexture {
		s.SetTextureAtlas(assetPath, rect)
	}
	s.SetRenderScale(UniformVec2(renderScale))
}

func (s *Sprite) OnTriggerEnter(target gdx.ISpriter) {
	sprite, ok := target.(*Sprite)
	if ok {
		enqueueTriggerEvent(s, sprite)
	}
}

func (s *Sprite) RegisterOnAnimationLooped(fn func()) {
	s.Sprite.OnAnimationLoopedEvent.Subscribe(fn)
}

func (s *Sprite) UnRegisterOnAnimationLooped() {
	s.Sprite.OnAnimationLoopedEvent.UnsubscribeAll()
}

func (s *Sprite) RegisterOnAnimationFinished(fn func()) {
	s.Sprite.OnAnimationFinishedEvent.Subscribe(fn)
}

func (s *Sprite) UnRegisterOnAnimationFinished() {
	s.Sprite.OnAnimationFinishedEvent.UnsubscribeAll()
}

// Collider values use SPX coordinates.

func (s *Sprite) SetColliderShapeRect(trigger bool, center mathf.Vec2, size mathf.Vec2) {
	if trigger {
		s.Sprite.SetTriggerRect(center, size)
	} else {
		s.Sprite.SetColliderRect(center, size)
	}
}

func (s *Sprite) SetColliderShapeCircle(trigger bool, center mathf.Vec2, radius float64) {
	if trigger {
		s.Sprite.SetTriggerCircle(center, radius)
	} else {
		s.Sprite.SetColliderCircle(center, radius)
	}
}

func (s *Sprite) SetColliderShapeCapsule(trigger bool, center mathf.Vec2, size mathf.Vec2) {
	if trigger {
		s.Sprite.SetTriggerCapsule(center, size)
	} else {
		s.Sprite.SetColliderCapsule(center, size)
	}
}

func (s *Sprite) SetColliderShapePolygon(trigger bool, center mathf.Vec2, points []float64) {
	points32 := numeric.ConvertFloatSlice[float32](points)
	if trigger {
		s.Sprite.SetTriggerPolygon(center, points32)
	} else {
		s.Sprite.SetColliderPolygon(center, points32)
	}
}

func (s *Sprite) SetColliderEnabled(trigger bool, enabled bool) {
	if trigger {
		s.Sprite.SetTriggerEnabled(enabled)
	} else {
		s.Sprite.SetCollisionEnabled(enabled)
	}
}

func (s *Sprite) setPosition(position mathf.Vec2, axes PositionAxes) {
	s.writePosition(position, position, axes)
}

func (s *Sprite) writePosition(submitted, logical mathf.Vec2, axes PositionAxes) {
	s.Sprite.SetPosition(submitted)
	if s.MirrorPosition != nil {
		s.MirrorPosition(s, logical, axes)
	}
}

func (s *Sprite) addPosition(deltaX, deltaY float64, axes PositionAxes) {
	current, delta := s.GetPosition(), mathf.NewVec2(deltaX, deltaY)
	if s.ResolvePositionDelta != nil {
		submitted, logical := s.ResolvePositionDelta(s, current, delta, axes)
		s.writePosition(submitted, logical, axes)
		return
	}
	s.setPosition(current.Add(delta), axes)
}
