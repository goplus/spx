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
	"math"
	"slices"

	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/base"
	spxlog "github.com/goplus/spx/v4/internal/base/log"
	"github.com/goplus/spx/v4/internal/core/collision"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
)

const minCircleRadius = 0.01

type PhysicsMode = int64

const (
	NoPhysics        PhysicsMode = 0 // No physical response; touch sensing remains available.
	KinematicPhysics PhysicsMode = 1 // Script-controlled movement with collision response.
	DynamicPhysics   PhysicsMode = 2 // Movement driven by forces and gravity.
	StaticPhysics    PhysicsMode = 3 // Fixed body that blocks other bodies.
)

type ColliderShapeType = int64

const (
	RectCollider    ColliderShapeType = collision.ColliderRect
	CircleCollider  ColliderShapeType = collision.ColliderCircle
	CapsuleCollider ColliderShapeType = collision.ColliderCapsule
	PolygonCollider ColliderShapeType = collision.ColliderPolygon
)

// TriggerExtraPixel is added to both the width and height of automatic triggers for onTouchStart.
const TriggerExtraPixel float64 = 2.0

type physicsComponent struct {
	sprite *SpriteImpl

	bodyCollider    colliderConfig
	triggerCollider colliderConfig

	physicsMode     PhysicsMode
	gravity         float64
	autoShapesDirty bool

	touchTargets      map[string]bool
	touchTargetsDirty bool
	triggerProxyID    engine.Object // Nonzero after a complete filter write.
}

type colliderConfig struct {
	Mask   int64
	Layer  int64
	Type   ColliderShapeType
	Pivot  mathf.Vec2
	Params []float64

	triggerPadding float64 // Extra width and height already included in Params.
}

func (p *SpriteImpl) SetPhysicsMode(mode PhysicsMode) {
	p.physics().physicsMode = mode
	engine.Managers().SpriteMgr.SetPhysicsMode(p.proxyID(), mode)
}

func (p *SpriteImpl) PhysicsMode() PhysicsMode {
	return p.physics().physicsMode
}

func (p *SpriteImpl) SetVelocity(vx, vy float64) {
	engine.Managers().SpriteMgr.SetVelocity(p.proxyID(), mathf.NewVec2(vx, vy))
}

func (p *SpriteImpl) Velocity() (velocityX, velocityY float64) {
	vel := engine.Managers().SpriteMgr.GetVelocity(p.proxyID())
	return vel.X, vel.Y
}

// AddImpulse applies a one-shot momentum change on the next dynamic physics tick.
// Velocity changes by impulse / mass, independently of the physics tick rate.
// Coordinates use positive X to the right and positive Y upward.
func (p *SpriteImpl) AddImpulse(ix, iy float64) {
	engine.Managers().SpriteMgr.AddImpulse(p.proxyID(), mathf.NewVec2(ix, iy))
}

func (p *SpriteImpl) IsOnFloor() bool {
	return engine.Managers().SpriteMgr.IsOnFloor(p.proxyID())
}

func (p *SpriteImpl) SetGravity(g float64) {
	engine.Managers().SpriteMgr.SetGravity(p.proxyID(), g)
}

func (p *SpriteImpl) Gravity() float64 {
	return engine.Managers().SpriteMgr.GetGravity(p.proxyID())
}

func (p *SpriteImpl) SetCollisionLayer(layer int64) {
	p.physics().bodyCollider.Layer = layer
	p.runtimeState.proxy.SetCollisionLayer(layer)
}

func (p *SpriteImpl) CollisionLayer() int64 {
	return p.runtimeState.proxy.GetCollisionLayer()
}

func (p *SpriteImpl) SetCollisionMask(mask int64) {
	p.physics().bodyCollider.Mask = mask
	p.runtimeState.proxy.SetCollisionMask(mask)
}

func (p *SpriteImpl) CollisionMask() int64 {
	return p.runtimeState.proxy.GetCollisionMask()
}

func (p *SpriteImpl) SetCollisionEnabled(enabled bool) {
	p.runtimeState.proxy.SetCollisionEnabled(enabled)
}

func (p *SpriteImpl) CollisionEnabled() bool {
	return p.runtimeState.proxy.IsCollisionEnabled()
}

