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
	sayBubbleGap               = 8.0
	sayBubbleViewportInset     = sayBubbleGap / 2
	sayBubbleMinWidth          = 57.0
	sayBubbleHorizontalPadding = 56.0
	sayBubbleCharWidth         = 8.0
	thinkBubbleMinWidth        = 67.0
	thinkBubbleHorizontalPad   = 64.0
	thinkBubbleCharWidth       = 12.0
	thinkBubbleDefaultHeight   = 134.0
	sayBubbleExactLayoutLimit  = 12
	sayBubbleFallbackSeeds     = 5
)

// SayBubbleContent caches the upstream formatting that is independent of the
// bubble's position. NewLayout may wrap it further for each direction.
type SayBubbleContent struct {
	formattedMessage string
	style            int
}

// sayBubbleDirectionLayout stores the text and extent for one tail direction.
type sayBubbleDirectionLayout struct {
	wrappedMessage string
	extent         mathf.Vec2
}

// SayBubbleLayoutContext snapshots the camera and display state shared by all
// bubbles in one pass. Candidate rectangles therefore use exactly the same
// scale and viewport as UiSay.SetTextLayout without querying Godot.
type SayBubbleLayoutContext struct {
	clampPosition  bool
	windowScale    float64
	cameraPosition mathf.Vec2
	worldViewScale float64
	sayRenderScale mathf.Vec2
	viewport       sayBubbleRect
}

// SayBubbleLayout is the resolved render state of a Say/Think bubble. Fields
// remain private so rendering cannot disagree with the bounds used by the
// layout solver. isLeft means that the tail is on the left and the bubble body
// extends to the right.
type SayBubbleLayout struct {
	stableID           uint64
	tailAnchorPosition mathf.Vec2
	position           mathf.Vec2
	isLeft             bool
	preferredIsLeft    bool
	previousIsLeft     bool
	hasPrevious        bool
	content            SayBubbleContent
	directionLayouts   [2]sayBubbleDirectionLayout
	renderScale        mathf.Vec2
	viewport           sayBubbleRect
	clampPosition      bool
}

// NewSayBubbleContent prepares the position-independent text and style.
func NewSayBubbleContent(msg string, style int) SayBubbleContent {
	return SayBubbleContent{formattedMessage: formatSayMessage(msg), style: style}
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

// NewLayout builds the preferred layout for one bubble. stableID must remain
// unchanged for the bubble's lifetime so equal-score layouts never depend on
// shape activation or render order.
func (c SayBubbleLayoutContext) NewLayout(
	stableID uint64,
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
		// Clamp the tail anchor here. Candidate Y positions are clamped later,
		// after wrapping determines the extent for each direction.
		position = mathf.NewVec2(clampFloat64(
			float64(position.X),
			c.viewport.left+sayBubbleViewportInset,
			c.viewport.right-sayBubbleViewportInset,
		), float64(position.Y))
	}

	preferredIsLeft := position.X <= 0
	layout := SayBubbleLayout{
		stableID:           stableID,
		tailAnchorPosition: position,
		position:           position,
		isLeft:             preferredIsLeft,
		preferredIsLeft:    preferredIsLeft,
		content:            content,
		renderScale:        renderScale,
		viewport:           c.viewport,
		clampPosition:      c.clampPosition,
	}
	// The solver can choose either direction, whose available widths may differ.
	for _, tailOnLeft := range [...]bool{true, false} {
		availableViewWidth := layout.availableViewWidth(tailOnLeft)
		// Bubble extents use Control-local pixels, while availableViewWidth uses
		// view coordinates. Convert the latter before comparing them.
		maxLocalOuterWidth := availableViewWidth * c.windowScale / math.Max(math.Abs(float64(layout.renderScale.X)), 1e-9)
		wrappedMessage := wrapSayMessageToOuterWidth(content.formattedMessage, content.style, maxLocalOuterWidth)
		localBubbleExtent := estimateSayBubbleExtent(wrappedMessage, content.style)
		layout.directionLayouts[sayBubbleDirectionIndex(tailOnLeft)] = sayBubbleDirectionLayout{
			wrappedMessage: wrappedMessage,
			extent:         localBubbleExtent.Mul(renderScale).Divf(c.windowScale),
		}
	}
	return layout
}

// WithPreviousDirection records the last rendered direction as a late
// tie-breaker. Preferred stage-side placement still takes precedence.
func (l SayBubbleLayout) WithPreviousDirection(previous SayBubbleLayout) SayBubbleLayout {
	l.previousIsLeft = previous.isLeft
	l.hasPrevious = true
	return l
}

// SameInput reports whether resolving another layout can change the result.
func (l SayBubbleLayout) SameInput(other SayBubbleLayout) bool {
	return l.stableID == other.stableID &&
		l.tailAnchorPosition == other.tailAnchorPosition &&
		l.preferredIsLeft == other.preferredIsLeft &&
		l.content == other.content &&
		l.directionLayouts == other.directionLayouts &&
		l.renderScale == other.renderScale &&
		l.viewport == other.viewport &&
		l.clampPosition == other.clampPosition
}

// Equal reports whether applying another layout would change the rendered UI.
func (l SayBubbleLayout) Equal(other SayBubbleLayout) bool {
	return l.position == other.position &&
		l.isLeft == other.isLeft &&
		l.directionLayout(l.isLeft) == other.directionLayout(other.isLeft) &&
		l.content.style == other.content.style &&
		l.renderScale == other.renderScale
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
		viewport: sayBubbleRect{
			left:   -float64(winSize.X) / 2,
			right:  float64(winSize.X) / 2,
			bottom: -float64(winSize.Y) / 2,
			top:    float64(winSize.Y) / 2,
		},
	}
}
