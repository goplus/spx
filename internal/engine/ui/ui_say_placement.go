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
	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/engine"
)

// SayBubblePlacement contains only the placement values Go supplies to Godot.
// Godot owns text measurement, wrapping, and sizing. Cross-bubble overlap
// handling is intentionally absent from Go and can be added on the Godot side.
// isLeft means that the tail is on the left and the body extends to the right.
type SayBubblePlacement struct {
	position    mathf.Vec2
	isLeft      bool
	renderScale mathf.Vec2
}

// NewSayBubblePlacement converts the sprite's top point to the UI tail anchor.
func NewSayBubblePlacement(
	winSize mathf.Vec2,
	worldPosition mathf.Vec2,
	spriteSize mathf.Vec2,
	style int,
) SayBubblePlacement {
	baseSize := mathf.NewVec2(float64(baseScreenWidth), float64(baseScreenHeight))
	return newSayBubblePlacement(
		winSize,
		baseSize,
		worldPosition,
		spriteSize,
		style,
		engine.Managers().CameraMgr.GetCameraPosition(),
		engine.Managers().CameraMgr.GetCameraZoom(),
		engine.WindowScale(),
	)
}

func newSayBubblePlacement(
	winSize mathf.Vec2,
	baseSize mathf.Vec2,
	worldPosition mathf.Vec2,
	spriteSize mathf.Vec2,
	style int,
	cameraPosition mathf.Vec2,
	cameraZoom mathf.Vec2,
	windowScale float64,
) SayBubblePlacement {
	windowScale = validWindowScale(windowScale)
	worldViewScale := float64(cameraZoom.X) / windowScale
	renderScale := calculateSayRenderScale(winSize, baseSize, cameraZoom, windowScale)

	// Transform the sprite's top point as a whole. Adding half the unscaled
	// height after WorldToView detaches the tail when camera zoom is not 1.
	worldTop := worldPosition.Add(mathf.NewVec2(0, float64(spriteSize.Y)/2))
	position := worldTop.Sub(cameraPosition).Mulf(worldViewScale)

	if style == StyleThink {
		renderScale = renderScale.Mulf(thinkScale)
	}

	return SayBubblePlacement{
		position:    position,
		isLeft:      position.X <= 0,
		renderScale: renderScale,
	}
}

// Equal reports whether applying another placement would change the UI.
func (p SayBubblePlacement) Equal(other SayBubblePlacement) bool {
	return p == other
}

// SameTransform reports whether two placements use the same anchor and scale.
func (p SayBubblePlacement) SameTransform(other SayBubblePlacement) bool {
	return p.position == other.position && p.renderScale == other.renderScale
}

// TailOnLeft reports which side of the bubble contains the tail.
func (p SayBubblePlacement) TailOnLeft() bool {
	return p.isLeft
}
