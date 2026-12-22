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
	"fmt"
	"math/bits"
	"slices"

	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/base"
	spxlog "github.com/goplus/spx/v4/internal/base/log"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
)

const touchLayerCount = 32

type raycastResult struct {
	Hit      bool
	SpriteID int64
	PosX     float64
	PosY     float64
}

type touchFilter struct {
	Layer int64
	Mask  int64
}

type touchEntry struct {
	sprite *SpriteImpl
	filter *touchFilter
}

func (p *Game) IntersectRect(posX, posY, width, height float64) []Sprite {
	ary := engine.Managers().PhysicsMgr.CheckCollisionRect(mathf.NewVec2(posX, posY), mathf.NewVec2(width, height), -1)
	return p.checkCollision(ary)
}

func (p *Game) IntersectCircle(posX, posY, radius float64) []Sprite {
	ary := engine.Managers().PhysicsMgr.CheckCollisionCircle(mathf.NewVec2(posX, posY), radius, -1)
	return p.checkCollision(ary)
}

func (p *Game) Raycast__0(fromX, fromY, toX, toY float64) (hit bool, sprite Sprite, hitX, hitY float64) {
	return p.Raycast__2(fromX, fromY, toX, toY, nil)
}

func (p *Game) Raycast__1(fromX, fromY, toX, toY float64, ignoreSprite Sprite) (hit bool, sprite Sprite, hitX, hitY float64) {
	return p.Raycast__2(fromX, fromY, toX, toY, []Sprite{ignoreSprite})
}

func (p *Game) Raycast__2(fromX, fromY, toX, toY float64, ignoreSprites []Sprite) (hit bool, sprite Sprite, hitX, hitY float64) {
	from := mathf.NewVec2(fromX, fromY)
	to := mathf.NewVec2(toX, toY)
	ignoreIDs := slices.Grow([]engine.Object(nil), len(ignoreSprites))
	for _, item := range ignoreSprites {
		if impl := spriteOf(item); impl != nil {
			ignoreIDs = append(ignoreIDs, impl.proxyID())
		}
	}
	data := engine.Managers().PhysicsMgr.RaycastWithDetails(from, to, ignoreIDs, -1, true, true)
	result, err := tryRaycastResult(data)
	if err != nil {
		spxlog.Warn("Raycast warn: %v", err)
		return false, nil, 0, 0
	}
	if result.Hit {
		sprite = collisionSprite(result.SpriteID)
	}
	return result.Hit, sprite, result.PosX, result.PosY
}

func (p *Game) DebugDrawRect(posX, posY, width, height float64, color Color) {
	engine.Managers().DebugMgr.DebugDrawRect(mathf.NewVec2(posX, posY), mathf.NewVec2(width, height), toMathfColor(color))
}

func (p *Game) DebugDrawCircle(posX, posY, radius float64, color Color) {
	engine.Managers().DebugMgr.DebugDrawCircle(mathf.NewVec2(posX, posY), radius, toMathfColor(color))
}

func (p *Game) DebugDrawLine(fromX, fromY, toX, toY float64, color Color) {
	engine.Managers().DebugMgr.DebugDrawLine(mathf.NewVec2(fromX, fromY), mathf.NewVec2(toX, toY), toMathfColor(color))
}

func (p *Game) DebugDrawLines(points []float64, color Color) {
	if len(points) < 4 || len(points)%2 != 0 {
		return
	}

	for i := 0; i < len(points)-2; i += 2 {
		from := mathf.NewVec2(points[i], points[i+1])
		to := mathf.NewVec2(points[i+2], points[i+3])
		engine.Managers().DebugMgr.DebugDrawLine(from, to, toMathfColor(color))
	}
}

func (p *Game) applyPhysicsSettings(settings coreproject.SystemSettings) {
	p.physicsEnabled = settings.PhysicsEnabled
	// Project validation requires exactly one of physics and automatic touch layers.
	p.autoTouchLayers = !settings.PhysicsEnabled
	p.touchByShape = settings.TouchByShape
	spxlog.Debug("TouchByShape: %v", settings.TouchByShape)
	spxlog.Debug("AutoTouchLayers: %v", p.autoTouchLayers)

	engine.Managers().SpriteMgr.SetPixelCollisionSamplingStep(settings.PixelSamplingStep)

	physics := engine.Managers().PhysicsMgr
	physics.SetGlobalGravity(settings.GlobalGravity)
	physics.SetGlobalAirDrag(settings.GlobalAirDrag)
	physics.SetGlobalFriction(settings.GlobalFriction)
	physics.SetCollisionSystemType(!settings.TouchByShape)

	p.touchFilters = nil
	p.touchEntries = nil
	if p.autoTouchLayers {
		p.touchFilters = p.buildTouchFilters()
	}
}

