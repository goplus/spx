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
	"slices"
	"strings"

	"github.com/goplus/spbase/mathf"
	spxlog "github.com/goplus/spx/v4/internal/base/log"
	"github.com/goplus/spx/v4/internal/core/collision"
	"github.com/goplus/spx/v4/internal/core/scratch"
	"github.com/goplus/spx/v4/internal/engine"
)

type pendingCloneSensingVisibilityLease struct {
	sprite      *SpriteImpl
	publication *cloneProxyPublication
	proxy       *engine.Sprite
}

const (
	edgeAreaStage    = "stage"
	edgeAreaCamera   = "camera"
	edgeAreaViewport = "viewport"
)

// Public API.
func (p *SpriteImpl) TouchingColor__0(color Color) bool {
	return p.touchingColor(toMathfColor(color))
}

func (p *SpriteImpl) TouchingColor__1(spriteColor, targetColor Color) bool {
	return p.touchingColors(toMathfColor(spriteColor), toMathfColor(targetColor))
}

func (p *SpriteImpl) Touching__0(sprite Sprite) bool {
	return p.touching(sprite)
}

func (p *SpriteImpl) Touching__1(name SpriteName) bool {
	return p.touching(name)
}

func (p *SpriteImpl) Touching__2(object specialObj) bool {
	return p.touching(object)
}

func (p *SpriteImpl) TouchingWith(target Target) bool {
	return p.touching(target)
}

func (p *SpriteImpl) HideVar(name PropertyName) {
	if !p.g.setStageMonitor(p.name, name, false) {
		p.g.setStageMonitor("", name, false)
	}
}

func (p *SpriteImpl) ShowVar(name PropertyName) {
	if !p.g.setStageMonitor(p.name, name, true) {
		p.g.setStageMonitor("", name, true)
	}
}

// Internal Queries.
func (p *SpriteImpl) hasCostume() bool {
	return p.costumeIndex >= 0 && p.costumeIndex < len(p.costumes) && p.costumes[p.costumeIndex] != nil
}

// fenceBounds returns the axis-aligned bounds of the rendered costume. Scratch
// fences drawables by their full skin bounds, independent of collision shapes.
func (p *SpriteImpl) fenceBounds() *mathf.Rect2 {
	if !p.hasCostume() {
		return nil
	}
	x, y := p.getXY()
	bounds := p.costumeBoundsAt(x, y, p.renderBasis(), 0)
	return &bounds
}

func (p *SpriteImpl) costumeBoundsAt(x, y float64, basis renderBasis, padding float64) mathf.Rect2 {
	width, height := p.getCostumeSize()
	scale := p.runtimeState.scale
	width, height = basis.axisAlignedSize(width*scale+padding, height*scale+padding)
	dx, dy := basis.offset(getRenderOffset(p))
	return mathf.Rect2{
		Position: mathf.NewVec2(x+dx-width/2, y+dy-height/2),
		Size:     mathf.NewVec2(width, height),
	}
}

func (p *SpriteImpl) adjustPositionAndGetDimensions(x, y *float64) (width, height float64) {
	cfg := &p.physics().triggerCollider
	scale := p.runtimeState.scale
	switch cfg.Type {
	case collision.ColliderNone:
		applyRenderOffset(p, x, y)
		width, height = p.getCostumeSize()
		return width * scale, height * scale
	case collision.ColliderAuto:
		if p.runtimeState.proxy == nil {
			center, size := getCostumeBoundByAlpha(p)
			cfg.Pivot = center
			cfg.Params = []float64{size.X, size.Y}
		}
		applyRenderOffset(p, x, y)
	}
	*x += cfg.Pivot.X * scale
	*y += cfg.Pivot.Y * scale
	width, height = cfg.getDimensions()
	return width * scale, height * scale
}

func (p *SpriteImpl) touching(obj Target) bool {
	if p.spriteState.isDying {
		return false
	}
	switch v := obj.(type) {
	case SpriteName:
		return p.g.touchingSpriteBy(p, v) != nil
	case specialObj:
		if v > 0 {
			return p.checkTouchingScreen(int(v), edgeAreaStage) != 0
		}
		if v == Mouse {
			x, y := p.g.getMousePos()
			return p.touchPoint(x, y)
		}
	case Sprite:
		src := spriteOf(v)
		if src == nil || src.spriteState.isDying || src.isDragging() {
			return false
		}
		return src.touchingSprite(p)
	}
	panic("Touching: unexpected input")
}

func (p *SpriteImpl) prepareSelfCollisionQuery() bool {
	if p.runtimeState.proxy == nil {
		return false
	}
	p.syncProxyForQuery()
	return true
}

