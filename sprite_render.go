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

	"github.com/goplus/spbase/mathf"
	spxlog "github.com/goplus/spx/v4/internal/base/log"
	"github.com/goplus/spx/v4/internal/engine"
)

var (
	cachedBounds map[string]mathf.Rect2
)

// Public API.
func (p *SpriteImpl) Hide() {
	if bubble := p.components.bubble; bubble != nil {
		bubble.stopAll()
	}
	p.setVisible(false)
}

func (p *SpriteImpl) Show() {
	p.setVisible(true)
}

func (p *SpriteImpl) Visible() bool {
	return p.spriteState.isVisible
}

func (p *SpriteImpl) CostumeName() SpriteCostumeName {
	return p.getCostumeName()
}

func (p *SpriteImpl) CostumeIndex() int {
	return p.getCostumeIndex()
}

func (p *SpriteImpl) SetCostume__0(name SpriteCostumeName) {
	p.setCostume(name)
}

func (p *SpriteImpl) SetCostume__1(index float64) {
	p.setCostume(index)
}

func (p *SpriteImpl) SetCostume__2(index int) {
	p.setCostume(index)
}

func (p *SpriteImpl) SetCostume__3(action switchAction) {
	p.setCostume(action)
}

func (p *SpriteImpl) SetGraphicEffect(kind EffectKind, value float64) {
	p.requestRedrawIfVisible()
	p.setGraphicEffect(kind, value)
}

func (p *SpriteImpl) ChangeGraphicEffect(kind EffectKind, value float64) {
	p.requestRedrawIfVisible()
	p.changeGraphicEffect(kind, value)
}

func (p *SpriteImpl) ClearGraphicEffects() {
	p.requestRedrawIfVisible()
	p.clearGraphicEffects()
}

func (p *SpriteImpl) SetLayer__0(layer layerAction) {
	p.SetLayerTo(layer)
}

func (p *SpriteImpl) SetLayer__1(direction dirAction, layers int) {
	switch direction {
	case Forward:
		// Saturate math.MinInt before negation to preserve Scratch's negative-input direction reversal.
		if layers == math.MinInt {
			layers = math.MaxInt
		} else {
			layers = -layers
		}
		p.g.scene.goBackLayers(p, layers)
	case Backward:
		p.g.scene.goBackLayers(p, layers)
	}
}

func (p *SpriteImpl) SetLayerTo(layer layerAction) {
	switch layer {
	case Front:
		p.g.scene.goBackLayers(p, math.MinInt32)
	case Back:
		p.g.scene.goBackLayers(p, math.MaxInt32)
	}
}

// Internal Rendering.
func (p *SpriteImpl) requestRedrawIfVisible() {
	if p.Visible() {
		engine.RequestRedraw()
	}
}

func (p *SpriteImpl) setVisible(visible bool) {
	if !visible && p.g != nil {
		p.g.inputMgr.cancelDrag(p)
	}
	if isDebugInstrEnabled() {
		spxlog.Debug("%s visible is %t", p.name, visible)
	}

	if visible == p.spriteState.isVisible {
		return
	}

	p.spriteState.isVisible = visible
	engine.RequestRedraw()
	p.markProxyDirty()
}

func (p *SpriteImpl) setCostume(costume any) {
	if isDebugInstrEnabled() {
		spxlog.Debug("SetCostume: sprite=%s, costume=%v", p.name, costume)
	}
	if !p.goSetCostume(costume) {
		return
	}
	p.spriteState.defaultCostumeIndex = p.costumeIndex
	p.markAutoPhysicsShapesDirty()
	p.markProxyDirty()
}

func (p *SpriteImpl) isFullyGhosted() bool {
	val, ok := p.graphicEffects[GhostEffect]
	return ok && normalizeEffectValue(GhostEffect, val) >= 1
}

func getRenderOffset(p *SpriteImpl) (float64, float64) {
	return getCostumeRenderOffset(p.currentCostume(), p.getPivot(), p.runtimeState.scale, p.runtimeState.scale)
}

func getCostumeRenderOffset(c *costume, pivot mathf.Vec2, scaleX, scaleY float64) (float64, float64) {
	anchor := c.renderAnchorInSPX().Add(pivot)
	return -anchor.X * scaleX, -anchor.Y * scaleY
}

func applyRenderOffset(p *SpriteImpl, cx, cy *float64) {
	x, y := getWorldRenderOffset(p)
	*cx += x
	*cy += y
}

// renderBasis applies the same flip and rotation to costume and trigger bounds.
type renderBasis struct {
	sin, cos     float64
	flipX, flipY float64
}

func (p *SpriteImpl) renderBasis() renderBasis {
	rotation, flipX, flipY := renderRotationAndFlip(p)
	sin, cos := math.Sincos(-engine.DegToRad(rotation))
	return renderBasis{sin: sin, cos: cos, flipX: flipX, flipY: flipY}
}

func (b renderBasis) offset(x, y float64) (float64, float64) {
	x *= b.flipX
	y *= b.flipY
	return x*b.cos - y*b.sin, x*b.sin + y*b.cos
}

func (b renderBasis) axisAlignedSize(width, height float64) (float64, float64) {
	sin, cos := math.Abs(b.sin), math.Abs(b.cos)
	return cos*width + sin*height, sin*width + cos*height
}

func getWorldRenderOffset(p *SpriteImpl) (float64, float64) {
	return p.renderBasis().offset(getRenderOffset(p))
}

func renderRotationAndFlip(p *SpriteImpl) (rotation, flipX, flipY float64) {
	return renderRotationAndFlipForCostume(p, p.costumeIndex)
}

func renderRotationAndFlipForCostume(p *SpriteImpl, index int) (rotation, flipX, flipY float64) {
	transform := p.transform()
	if transform.rotationStyle == None {
		return 0, 1.0, 1.0
	}
	cs := p.costumes[index]
	rotation = p.Heading() + cs.faceRight
	rotation -= 90
	flipX = 1.0
	flipY = 1.0
	if transform.rotationStyle == LeftRight {
		rotation = 0
		if transform.direction < 0 {
			flipX = -1.0
		}
	}
	return rotation, flipX, flipY
}

func getCostumeBoundByAlpha(p *SpriteImpl) (mathf.Vec2, mathf.Vec2) {
	cs := p.costumes[p.costumeIndex]
	var rect mathf.Rect2
	if cs.isAtlas() {
		rect = p.getCostumeAtlasRegion()
		rect.Position.X = 0
		rect.Position.Y = 0
	} else {
		if cache, ok := cachedBounds[cs.path]; ok {
			rect = cache
		} else {
			assetPath := cs.getAssetPath()
			rect = engine.Managers().ResMgr.GetBoundFromAlpha(assetPath)
		}
		cachedBounds[cs.path] = rect
	}
	scale := 1 / float64(cs.frame.BitmapResolution)
	posX := float64(rect.Position.X) * scale
	posY := float64(rect.Position.Y) * scale
	sizeX := float64(rect.Size.X) * scale
	sizeY := float64(rect.Size.Y) * scale

	w, h := p.getCostumeSize()
	offsetX := float64(posX + sizeX/2 - w/2)
	offsetY := -float64(posY + sizeY/2 - h/2)

	center := mathf.NewVec2(offsetX, offsetY)
	size := mathf.NewVec2(sizeX, sizeY)
	return center, size
}