func (p *SpriteImpl) SetTriggerLayer(layer int64) {
	physics := p.physics()
	physics.triggerProxyID = 0
	physics.triggerCollider.Layer = layer
	p.runtimeState.proxy.SetTriggerLayer(layer)
}

func (p *SpriteImpl) TriggerLayer() int64 {
	return p.runtimeState.proxy.GetTriggerLayer()
}

func (p *SpriteImpl) SetTriggerMask(mask int64) {
	physics := p.physics()
	physics.triggerProxyID = 0
	physics.triggerCollider.Mask = mask
	p.runtimeState.proxy.SetTriggerMask(mask)
}

func (p *SpriteImpl) TriggerMask() int64 {
	return p.runtimeState.proxy.GetTriggerMask()
}

func (p *SpriteImpl) SetTriggerEnabled(enabled bool) {
	p.runtimeState.proxy.SetTriggerEnabled(enabled)
}

func (p *SpriteImpl) TriggerEnabled() bool {
	return p.runtimeState.proxy.IsTriggerEnabled()
}

func (p *SpriteImpl) SetColliderShape(isTrigger bool, shapeType ColliderShapeType, params []float64) error {
	cfg := p.physics().colliderConfig(isTrigger)
	if err := cfg.setShape(shapeType, params); err != nil {
		return err
	}
	if isTrigger {
		p.markVisualDirty()
	}
	if proxy := p.runtimeState.proxy; proxy != nil {
		cfg.applyShape(proxy, isTrigger, p)
	}
	return nil
}

func (p *SpriteImpl) ColliderShape(isTrigger bool) (ColliderShapeType, []float64) {
	cfg := p.physics().colliderConfig(isTrigger)
	return cfg.Type, append([]float64{}, cfg.Params...)
}

func (p *SpriteImpl) SetColliderPivot(isTrigger bool, offsetX, offsetY float64) {
	cfg := p.physics().colliderConfig(isTrigger)
	cfg.Pivot = mathf.NewVec2(offsetX, offsetY)
	if isTrigger {
		p.markVisualDirty()
	}
	if proxy := p.runtimeState.proxy; proxy != nil {
		cfg.syncShape(proxy, isTrigger, p)
	}
}

func (p *SpriteImpl) ColliderPivot(isTrigger bool) (offsetX, offsetY float64) {
	pivot := p.physics().colliderConfig(isTrigger).Pivot
	return pivot.X, pivot.Y
}

func (p *SpriteImpl) markAutoPhysicsShapesDirty() {
	if physics := p.physics(); physics != nil {
		physics.autoShapesDirty = true
	}
}

func (p *SpriteImpl) syncAutoPhysicsShapesAfterCostumeChange() {
	if physics := p.physics(); physics != nil {
		physics.refreshAutoShapes(p.runtimeState.proxy)
	}
}

func (p *SpriteImpl) updatePhysicsShapesScale() {
	if p.runtimeState.proxy == nil {
		return
	}
	physics := p.physics()
	physics.triggerCollider.syncShape(p.runtimeState.proxy, true, p)
	physics.bodyCollider.syncShape(p.runtimeState.proxy, false, p)
}

func (p *physicsComponent) initialize(sprite *SpriteImpl, spriteCfg *coreproject.SpriteConfig) {
	p.sprite = sprite
	p.initCollisionConfig(spriteCfg)
	p.initTriggerConfig(spriteCfg)

	p.physicsMode = toPhysicsMode(spriteCfg.PhysicsMode)
	p.gravity = base.OrDefault(spriteCfg.Gravity, 1)
	p.touchTargets = make(map[string]bool)
}

func (p *physicsComponent) cloneFor(newSprite *SpriteImpl) *physicsComponent {
	return &physicsComponent{
		sprite:          newSprite,
		bodyCollider:    p.bodyCollider.clone(),
		triggerCollider: p.triggerCollider.clone(),
		physicsMode:     p.physicsMode,
		gravity:         p.gravity,
		touchTargets:    make(map[string]bool),
	}
}

