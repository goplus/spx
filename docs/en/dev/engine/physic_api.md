# SPX Physics API Design

## Design principles

The SPX physics API should remain approachable for Scratch users while exposing enough control for platform games, projectiles, triggers, tile maps, and simple simulation. Defaults must preserve existing non-physics projects. Advanced behavior should be opt-in and use terminology that maps predictably to the engine.

## API overview

The design is organized into four groups:

1. physics-body control;
2. collider configuration;
3. spatial queries and contacts;
4. tile-map operations.

The current implementation is authoritative; some items in this design may represent planned phases rather than shipped API. The examples below are design notes, not a compile-tested Go API reference.

The current sprite-level signatures are:

```go
type PhysicsMode = int64
type ColliderShapeType = int64

func (p *SpriteImpl) SetPhysicsMode(mode PhysicsMode)
func (p *SpriteImpl) PhysicsMode() PhysicsMode
func (p *SpriteImpl) Velocity() (velocityX, velocityY float64)
func (p *SpriteImpl) SetVelocity(velocityX, velocityY float64)
func (p *SpriteImpl) Gravity() float64
func (p *SpriteImpl) SetGravity(gravity float64)
func (p *SpriteImpl) AddImpulse(impulseX, impulseY float64)
func (p *SpriteImpl) IsOnFloor() bool

func (p *SpriteImpl) SetColliderShape(isTrigger bool, ctype ColliderShapeType, params []float64) error
func (p *SpriteImpl) ColliderShape(isTrigger bool) (ColliderShapeType, []float64)
func (p *SpriteImpl) SetColliderPivot(isTrigger bool, offsetX, offsetY float64)
func (p *SpriteImpl) ColliderPivot(isTrigger bool) (offsetX, offsetY float64)
```

The `isTrigger` parameter distinguishes body colliders from trigger shapes, and the getter is `ColliderShape` (singular). XGo overloads may be exposed as multiple generated Go methods; default-argument syntax in a design example is not valid Go syntax.

## Delivery plan

### Phase 1

Provide body modes, gravity/velocity control, basic colliders, and collision/trigger callbacks while preserving existing `touching` behavior.

### Phase 2

Add practical queries, layers/masks, material properties, and better control of kinematic and dynamic bodies.

### Phase 3

Add tile-map collision and bulk operations suitable for platform and grid games.

### Phase 4

Evaluate joints, richer shapes, continuous collision, and advanced engine features based on real projects and performance data.

## Compatibility

- Existing sprites remain non-physics or use legacy behavior unless configured.
- Existing collision APIs keep their documented coordinate and naming semantics.
- New defaults must not make static decorations fall or move.
- Serialization accepts older project assets without requiring new fields.
- Web and native implementations expose equivalent game behavior where possible.

## Core concepts

### Physics control

A sprite selects an appropriate body behavior: static for immovable geometry, kinematic/character-style for code-driven motion, dynamic for simulation-driven motion, or no physics for decorative elements. Velocity, gravity scale, forces/impulses, and body activation are applied only where meaningful for that mode.

`AddImpulse(Jx, Jy)` accumulates a one-shot momentum change, consumed on the next dynamic physics tick: `delta_v = J / mass`. It is independent of the physics tick rate (30, 60, or 120 Hz); gravity and drag still integrate over time normally. Impulse units are mass × pixels/second, with positive X right and positive Y up. A mass of 2 receives half the velocity change of a mass of 1. The existing near-zero-mass fallback uses an effective mass of 1. Other body modes ignore the call. Multiple calls before a tick add together and are consumed only once.

This corrects the previous extra multiplication by the tick duration. Old impulse values tuned for that behavior must be retuned; at 60 Hz the same impulse now produces 60 times the initial velocity change. For a mass-1 upward jump, use `AddImpulse(0, 300)`.

### Colliders

Collider shape and trigger/sensor behavior are independent from visual appearance. Shapes are defined in sprite-local coordinates and transformed once by the engine. Collision layers describe what a body is; masks describe what it interacts with.

### Queries

Queries cover common needs such as checking contacts, ray/shape tests, finding nearby objects, and obtaining collision details. Query results must use SPX world coordinates and stable sprite identities rather than leaking Godot node pointers.

