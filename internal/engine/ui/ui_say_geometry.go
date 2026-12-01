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
	"strings"

	"github.com/goplus/spbase/mathf"
)

type sayBubbleRect struct {
	left   float64
	right  float64
	bottom float64
	top    float64
}

func (l SayBubbleLayout) candidate(isLeft bool) sayBubbleRect {
	x := float64(l.anchorPosition.X)
	extent := l.extent(isLeft)
	width := float64(extent.X)
	height := float64(extent.Y)
	y := float64(l.anchorPosition.Y)
	if l.clampPosition {
		y = mathfClamp(
			y,
			l.viewport.bottom+sayBubbleViewportInset,
			l.viewport.top-sayBubbleViewportInset-height,
		)
	}
	if isLeft {
		return sayBubbleRect{left: x, right: x + width, bottom: y, top: y + height}
	}
	return sayBubbleRect{left: x - width, right: x, bottom: y, top: y + height}
}

func (l SayBubbleLayout) extent(isLeft bool) mathf.Vec2 {
	return l.variant(isLeft).extent
}

func (l SayBubbleLayout) variant(isLeft bool) sayBubbleVariantLayout {
	return l.variants[sayDirectionIndex(isLeft)]
}

func (l SayBubbleLayout) availableViewWidth(isLeft bool) float64 {
	x := float64(l.anchorPosition.X)
	if isLeft {
		return math.Max(1, l.viewport.right-sayBubbleViewportInset-x)
	}
	return math.Max(1, x-(l.viewport.left+sayBubbleViewportInset))
}

func sayDirectionIndex(isLeft bool) int {
	if isLeft {
		return 0
	}
	return 1
}

func (r sayBubbleRect) overlapArea(other sayBubbleRect) float64 {
	width := math.Min(r.right, other.right) - math.Max(r.left, other.left)
	height := math.Min(r.top, other.top) - math.Max(r.bottom, other.bottom)
	if width <= 0 || height <= 0 {
		return 0
	}
	return width * height
}

func (r sayBubbleRect) outsideArea(viewport sayBubbleRect) float64 {
	area := (r.right - r.left) * (r.top - r.bottom)
	insideWidth := math.Max(0, math.Min(r.right, viewport.right)-math.Max(r.left, viewport.left))
	insideHeight := math.Max(0, math.Min(r.top, viewport.top)-math.Max(r.bottom, viewport.bottom))
	return area - insideWidth*insideHeight
}

func (r sayBubbleRect) grow(amount float64) sayBubbleRect {
	return sayBubbleRect{
		left:   r.left - amount,
		right:  r.right + amount,
		bottom: r.bottom - amount,
		top:    r.top + amount,
	}
}

func validWindowScale(windowScale float64) float64 {
	if windowScale <= 0 {
		return 1
	}
	return windowScale
}

func calculateSayRenderScale(
	winSize mathf.Vec2,
	baseSize mathf.Vec2,
	cameraZoom mathf.Vec2,
	windowScale float64,
) mathf.Vec2 {
	windowScale = validWindowScale(windowScale)
	uniformScale := 1.0
	if baseSize.X > 0 && baseSize.Y > 0 {
		scaleVec := winSize.Div(baseSize)
		uniformScale = math.Min(float64(scaleVec.X), float64(scaleVec.Y))
	}
	return cameraZoom.Divf(windowScale).Mulf(uniformScale)
}

func mathfClamp(value, minimum, maximum float64) float64 {
	if maximum < minimum {
		return minimum
	}
	return math.Max(minimum, math.Min(value, maximum))
}

func fitSayMessageToOuterWidth(formatted string, style int, maxOuterWidth float64) string {
	if float64(estimateSayBubbleExtent(formatted, style).X) <= maxOuterWidth {
		return formatted
	}
	return splitTextLinesHard(formatted, maxSayMessageDisplayWidth(style, maxOuterWidth))
}

func maxSayMessageDisplayWidth(style int, maxOuterWidth float64) int {
	padding, charWidth := sayBubbleHorizontalPadding, sayBubbleCharWidth
	if style == StyleThink {
		padding, charWidth = thinkBubbleHorizontalPad, thinkBubbleCharWidth
	}
	return max(1, int(math.Floor((maxOuterWidth-padding)/charWidth)))
}

func estimateSayBubbleExtent(msg string, style int) mathf.Vec2 {
	maxLineWidth := 0
	lines := strings.Split(msg, "\n")
	for _, line := range lines {
		maxLineWidth = max(maxLineWidth, displayWidth(line))
	}

	if style == StyleThink {
		width := math.Max(thinkBubbleMinWidth, thinkBubbleHorizontalPad+float64(maxLineWidth)*thinkBubbleCharWidth)
		height := thinkBubbleDefaultHeight + float64(len(lines)-1)*sayMsgLineHeight
		return mathf.NewVec2(width, height)
	}

	width := math.Max(sayBubbleMinWidth, sayBubbleHorizontalPadding+float64(maxLineWidth)*sayBubbleCharWidth)
	height := sayMsgDefaultHeight + float64(len(lines)-1)*sayMsgLineHeight
	return mathf.NewVec2(width, height)
}

func displayWidth(text string) int {
	width := 0
	for _, r := range text {
		if r <= 0x7f {
			width++
		} else {
			width += 2
		}
	}
	return width
}