func (p *physicsComponent) initializeProxy(proxy *engine.Sprite) {
	var filter *touchFilter
	if p.sprite.g.autoTouchLayers {
		p.bodyCollider.Layer = 0
		p.bodyCollider.Mask = 0
		filter = p.sprite.g.getTouchFilter(p.sprite.name)
	}
	proxy.SetCollisionLayer(p.bodyCollider.Layer)
	proxy.SetCollisionMask(p.bodyCollider.Mask)
	p.syncTriggerFilters(proxy, filter)
	p.bodyCollider.initializeShape(proxy, false, p.sprite)
	p.triggerCollider.initializeShape(proxy, true, p.sprite)
	proxy.SetGravityScale(p.gravity)
	proxy.SetPhysicsMode(p.physicsMode)
	p.autoShapesDirty = false
}

func (p *physicsComponent) addTouchTargets(targets ...string) {
	for _, target := range targets {
		if !p.touchTargets[target] {
			p.touchTargets[target] = true
			p.touchTargetsDirty = true
		}
	}
	if p.touchTargetsDirty && p.sprite != nil && !p.sprite.IsCloned() && p.sprite.g != nil {
		// A failed registration can retry the same targets.
		p.touchTargetsDirty = !p.sprite.g.refreshTouchFilters()
	}
}

func (p *physicsComponent) syncTriggerFilters(proxy *engine.Sprite, filter *touchFilter) {
	if filter != nil {
		// Instances can share a filter but have different proxy lifetimes.
		if p.triggerProxyID != 0 && p.triggerProxyID == proxy.Id &&
			p.triggerCollider.Layer == filter.Layer && p.triggerCollider.Mask == filter.Mask {
			return
		}
		p.triggerCollider.Layer = filter.Layer
		p.triggerCollider.Mask = filter.Mask
	}
	// A panic between the two setters must leave the pair eligible for retry.
	p.triggerProxyID = 0
	proxy.SetTriggerLayer(p.triggerCollider.Layer)
	proxy.SetTriggerMask(p.triggerCollider.Mask)
	p.triggerProxyID = proxy.Id
}

func (p *physicsComponent) refreshAutoShapes(proxy *engine.Sprite) {
	if !p.autoShapesDirty || proxy == nil {
		return
	}
	p.triggerCollider.refreshAutoShape(proxy, true, p.sprite)
	p.bodyCollider.refreshAutoShape(proxy, false, p.sprite)
	p.autoShapesDirty = false
}

func (p *physicsComponent) initCollisionConfig(src *coreproject.SpriteConfig) {
	defaultType := collision.ColliderNone
	if p.sprite.g.physicsEnabled {
		defaultType = collision.ColliderAuto
	}
	cfg := &p.bodyCollider
	cfg.Layer = base.OrDefault(src.CollisionLayer, 1)
	cfg.Mask = base.OrDefault(src.CollisionMask, 1)
	cfg.Pivot = src.CollisionPivot
	kind := collision.ParseColliderShapeType(src.CollisionShapeType, defaultType)
	if err := cfg.setShape(kind, src.CollisionShapeParams); err != nil {
		spxlog.Warn("Invalid collider for sprite %s: %v; using none", p.sprite.name, err)
		cfg.Type, cfg.Params = collision.ColliderNone, nil
	}
}

func (p *physicsComponent) initTriggerConfig(src *coreproject.SpriteConfig) {
	cfg := &p.triggerCollider
	cfg.Layer = base.OrDefault(src.TriggerLayer, 1)
	cfg.Mask = base.OrDefault(src.TriggerMask, 1)
	cfg.Pivot = src.TriggerPivot
	kind := collision.ParseColliderShapeType(src.TriggerShapeType, collision.ColliderAuto)
	if err := cfg.setShape(kind, src.TriggerShapeParams); err != nil {
		spxlog.Warn("Invalid trigger for sprite %s: %v; using auto", p.sprite.name, err)
		cfg.Type, cfg.Params = collision.ColliderAuto, nil
	}
}

func (p *physicsComponent) colliderConfig(isTrigger bool) *colliderConfig {
	if isTrigger {
		return &p.triggerCollider
	}
	return &p.bodyCollider
}

func (cfg colliderConfig) clone() colliderConfig {
	cfg.Params = slices.Clone(cfg.Params)
	return cfg
}