func (p *SpriteImpl) touchPoint(x, y float64) bool {
	if !p.prepareSelfCollisionQuery() {
		return false
	}
	// Scratch's sensing path ignores visible/ghost when checking whether a sprite
	// is touching the mouse, so use the sensing branch in the engine query.
	return engine.Managers().SpriteMgr.CheckCollisionWithPoint(p.proxyID(), mathf.NewVec2(x, y), false)
}

func (p *SpriteImpl) touchingColor(color mathf.Color) bool {
	if !p.prepareSceneColorQuery() {
		return false
	}
	return engine.Managers().SpriteMgr.CheckCollisionByColor(p.proxyID(), color, colorThreshold, alphaThreshold)
}

func (p *SpriteImpl) touchingColors(spriteColor, targetColor mathf.Color) bool {
	if !p.prepareSceneColorQuery() {
		return false
	}
	return engine.Managers().SpriteMgr.CheckCollisionByColors(
		p.proxyID(),
		spriteColor,
		targetColor,
		colorThreshold,
		alphaThreshold,
	)
}

func (p *SpriteImpl) prepareSceneColorQuery() bool {
	if p.g == nil || p.runtimeState.proxy == nil {
		return false
	}
	p.g.scene.proxies.syncForQuery(p)
	p.g.flushPenCommands()
	return true
}

func (p *SpriteImpl) isTouchable() bool {
	return p.spriteState.isVisible && !p.spriteState.isDying
}

// Dragging prevents a sprite from being sensed but does not disable its own queries.
func (p *SpriteImpl) isTouchTarget() bool {
	return p.isTouchable() && !p.isDragging()
}

// Explicit queries and queued touch events both need geometry in shape mode.
// Enabling notifications is independent of whether a shape exists.
func (p *Game) hasTouchGeometry(a, b *SpriteImpl) bool {
	return !p.touchByShape || (a.physics().triggerCollider.Type != collision.ColliderNone &&
		b.physics().triggerCollider.Type != collision.ColliderNone)
}

func (p *SpriteImpl) touchingSprite(dst *SpriteImpl) bool {
	if !p.prepareSelfCollisionQuery() || !dst.prepareSelfCollisionQuery() {
		return false
	}
	if !p.g.hasTouchGeometry(p, dst) {
		return false
	}
	usePixels := !p.g.touchByShape
	if p.proxyPublication.published() && dst.proxyPublication.published() {
		return engine.Managers().SpriteMgr.CheckCollisionWithSprite(
			p.proxyID(),
			dst.proxyID(),
			alphaThreshold,
			usePixels,
		)
	}
	pair := []*SpriteImpl{p, dst}
	for _, sprite := range pair {
		if !sprite.spriteState.isVisible && !sprite.proxyPublication.published() {
			return false
		}
	}

	var touching bool
	engine.WaitMainThread(func() {
		withPendingCloneSensingVisibility(pair, func() {
			touching = p.runtimeState.proxy.CheckCollisionWithSprite(
				dst.proxyID(),
				alphaThreshold,
				usePixels,
			)
		})
	})
	return touching
}

// Both direct and batched transforms pass through float32 before Godot rounds
// the sprite origin. Culling must use the same order near half-pixel ties.
func roundTouchCoordinate(value float64) float64 {
	return scratch.Round(float64(float32(value)))
}

func (p *SpriteImpl) touchBounds(usePixels bool) (collision.AABB, bool) {
	if !p.hasCostume() {
		return collision.AABB{}, false
	}
	basis := p.renderBasis()
	x, y := p.getXY()
	if usePixels {
		x, y = roundTouchCoordinate(x), roundTouchCoordinate(y)
		return costumeAABB(p.costumeBoundsAt(x, y, basis, 0)), true
	}

	cfg := &p.physics().triggerCollider
	box, ok := cfg.worldBounds(p, basis)
	if !ok || cfg.Type != collision.ColliderAuto {
		return box, ok
	}

	// Include explicit auto-shape edits and any costume refresh still pending.
	padding := TriggerExtraPixel * math.Abs(p.runtimeState.scale)
	return box.Merge(costumeAABB(p.costumeBoundsAt(x, y, basis, padding))), true
}

func costumeAABB(bounds mathf.Rect2) collision.AABB {
	return collision.AABB{
		MinX: bounds.Position.X, MinY: bounds.Position.Y,
		MaxX: bounds.Position.X + bounds.Size.X, MaxY: bounds.Position.Y + bounds.Size.Y,
	}
}

