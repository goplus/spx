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

	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/engine"
)

const (
	sayBubbleViewportInset       = 4.0
	sayBubbleHorizontalPadding   = 30.0
	thinkBubbleHorizontalPadding = 64.0
	minimumSayTextWidth          = 1.0
)

// SayBubbleContent is passed to Godot without Go-side formatting or wrapping.
type SayBubbleContent struct {
	message string
	style   int
}

// SayBubbleLayoutContext snapshots the camera and display state needed to
// convert a sprite point into a UI tail anchor and a local width constraint.
type SayBubbleLayoutContext struct {
	clampPosition  bool
	windowScale    float64
	cameraPosition mathf.Vec2
	worldViewScale float64
	sayRenderScale mathf.Vec2
	viewportLeft   float64
	viewportRight  float64
}

// SayBubbleLayout contains only the Go-owned placement data and the text width
// constraint. Godot measures the real font and determines the rendered width
// and height. isLeft means that the tail is on the left and the body extends
// to the right.
type SayBubbleLayout struct {
	position     mathf.Vec2
	isLeft       bool
	content      SayBubbleContent
	renderScale  mathf.Vec2
	maxTextWidth float64
}

// NewSayBubbleContent preserves the caller's text exactly for Godot layout.
func NewSayBubbleContent(msg string, style int) SayBubbleContent {
	return SayBubbleContent{message: msg, style: style}
}

// NewSayBubbleLayoutContext captures the current display state.
func NewSayBubbleLayoutContext(winSize mathf.Vec2) SayBubbleLayoutContext {
	baseSize := mathf.NewVec2(float64(baseScreenWidth), float64(baseScreenHeight))
	return newSayBubbleLayoutContext(
		winSize,
		baseSize,
		engine.Managers().CameraMgr.GetCameraPosition(),
		engine.Managers().CameraMgr.GetCameraZoom(),
		engine.WindowScale(),
		clampUIPositionInScreen,
	)
}

// NewLayout resolves the tail anchor and the maximum local Label width. It does
// not measure text or choose a rendered bubble size.
func (c SayBubbleLayoutContext) NewLayout(
	worldPosition mathf.Vec2,
	spriteSize mathf.Vec2,
	content SayBubbleContent,
) SayBubbleLayout {
	// Transform the sprite's top point as a whole. Adding half the unscaled
	// height after WorldToView detaches the tail when camera zoom is not 1.
	worldTop := worldPosition.Add(mathf.NewVec2(0, float64(spriteSize.Y)/2))
	position := worldTop.Sub(c.cameraPosition).Mulf(c.worldViewScale)

	renderScale := c.sayRenderScale
	if content.style == StyleThink {
		renderScale = renderScale.Mulf(thinkScale)
	}
	if c.clampPosition {
		position = mathf.NewVec2(clampFloat64(
			float64(position.X),
			c.viewportLeft+sayBubbleViewportInset,
			c.viewportRight-sayBubbleViewportInset,
		), float64(position.Y))
	}

	isLeft := position.X <= 0
	availableViewWidth := float64(position.X) - (c.viewportLeft + sayBubbleViewportInset)
	if isLeft {
		availableViewWidth = c.viewportRight - sayBubbleViewportInset - float64(position.X)
	}
	maxLocalOuterWidth := math.Max(1, availableViewWidth) * c.windowScale /
		math.Max(math.Abs(float64(renderScale.X)), 1e-9)
	horizontalPadding := sayBubbleHorizontalPadding
	if content.style == StyleThink {
		horizontalPadding = thinkBubbleHorizontalPadding
	}
	return SayBubbleLayout{
		position:     position,
		isLeft:       isLeft,
		content:      content,
		renderScale:  renderScale,
		maxTextWidth: math.Max(minimumSayTextWidth, maxLocalOuterWidth-horizontalPadding),
	}
}

// Equal reports whether applying another layout would change the rendered UI.
func (l SayBubbleLayout) Equal(other SayBubbleLayout) bool {
	return l.position == other.position &&
		l.isLeft == other.isLeft &&
		l.content == other.content &&
		l.renderScale == other.renderScale &&
		l.maxTextWidth == other.maxTextWidth
}

func newSayBubbleLayoutContext(
	winSize mathf.Vec2,
	baseSize mathf.Vec2,
	cameraPosition mathf.Vec2,
	cameraZoom mathf.Vec2,
	windowScale float64,
	clampPosition bool,
) SayBubbleLayoutContext {
	windowScale = validWindowScale(windowScale)
	return SayBubbleLayoutContext{
		clampPosition:  clampPosition,
		windowScale:    windowScale,
		cameraPosition: cameraPosition,
		worldViewScale: float64(cameraZoom.X) / windowScale,
		sayRenderScale: calculateSayRenderScale(winSize, baseSize, cameraZoom, windowScale),
		viewportLeft:   -float64(winSize.X) / 2,
		viewportRight:  float64(winSize.X) / 2,
	}
}