// Validate before committing so a rejected runtime edit leaves the current shape intact.
func (cfg *colliderConfig) setShape(kind ColliderShapeType, params []float64) error {
	candidate := colliderConfig{Type: kind, Params: params}
	if err := candidate.validateShape(); err != nil {
		return err
	}
	cfg.Type, cfg.Params = kind, slices.Clone(params)
	cfg.triggerPadding = 0
	return nil
}

func (cfg *colliderConfig) initializeShape(proxy *engine.Sprite, isTrigger bool, sprite *SpriteImpl) {
	if cfg.Type == collision.ColliderAuto {
		cfg.updateAutoBounds(sprite, isTrigger)
	}
	cfg.applyShape(proxy, isTrigger, sprite)
}

// Only initial setup and explicit shape replacement reset notification enablement.
func (cfg *colliderConfig) applyShape(proxy *engine.Sprite, isTrigger bool, sprite *SpriteImpl) {
	enabled := cfg.Type != collision.ColliderNone || isTrigger && !sprite.g.touchByShape
	proxy.SetColliderEnabled(isTrigger, enabled)
	cfg.syncShape(proxy, isTrigger, sprite)
}

func (cfg *colliderConfig) refreshAutoShape(proxy *engine.Sprite, isTrigger bool, sprite *SpriteImpl) {
	if cfg.Type != collision.ColliderAuto || len(cfg.Params) < 2 {
		return
	}
	cfg.updateAutoBounds(sprite, isTrigger)
	cfg.syncShape(proxy, isTrigger, sprite)
}

func (cfg *colliderConfig) syncShape(proxy *engine.Sprite, isTrigger bool, sprite *SpriteImpl) {
	pivot := cfg.shapePivot(sprite)
	scale := sprite.runtimeState.scale

	switch cfg.Type {
	case collision.ColliderNone:
		proxy.ClearColliderShape(isTrigger)
	case collision.ColliderCircle:
		if len(cfg.Params) >= 1 {
			proxy.SetColliderShapeCircle(isTrigger, pivot, cfg.scaledRadius(scale))
		}
	case collision.ColliderRect, collision.ColliderAuto:
		if len(cfg.Params) >= 2 {
			size := mathf.NewVec2(cfg.Params[0]*scale, cfg.Params[1]*scale)
			if cfg.triggerPadding != 0 {
				proxy.SetAutoTriggerRect(pivot, size, cfg.triggerPadding*scale)
			} else {
				proxy.SetColliderShapeRect(isTrigger, pivot, size)
			}
		}
	case collision.ColliderCapsule:
		if len(cfg.Params) >= 2 {
			proxy.SetColliderShapeCapsule(isTrigger, pivot, mathf.NewVec2(cfg.Params[0]*scale*2, cfg.Params[1]*scale))
		}
	case collision.ColliderPolygon:
		if cfg.hasPolygonPoints() {
			proxy.SetColliderShapePolygon(isTrigger, pivot, cfg.Params, scale)
		}
	}
}

func (cfg *colliderConfig) updateAutoBounds(sprite *SpriteImpl, isTrigger bool) {
	pivot, size := getCostumeBoundByAlpha(sprite)
	cfg.triggerPadding = 0
	if isTrigger {
		cfg.triggerPadding = TriggerExtraPixel
	}
	cfg.Pivot = pivot
	cfg.Params = []float64{size.X + cfg.triggerPadding, size.Y + cfg.triggerPadding}
}

func (cfg *colliderConfig) scaledRadius(scale float64) float64 {
	return math.Max(cfg.Params[0]*scale, minCircleRadius)
}

func (cfg *colliderConfig) shapePivot(sprite *SpriteImpl) mathf.Vec2 {
	pivot := cfg.Pivot.Mulf(sprite.runtimeState.scale)
	if cfg.Type == collision.ColliderAuto {
		offsetX, offsetY := getRenderOffset(sprite)
		pivot = pivot.Add(mathf.NewVec2(offsetX, offsetY))
	}
	return pivot
}