func (p *SpriteImpl) checkTouchingScreen(where int, area string) (touching int) {
	if !p.prepareSelfCollisionQuery() {
		return 0
	}
	switch normalizeEdgeArea(area) {
	case edgeAreaCamera:
		touching = int(engine.Managers().PhysicsMgr.CheckTouchedCameraBoundaries(p.proxyID()))
	default:
		touching = int(engine.Managers().PhysicsMgr.CheckTouchedStageBoundaries(p.proxyID()))
	}
	return touching & where
}

func (p *SpriteImpl) checkNearestTouchedBoundary(area string) int {
	if !p.prepareSelfCollisionQuery() {
		return 0
	}
	switch normalizeEdgeArea(area) {
	case edgeAreaCamera:
		return int(engine.Managers().PhysicsMgr.CheckNearestTouchedCameraBoundary(p.proxyID()))
	default:
		return int(engine.Managers().PhysicsMgr.CheckNearestTouchedStageBoundary(p.proxyID()))
	}
}

// Game Queries.
func (p *Game) touchingSpriteBy(dst *SpriteImpl, name string) *SpriteImpl {
	if dst == nil || dst.runtimeState.proxy == nil {
		return nil
	}
	usePixels := !p.touchByShape
	dstBox, dstBounded := dst.touchBounds(usePixels)
	for _, sp := range p.scene.spritesNamed(name) {
		if sp == dst || !sp.isTouchTarget() || sp.runtimeState.proxy == nil {
			continue
		}
		if dstBounded {
			if box, bounded := sp.touchBounds(usePixels); bounded && !dstBox.Intersects(box) {
				continue
			}
		}
		if sp.touchingSprite(dst) {
			return sp
		}
	}
	return nil
}

// Position.
// resolveTargetPosition distinguishes a missing target from one at the origin.
func (p *Game) resolveTargetPosition(target Target) (float64, float64, bool) {
	var targetSprite *SpriteImpl
	switch target := target.(type) {
	case SpriteName:
		targetSprite = p.scene.findSprite(target)
	case Sprite:
		targetSprite = spriteOf(target)
	case specialObj:
		if target == Mouse {
			x, y := p.getMousePos()
			return x, y, true
		}
	case Pos:
		if target == Random {
			worldW, worldH := p.worldSize()
			randomX, randomY := randomIntn(worldW), randomIntn(worldH)
			return float64(randomX - (worldW >> 1)), float64((worldH >> 1) - randomY), true
		}
	}
	if targetSprite == nil {
		return 0, 0, false
	}
	x, y := targetSprite.getXY()
	return x, y, true
}

// Helpers.
// withPendingCloneSensingVisibility makes logical visibility queryable without
// making a pending clone renderable. The native visibility bit is leased only
// inside one main-thread callback, so rendering and physics cannot interleave
// the temporary exposure.
func withPendingCloneSensingVisibility(sprites []*SpriteImpl, call func()) {
	leases := make([]pendingCloneSensingVisibilityLease, 0, len(sprites))
	defer func() {
		failure := recover()
		var cleanupFailure any
		for _, lease := range slices.Backward(leases) {
			if recovered := capturePendingCloneSensingPanic(func() {
				releasePendingCloneSensingVisibility(lease)
			}); cleanupFailure == nil {
				cleanupFailure = recovered
			}
		}
		if failure != nil {
			panic(failure)
		}
		if cleanupFailure != nil {
			panic(cleanupFailure)
		}
	}()

	for _, sprite := range sprites {
		publication := sprite.proxyPublication
		proxy := sprite.runtimeState.proxy
		if proxy == nil || publication.published() {
			continue
		}
		leaseCount := publication.sensingVisibilityLeases.Add(1)
		leases = append(leases, pendingCloneSensingVisibilityLease{
			sprite: sprite, publication: publication, proxy: proxy,
		})
		if leaseCount == 1 {
			proxy.SetVisible(true)
		}
	}
	call()
}

func releasePendingCloneSensingVisibility(lease pendingCloneSensingVisibilityLease) {
	publication := lease.publication
	leaseCount := publication.sensingVisibilityLeases.Add(-1)
	if leaseCount < 0 {
		panic("spx: negative pending clone sensing visibility lease count")
	}
	if leaseCount == 0 {
		lease.proxy.SetVisible(lease.sprite.effectiveProxyVisibility())
	}
}

func capturePendingCloneSensingPanic(call func()) (recovered any) {
	defer func() {
		recovered = recover()
	}()
	call()
	return nil
}

func normalizeEdgeArea(area string) string {
	switch area = strings.ToLower(area); area {
	case "", edgeAreaStage:
		return edgeAreaStage
	case edgeAreaCamera, edgeAreaViewport:
		return edgeAreaCamera
	default:
		spxlog.Warn("unrecognized edge area %q, using %q", area, edgeAreaStage)
		return edgeAreaStage
	}
}