func (p *Game) setupTouchEntries(inits []Sprite) {
	if !p.autoTouchLayers {
		p.touchFilters = nil
		p.touchEntries = nil
		return
	}

	entries := make([]touchEntry, 0, len(inits))
	for _, ini := range inits {
		spr := spriteOf(ini)
		if spr == nil {
			continue
		}
		entries = append(entries, touchEntry{
			sprite: spr,
			filter: p.getTouchFilter(spr.name),
		})
	}
	p.touchEntries = entries
}

func (p *Game) refreshTouchFilters() bool {
	if !p.autoTouchLayers || len(p.touchEntries) == 0 {
		return true
	}

	entries := p.touchEntries
	var masksByLayer [touchLayerCount]int64

	// Reused layers need the union of their subscriptions.
	for _, entry := range entries {
		layer := entry.filter.layerIndex()
		for target := range entry.sprite.physics().touchTargets {
			filter, ok := p.touchFilters[target]
			if !ok {
				engine.Panic("Unknown sprite " + target)
				return false
			}
			masksByLayer[layer] |= filter.Layer
		}
	}

	// Commit all validated masks before proxy writes.
	for _, entry := range entries {
		mask := masksByLayer[entry.filter.layerIndex()]
		if entry.filter.Mask != mask {
			entry.filter.Mask = mask
			spxlog.Debug("Touch filter: name=%s, layer=%d, mask=%d", entry.sprite.name, entry.filter.Layer, mask)
		}
	}

	engine.WaitMainThread(func() {
		for _, entry := range entries {
			if proxy := entry.sprite.runtimeState.proxy; proxy != nil {
				entry.sprite.physics().syncTriggerFilters(proxy, entry.filter)
			}
		}
	})
	return true
}

func (p *Game) processTouchEvents() {
	p.triggerEvents = engine.GetTriggerEvents(p.triggerEvents)
	p.dispatchTouchEvents()
}

// dispatchTouchEvents retains the batch on panic.
func (p *Game) dispatchTouchEvents() {
	for _, pair := range p.triggerEvents {
		if pair.Src == nil || pair.Dst == nil {
			spxlog.Info("Touch event skipped: missing sprite proxy")
			continue
		}
		src, ok1 := pair.Src.Target.(*SpriteImpl)
		dst, ok2 := pair.Dst.Target.(*SpriteImpl)
		if !ok1 || !ok2 {
			spxlog.Info("Touch event skipped: invalid sprite target type")
			continue
		}
		if !src.isTouchable() || !dst.isTouchTarget() {
			continue
		}
		// Geometry may disappear between detection and dispatch.
		if !p.hasTouchGeometry(src, dst) {
			continue
		}
		src.doWhenTouchStart(dst)
	}
	p.triggerEvents = base.Reset(p.triggerEvents, 0)
}

func (p *Game) buildTouchFilters() map[string]*touchFilter {
	filters := make(map[string]*touchFilter, len(p.spriteTypes))
	for name := range p.spriteTypes {
		layerIndex := len(filters) % touchLayerCount
		filters[name] = &touchFilter{Layer: 1 << layerIndex}
	}
	return filters
}

func (p *Game) getTouchFilter(name string) *touchFilter {
	if filter, ok := p.touchFilters[name]; ok {
		return filter
	}
	engine.Panic("Unknown sprite " + name)
	return &touchFilter{}
}

// A hit may refer to a non-sprite body or an object that has since been removed.
func collisionSprite(id engine.Object) Sprite {
	proxy := engine.GetSprite(id)
	if proxy == nil {
		return nil
	}
	impl, _ := proxy.Target.(*SpriteImpl)
	if impl == nil {
		spxlog.Warn("Collision object is not a Sprite: %v", id)
		return nil
	}
	return impl.sprite
}

func (p *Game) checkCollision(ary engine.Array) []Sprite {
	ids := ary.([]engine.Object)
	slices.Sort(ids)
	sprites := make([]Sprite, 0, len(ids))
	for _, id := range ids {
		if sprite := collisionSprite(id); sprite != nil {
			sprites = append(sprites, sprite)
		}
	}
	return sprites
}

func (f *touchFilter) layerIndex() int {
	return max(0, bits.Len64(uint64(f.Layer))-1)
}

func tryRaycastResult(ary engine.Array) (*raycastResult, error) {
	dataAry, succ := ary.([]int64)
	if !succ {
		return nil, fmt.Errorf("array type error: expected []int64 but got %T", ary)
	}
	// The engine returns six fields, including the unused surface normal.
	if len(dataAry) != 6 {
		return nil, fmt.Errorf("array len error: expected 6 but got %d", len(dataAry))
	}
	return &raycastResult{
		Hit:      dataAry[0] != 0,
		SpriteID: dataAry[1],
		PosX:     engine.ConvertToFloat64(dataAry[2]),
		PosY:     engine.ConvertToFloat64(dataAry[3]),
	}, nil
}