func (cfg *colliderConfig) worldBounds(sprite *SpriteImpl, basis renderBasis) (collision.AABB, bool) {
	local, ok := cfg.localBounds()
	if !ok {
		return collision.AABB{}, false
	}

	scale := sprite.runtimeState.scale
	pivot := cfg.shapePivot(sprite)
	dx, dy := basis.offset(pivot.X+(local.MinX+local.MaxX)*scale/2, pivot.Y+(local.MinY+local.MaxY)*scale/2)
	x, y := sprite.getXY()
	x, y = x+dx, y+dy
	halfX := math.Abs((local.MaxX-local.MinX)*scale) / 2
	halfY := math.Abs((local.MaxY-local.MinY)*scale) / 2
	extentX, extentY := basis.axisAlignedSize(halfX, halfY)
	if cfg.Type == collision.ColliderCircle {
		extentX = cfg.scaledRadius(scale)
		extentY = extentX
	}
	return collision.AABB{MinX: x - extentX, MinY: y - extentY, MaxX: x + extentX, MaxY: y + extentY}, true
}

func (cfg *colliderConfig) localBounds() (collision.AABB, bool) {
	var minX, minY, maxX, maxY float64
	switch cfg.Type {
	case collision.ColliderAuto, collision.ColliderRect, collision.ColliderCircle, collision.ColliderCapsule:
		width, height := cfg.getDimensions()
		if width <= 0 || height <= 0 {
			return collision.AABB{}, false
		}
		if cfg.Type == collision.ColliderCapsule && height < width {
			height = width
		}
		minX, maxX = -width/2, width/2
		minY, maxY = -height/2, height/2
	case collision.ColliderPolygon:
		if !cfg.hasPolygonPoints() {
			return collision.AABB{}, false
		}
		minX, maxX = cfg.Params[0], cfg.Params[0]
		minY, maxY = cfg.Params[1], cfg.Params[1]
		for i := 2; i < len(cfg.Params); i += 2 {
			minX, maxX = math.Min(minX, cfg.Params[i]), math.Max(maxX, cfg.Params[i])
			minY, maxY = math.Min(minY, cfg.Params[i+1]), math.Max(maxY, cfg.Params[i+1])
		}
	default:
		return collision.AABB{}, false
	}
	return collision.AABB{MinX: minX, MinY: minY, MaxX: maxX, MaxY: maxY}, true
}

func (cfg *colliderConfig) hasPolygonPoints() bool {
	return len(cfg.Params) >= 6 && len(cfg.Params)%2 == 0
}

func (cfg *colliderConfig) getDimensions() (float64, float64) {
	if cfg.Type == collision.ColliderCircle && len(cfg.Params) > 0 {
		diameter := math.Max(cfg.Params[0], 0) * 2
		return diameter, diameter
	}
	if len(cfg.Params) < 2 {
		return 0, 0
	}
	width := math.Max(cfg.Params[0], 0)
	if cfg.Type == collision.ColliderCapsule {
		width *= 2 // Capsules store radius and height.
	}
	return width, math.Max(cfg.Params[1], 0)
}

func (cfg *colliderConfig) validateShape() error {
	var expectedLen int
	var typeName string

	switch cfg.Type {
	case collision.ColliderNone, collision.ColliderAuto:
		return nil
	case collision.ColliderRect:
		expectedLen = 2
		typeName = "rect"
	case collision.ColliderCircle:
		expectedLen = 1
		typeName = "circle"
	case collision.ColliderCapsule:
		expectedLen = 2
		typeName = "capsule"
	case collision.ColliderPolygon:
		if !cfg.hasPolygonPoints() {
			return fmt.Errorf("invalid polygon: want at least 3 coordinate pairs, got %d values", len(cfg.Params))
		}
		return nil
	default:
		return fmt.Errorf("unknown collider shape type: %d", cfg.Type)
	}

	if len(cfg.Params) != expectedLen {
		return fmt.Errorf("invalid %s parameter count: got %d, want %d", typeName, len(cfg.Params), expectedLen)
	}
	return nil
}

func toPhysicsMode(mode string) PhysicsMode {
	switch mode {
	case "", "no":
		return NoPhysics
	case "kinematic":
		return KinematicPhysics
	case "dynamic":
		return DynamicPhysics
	case "static":
		return StaticPhysics
	}
	spxlog.Warn("Config error: unknown physics mode %s", mode)
	return NoPhysics
}