Sprite sensing is independent of physical response:

- By default (`touchByShape: false`), `touching(sprite)`, `touching(name)` and `onTouchStart` use the same costume-pixel overlap test, whether `physics` is enabled or not. Body colliders still control movement and blocking; a sprite with `collisionShapeType: "none"` can still be sensed.
- Setting either shape type to `"none"` removes its native geometry, including from raycasts. Re-enabling it does not restore a previous shape; configure a shape to restore it. Pixel sensing still works without geometry.
- With `touchByShape: true`, sprite sensing uses trigger shapes instead. This is useful for detection zones extending beyond a costume. Body colliders do not define the sensing area. `triggerShapeType: "none"` supplies no sensing geometry, so queries and touch events exclude that sprite; enabling notifications does not create a shape. Disabling notifications for an existing shape does not remove it from explicit queries.
- Pixel events find candidates from current visual bounds, not custom trigger shapes. A small, offset or absent trigger cannot cut off visible pixel contact. `SetTriggerEnabled(false)` and trigger layers/masks filter event notifications; an explicit `touching` query does not require an event subscription or matching masks. A dragged target is excluded from queries and event dispatch, but can still sense other sprites itself. Releasing a drag does not replay an overlap event suppressed during the drag.

`onTouchStart` reports an overlap transition, not a physics-solver contact. For example, a body can rest on a floor without overlapping its pixels; use `IsOnFloor` for grounded state. Queries use the current state, so moving or hiding a sprite after contact detection can change the result. Pixel precision applies to both sensing APIs; lower precision can miss small overlaps.

Stage and camera edge queries and bounces also follow `touchByShape`. By default, the engine checks the current frame bounds first and only examines the costume silhouette if the frame reaches an edge. Pixel mode works without a trigger. Transparent or unreadable frames report no contact. The silhouette uses every row regardless of `pixelCollisionPrecision`. In shape mode, sensing excludes automatic trigger padding and bouncing uses the full trigger bounds. In both modes, `touching(Edge)` requires crossing an edge and `bounceOffEdge` includes exact contact.

The shape-clearing binding requires a matching native/Web runtime. Older native runtimes are rejected during initialization rather than calling a missing function.

### Tile maps

Tile-map APIs should support reading/writing tiles, converting between cell and world coordinates, configuring collision, and applying bulk edits efficiently. Web builds should batch large edits rather than making one bridge call per tile.

## Usage guidance

### Choosing a mode

- Use no physics for backgrounds and UI-like decorations.
- Use static bodies for floors, walls, and fixed obstacles.
- Use kinematic/character motion for player-controlled platform movement.
- Use dynamic bodies for boxes, debris, and objects driven by forces.
- Use triggers for checkpoints, pickups, water regions, and detection zones.

### Performance

Prefer simple collision shapes, reuse objects, use layers/masks to avoid irrelevant pairs, and avoid polling every sprite when an event or spatial query is sufficient. Batch tile-map updates. Do not create and destroy large numbers of physics bodies every frame.

### Common problems

If visuals and collisions disagree, inspect costume anchors and coordinate conversion. If objects pass through thin geometry, reduce per-tick movement or use the supported continuous/shape-cast approach. If a body does not collide, compare both objects' layers and masks and confirm that a trigger was not used accidentally.

## Example scenarios

### Patrol enemy

Use code-driven horizontal velocity, a floor/edge query, and collision events to reverse direction.

### Platform game

Use character-style movement, gravity, grounded-state queries, and static tile or platform colliders.

### Shooting game

Use pooled projectile sprites, a simple collider or ray query, collision layers, and a lifetime/edge cleanup rule.

### Pushable box

Use a dynamic body with mass and friction, colliding with a character body and static level geometry.

### Flying effect

Use a non-physics or kinematic sprite when the path is fully scripted; do not pay for dynamic simulation unnecessarily.

### Background decoration

Disable physics and collision completely.

### Underwater region

Use a trigger volume to change gravity, damping, movement, and visual/audio effects while a sprite is inside.

### Simple AI

Combine proximity/ray queries with collision events. Keep sensing frequency proportional to gameplay needs.

### Minesweeper

Use tile-map cell data and coordinate conversion; physics bodies are not required for purely grid-based interaction.
