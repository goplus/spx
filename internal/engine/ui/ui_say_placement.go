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

const sayDirectionHysteresis = 8.0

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
	cameraMgr := engine.Managers().CameraMgr
	cameraPosition, ok := getRenderedCameraPosition(cameraMgr.GetGlobalCameraRect())
	if !ok {
		cameraPosition = cameraMgr.GetCameraPosition()
	}
	return newSayBubblePlacement(
		winSize,
		baseSize,
		worldPosition,
		spriteSize,
		style,
		cameraPosition,
		cameraMgr.GetCameraZoom(),
		engine.WindowScale(),
	)
}

// GetGlobalCameraRect follows Camera2D smoothing and limits, while
// GetCameraPosition is the requested camera-node position. Bubble anchors must
// use the former so they stay attached to sprites as the rendered view catches up.
func getRenderedCameraPosition(cameraRect mathf.Rect2) (mathf.Vec2, bool) {
	if cameraRect.Size.X == 0 || cameraRect.Size.Y == 0 {
		return mathf.Vec2{}, false
	}
	center := cameraRect.Center()
	return mathf.NewVec2(center.X, -center.Y), true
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

// StabilizeDirection keeps the previous tail side while the anchor is near the
// viewport center. A direction changes only after the anchor leaves this band.
func (p SayBubblePlacement) StabilizeDirection(previous SayBubblePlacement, hasPrevious bool) SayBubblePlacement {
	if !hasPrevious {
		return p
	}
	if previous.isLeft {
		p.isLeft = p.position.X <= sayDirectionHysteresis
	} else {
		p.isLeft = p.position.X < -sayDirectionHysteresis
	}
	return p
}

// TailOnLeft reports which side of the bubble contains the tail.
func (p SayBubblePlacement) TailOnLeft() bool {
	return p.isLeft
}
