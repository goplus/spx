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
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goplus/spbase/mathf"
	spxfs "github.com/goplus/spx/v4/fs"
	spxlog "github.com/goplus/spx/v4/internal/base/log"
	"github.com/goplus/spx/v4/internal/core/collision"
	coreevent "github.com/goplus/spx/v4/internal/core/event"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/internal/engine/wrap"
	pkgengine "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

// Shared game runtime fixtures.

type gameTestFS map[string]string

func (f gameTestFS) Open(name string) (io.ReadCloser, error) {
	content, ok := f[name]
	if !ok {
		return nil, errors.New("file not found: " + name)
	}
	return io.NopCloser(strings.NewReader(content)), nil
}

func (gameTestFS) Close() error { return nil }

type spriteLoadTestGame struct {
	Game
}

type spriteLoadTestSprite struct {
	SpriteImpl
	*spriteLoadTestGame
}

func (*spriteLoadTestSprite) Main() {}

type stageLoadTestGame struct {
	Game
	Empty   []*stageLoadTestSprite
	Sprites []*stageLoadTestSprite
}

type stageLoadTestSprite struct {
	SpriteImpl
	*stageLoadTestGame
}

func (*stageLoadTestSprite) Main() {}

type directSpriteTestGame struct {
	Game
	DirectLoadSprite *DirectLoadSprite
}

type DirectLoadSprite struct {
	SpriteImpl
	*directSpriteTestGame
}

func (*DirectLoadSprite) Main() {}

type gameTestSpriteMgr struct {
	*spyCloneSpriteMgr
	pixelCollisionSamplingSteps []int64
}

func (m *gameTestSpriteMgr) CreateBackdrop(string) pkgengine.Object {
	return m.CreateBareSprite(mathf.Vec2{})
}

func (*gameTestSpriteMgr) DestroySprite(pkgengine.Object) bool { return true }

func (*gameTestSpriteMgr) SetScale(pkgengine.Object, mathf.Vec2) {}

func (*gameTestSpriteMgr) SetColliderRect(pkgengine.Object, mathf.Vec2, mathf.Vec2) {
}

func (*gameTestSpriteMgr) SetTriggerRect(pkgengine.Object, mathf.Vec2, mathf.Vec2) {}

func (*gameTestSpriteMgr) SetAutoTriggerRect(pkgengine.Object, mathf.Vec2, mathf.Vec2, float64) {}

func (m *gameTestSpriteMgr) SetPixelCollisionSamplingStep(step int64) {
	m.pixelCollisionSamplingSteps = append(m.pixelCollisionSamplingSteps, step)
}

type gameTestExtMgr struct {
	pkgengine.IExtMgr
}

func (*gameTestExtMgr) SetLayerSorterMode(int64) {}

type gameTestPlatformMgr struct {
	pkgengine.IPlatformMgr
}

func (*gameTestPlatformMgr) IsMainThread() bool { return true }

func (*gameTestPlatformMgr) GetWindowSize() mathf.Vec2 { return mathf.NewVec2(480, 360) }

func (*gameTestPlatformMgr) SetWindowSize(int64, int64, bool) {}

func (*gameTestPlatformMgr) SetWindowFullscreen(bool) {}

func (*gameTestPlatformMgr) SetMaxFps(int64) {}

func (*gameTestPlatformMgr) SetStageMetrics(mathf.Vec2, float64) {}
func (*gameTestPlatformMgr) SetStretch(bool, int64, int64)       {}

func (*gameTestPlatformMgr) SetDebugMode(bool) {}

type gameTestCameraMgr struct {
	pkgengine.ICameraMgr
}

func (*gameTestCameraMgr) SetCameraZoom(mathf.Vec2) {}

func (*gameTestCameraMgr) SetCameraLimit(int64, int64) {}

func (*gameTestCameraMgr) SetCameraSmoothing(bool) {}

type gameTestInputMgr struct {
	pkgengine.IInputMgr
}

func (*gameTestInputMgr) GetGlobalMousePos() mathf.Vec2 { return mathf.Vec2{} }

func (*gameTestInputMgr) GetMouseState(int64) bool { return false }

type gameTestPenMgr struct {
	pkgengine.IPenMgr
}

func (*gameTestPenMgr) DestroyAllPens() {}

func (*gameTestPenMgr) SetCanvasSize(int64, int64) {}

type gameTestPhysicsMgr struct {
	pkgengine.IPhysicsMgr
	collisionModes []bool
}

func (m *gameTestPhysicsMgr) SetCollisionSystemType(byPixel bool) {
	m.collisionModes = append(m.collisionModes, byPixel)
}

func (*gameTestPhysicsMgr) SetGlobalGravity(float64) {}

func (*gameTestPhysicsMgr) SetGlobalFriction(float64) {}

func (*gameTestPhysicsMgr) SetGlobalAirDrag(float64) {}

type gameTestResMgr struct {
	pkgengine.IResMgr
	loadModes []bool
}

func (m *gameTestResMgr) SetLoadMode(filesystem bool) {
	m.loadModes = append(m.loadModes, filesystem)
}

func (*gameTestResMgr) HasFile(string) bool { return false }

func (*gameTestResMgr) GetBoundFromAlpha(string) mathf.Rect2 {
	return mathf.Rect2{Size: mathf.NewVec2(10, 10)}
}

type gameTestTilemapparserMgr struct {
	pkgengine.ITilemapparserMgr
	loadedPath   string
	reject       bool
	destroyCalls int
}

func setupTilemapParser(t *testing.T) *gameTestTilemapparserMgr {
	t.Helper()
	previous := pkgengine.TilemapparserMgr
	parser := &gameTestTilemapparserMgr{}
	pkgengine.TilemapparserMgr = parser
	t.Cleanup(func() { pkgengine.TilemapparserMgr = previous })
	return parser
}

func (m *gameTestTilemapparserMgr) ReplaceTilemap(path string) bool {
	m.loadedPath = path
	return !m.reject
}

func (m *gameTestTilemapparserMgr) DestroyAllTilemaps() { m.destroyCalls++ }

const testSpriteConfig = `{"costumes":[{"name":"idle","imageWidth":10,"imageHeight":10}]}`

func setupGameTestRuntime(t *testing.T, files gameTestFS, game Gamer, sprites []Sprite, physics bool) *Game {
	t.Helper()

	cloneMgr := setupCloneSpriteMgr(t)
	originalExtMgr := pkgengine.ExtMgr
	originalPlatformMgr := pkgengine.PlatformMgr
	originalCameraMgr := pkgengine.CameraMgr
	originalInputMgr := pkgengine.InputMgr
	originalPenMgr := pkgengine.PenMgr
	originalPhysicsMgr := pkgengine.PhysicsMgr
	originalResMgr := pkgengine.ResMgr
	pkgengine.SpriteMgr = &gameTestSpriteMgr{spyCloneSpriteMgr: cloneMgr}
	pkgengine.ExtMgr = &gameTestExtMgr{}
	pkgengine.PlatformMgr = &gameTestPlatformMgr{}
	pkgengine.CameraMgr = &gameTestCameraMgr{}
	pkgengine.InputMgr = &gameTestInputMgr{}
	pkgengine.PenMgr = &gameTestPenMgr{}
	pkgengine.PhysicsMgr = &gameTestPhysicsMgr{}
	pkgengine.ResMgr = &gameTestResMgr{}
	t.Cleanup(func() {
		pkgengine.SpriteMgr = cloneMgr
		pkgengine.ExtMgr = originalExtMgr
		pkgengine.PlatformMgr = originalPlatformMgr
		pkgengine.CameraMgr = originalCameraMgr
		pkgengine.InputMgr = originalInputMgr
		pkgengine.PenMgr = originalPenMgr
		pkgengine.PhysicsMgr = originalPhysicsMgr
		pkgengine.ResMgr = originalResMgr
	})

	originalGame := engine.GetGame()
	originalBounds := cachedBounds
	t.Cleanup(func() {
		engine.SetGame(originalGame)
		cachedBounds = originalBounds
	})
	installRuntimeScheduler(t, coroutine.New(nil), engine.ClearAllSprites)
	cachedBounds = make(map[string]mathf.Rect2)

	base := game.baseGame().initGame(sprites)
	engine.SetGame(base)
	base.gamer = game
	base.startLoad(files)
	base.soundMgr.Init(&fakeAudioBackend{})
	base.physicsEnabled = physics
	base.lifecycle.loaded.Store(true)

	return base
}

func setupStageLoadTestGame(t *testing.T, files gameTestFS) *stageLoadTestGame {
	t.Helper()
	game := &stageLoadTestGame{}
	setupGameTestRuntime(t, files, game, []Sprite{&stageLoadTestSprite{}}, false)
	return game
}

// Sprite configuration and generated layouts.

type layoutInterfaceOwnerSprite struct {
	SpriteImpl
	//lint:ignore U1000 The unexported owner field is exercised through reflection.
	owner any
}

func (*layoutInterfaceOwnerSprite) Main() {}

type layoutInvalidOwnerSprite struct {
	SpriteImpl
	//lint:ignore U1000 Layout validation inspects this invalid owner type through reflection.
	owner *int
}

func (*layoutInvalidOwnerSprite) Main() {}

func TestPrepareSpriteRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name       string
		configJSON string
		want       string
	}{
		{
			name:       "null animation",
			configJSON: `{"costumeSet":{"nx":1},"fAnimations":{"walk":null}}`,
			want:       `fAnimations["walk"] is null`,
		},
		{
			name:       "missing frame name",
			configJSON: `{"costumeSet":{"nx":1},"fAnimations":{"walk":{"frameFrom":"missing"}}}`,
			want:       `fAnimations["walk"].frameFrom references missing costume "missing"`,
		},
		{
			name:       "frame index out of range",
			configJSON: `{"costumeSet":{"nx":1},"fAnimations":{"walk":{"frameTo":1}}}`,
			want:       `fAnimations["walk"].frameTo index 1 is outside 1 costumes`,
		},
		{
			name:       "missing costume declaration",
			configJSON: `{}`,
			want:       "configuration must define costumes, costumeSet, or costumeMPSet",
		},
		{
			name:       "multiple invalid animations use stable order",
			configJSON: `{"costumeSet":{"nx":1},"fAnimations":{"z":null,"a":null}}`,
			want:       `fAnimations["a"] is null`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			files := gameTestFS{"sprites/Sprite/index.json": test.configJSON}
			gamer := reflect.ValueOf(&spriteLoadTestGame{}).Elem()
			_, err := prepareSprite(files, "Sprite", reflect.TypeFor[spriteLoadTestSprite](), gamer)
			if err == nil {
				t.Fatal("sprite preparation accepted invalid config")
			}

			want := `sprite config "Sprite": ` + test.want
			if err.Error() != want {
				t.Fatalf("sprite preparation error = %q, want %q", err, want)
			}
		})
	}
}

func TestPrepareSpriteConfigBuildsStableAnimationDefinitions(t *testing.T) {
	sourceAnimation := &coreproject.AniConfig{FrameFrom: "idle", FrameTo: "walk"}
	source := coreproject.SpriteConfig{
		Costumes: []*coreproject.CostumeConfig{{Name: "idle"}, {Name: "walk"}},
		FAnimations: map[string]*coreproject.AniConfig{
			"walk": sourceAnimation,
		},
	}
	sourceSnapshot := *sourceAnimation

	first, err := prepareSpriteConfig(&source)
	if err != nil {
		t.Fatal(err)
	}
	second, err := prepareSpriteConfig(&source)
	if err != nil {
		t.Fatal(err)
	}

	firstAnimation := first.config.FAnimations["walk"]
	secondAnimation := second.config.FAnimations["walk"]
	if firstAnimation == sourceAnimation || secondAnimation == sourceAnimation || firstAnimation == secondAnimation {
		t.Fatal("preparation reused a mutable input or prior prepared animation definition")
	}
	if !reflect.DeepEqual(*sourceAnimation, sourceSnapshot) {
		t.Fatalf("preparation mutated source animation: got %+v, want %+v", *sourceAnimation, sourceSnapshot)
	}
	if !reflect.DeepEqual(*firstAnimation, *secondAnimation) {
		t.Fatalf("repeated preparation differs: first=%+v second=%+v", *firstAnimation, *secondAnimation)
	}
	if firstAnimation.FrameFps != 25 || firstAnimation.TurnToDuration != 1 || firstAnimation.StepDuration != 0.01 ||
		firstAnimation.IFrameFrom != 0 || firstAnimation.IFrameTo != 1 || firstAnimation.Speed != 1 ||
		firstAnimation.Duration != 2.0/25 {
		t.Fatalf("prepared animation = %+v", *firstAnimation)
	}

	definitionSnapshot := *firstAnimation
	sprite := &SpriteImpl{name: "Sprite"}
	sprite.costumes = []*costume{newCostumeWithSize(1, 1), newCostumeWithSize(1, 1)}
	animation := &animationComponent{}
	animation.initialize(sprite, &first.config)
	child := animation.cloneFor(&SpriteImpl{name: "child"})
	grandchild := child.cloneFor(&SpriteImpl{name: "grandchild"})
	if child.shared != animation.shared || grandchild.shared != animation.shared {
		t.Fatal("animation clones did not share the prepared definitions")
	}
	if !reflect.DeepEqual(*firstAnimation, definitionSnapshot) {
		t.Fatalf("initialization or cloning mutated prepared animation: got %+v, want %+v", *firstAnimation, definitionSnapshot)
	}
}

func TestPrepareSpriteConfigAcceptsSupportedLayouts(t *testing.T) {
	tests := []coreproject.SpriteConfig{
		{Costumes: []*coreproject.CostumeConfig{{Name: "idle"}}},
		{CostumeSet: &coreproject.CostumeSet{Nx: 2}},
		{CostumeMPSet: &coreproject.CostumeMPSet{Parts: []coreproject.CostumeSetPart{{Nx: 1}, {Nx: 2}}}},
		{
			CostumeSet: &coreproject.CostumeSet{Nx: 2, Items: []coreproject.CostumeSetItem{{NamePrefix: "walk", N: 2}}},
			FAnimations: map[string]*coreproject.AniConfig{
				"walk": {FrameFrom: "walk0", FrameTo: "walk1"},
			},
		},
	}

	for i := range tests {
		if _, err := prepareSpriteConfig(&tests[i]); err != nil {
			t.Errorf("prepareSpriteConfig(config %d) error = %v", i, err)
		}
	}
}

func TestPrepareSpriteConfigRejectsInvalidLayout(t *testing.T) {
	tests := []struct {
		name      string
		config    coreproject.SpriteConfig
		wantError string
	}{
		{
			name:      "empty costumes",
			config:    coreproject.SpriteConfig{Costumes: []*coreproject.CostumeConfig{}},
			wantError: "costumes must not be empty",
		},
		{
			name:      "null costume",
			config:    coreproject.SpriteConfig{Costumes: []*coreproject.CostumeConfig{nil}},
			wantError: "costumes[0] is null",
		},
		{
			name:      "invalid costume set frame count",
			config:    coreproject.SpriteConfig{CostumeSet: &coreproject.CostumeSet{}},
			wantError: "invalid frame count 0",
		},
		{
			name: "incomplete costume set items",
			config: coreproject.SpriteConfig{CostumeSet: &coreproject.CostumeSet{
				Nx:    2,
				Items: []coreproject.CostumeSetItem{{NamePrefix: "idle", N: 1}},
			}},
			wantError: "incomplete frame loading",
		},
		{
			name:      "empty multipart costume set",
			config:    coreproject.SpriteConfig{CostumeMPSet: &coreproject.CostumeMPSet{}},
			wantError: "costumeMPSet.parts must not be empty",
		},
		{
			name: "animation references missing costume",
			config: coreproject.SpriteConfig{
				CostumeSet: &coreproject.CostumeSet{Nx: 1},
				FAnimations: map[string]*coreproject.AniConfig{
					"walk": {FrameFrom: "missing", FrameTo: "0"},
				},
			},
			wantError: `frameFrom references missing costume "missing"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := prepareSpriteConfig(&test.config)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("prepareSpriteConfig error = %v, want substring %q", err, test.wantError)
			}
		})
	}
}

func TestSpriteTypeRejectsNonStructTypes(t *testing.T) {
	for _, typ := range []reflect.Type{nil, reflect.TypeFor[int](), reflect.TypeFor[*SpriteImpl]()} {
		layout, err := inspectSpriteType(typ)
		if layout != nil || err == nil || !strings.Contains(err.Error(), "must be a struct") {
			t.Fatalf("inspectSpriteType(%v) = %v, %v; want no layout and a struct type error", typ, layout, err)
		}
	}
}

func TestPrepareSpriteOwner(t *testing.T) {
	files := gameTestFS{"sprites/owner/index.json": testSpriteConfig}
	game := setupStageLoadTestGame(t, files)
	for _, test := range []struct {
		name          string
		sprite        reflect.Value
		unaddressable bool
		want          string
	}{
		{"missing", reflect.ValueOf(&struct{ SpriteImpl }{}).Elem(), false, "missing owner field"},
		{"unaddressable game", reflect.ValueOf(&layoutInterfaceOwnerSprite{}).Elem(), true, "not addressable"},
		{"wrong type", reflect.ValueOf(&struct {
			SpriteImpl
			Owner *int
		}{}).Elem(), false, "cannot hold"},
		{"unexported interface", reflect.ValueOf(&layoutInterfaceOwnerSprite{}).Elem(), false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			gamer := reflect.ValueOf(&game.Game).Elem()
			if test.unaddressable {
				gamer = reflect.Zero(gamer.Type())
			}
			prepared, err := prepareSprite(files, "owner", test.sprite.Type(), gamer)
			if test.want != "" {
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("error=%v, want %q", err, test.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			sprite := test.sprite.Addr().Interface().(Sprite)
			game.loadPreparedSprite(sprite, "owner", gamer, &prepared)
			owner := coreproject.WritableField(test.sprite.Field(spriteOwnerField))
			if owner.Interface() != gamer.Addr().Interface() {
				t.Fatal("owner does not reference the original game")
			}
		})
	}
}

func TestPrepareSpriteRejectsInvalidLayout(t *testing.T) {
	gamer := reflect.ValueOf(&Game{}).Elem()
	files := gameTestFS{"sprites/invalid/index.json": testSpriteConfig}
	for _, test := range []struct {
		name string
		typ  reflect.Type
		want string
	}{
		{"owner", reflect.TypeFor[layoutInvalidOwnerSprite](), "cannot hold"},
		{"implementation", reflect.TypeFor[spriteWithoutImplementation](), "missing SpriteImpl"},
	} {
		t.Run(test.name, func(t *testing.T) {
			plan, err := prepareSprite(files, "invalid", test.typ, gamer)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
			if !reflect.ValueOf(plan).IsZero() {
				t.Fatal("layout rejection returned a partial sprite plan")
			}
		})
	}
}

// Project preparation and prototype ownership.

type projectTestGame struct {
	Game
	projectTestSprite *projectTestSprite
	Dynamic           Sprite
	Value             projectTestSprite
	Last              *projectTestSprite
	Items             []*projectTestSprite
}

type projectTestSprite struct {
	SpriteImpl
	*projectTestGame
	marker string
}

func (*projectTestSprite) Main() {}

type recordingProjectFS struct {
	files map[string]string
	reads []string
}

func (fs *recordingProjectFS) Open(name string) (io.ReadCloser, error) {
	fs.reads = append(fs.reads, name)
	content, ok := fs.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(strings.NewReader(content)), nil
}

func (*recordingProjectFS) Close() error { return nil }

type prototypeConflictGame struct {
	Game
	//lint:ignore U1000 Prototype discovery checks this conflicting field through reflection.
	projectTestSprite *conflictingSprite
	Items             []*projectTestSprite
}

type conflictingSprite struct {
	SpriteImpl
	*prototypeConflictGame
}

func (*conflictingSprite) Main() {}

func TestPrepareProjectRequiresAddressableGame(t *testing.T) {
	game := &Game{}
	fs := &recordingProjectFS{}
	for _, entries := range [][]any{nil, {"Lazy"}} {
		_, err := game.prepareProject(fs, &coreproject.ProjectConfig{Zorder: entries}, reflect.Zero(reflect.TypeFor[Game]()))
		if err == nil || !strings.Contains(err.Error(), "game value is not addressable") {
			t.Fatalf("prepareProject error = %v, want original game addressability error", err)
		}
		if len(fs.reads) != 0 {
			t.Fatalf("unaddressable game read sprite configuration: %v", fs.reads)
		}
	}
}

func TestAllocSpriteFieldsUsesGeneratedStorage(t *testing.T) {
	original := &projectTestSprite{marker: "original"}
	holder := struct {
		pointer *projectTestSprite
		iface   Sprite
		value   projectTestSprite
	}{pointer: original, iface: original, value: projectTestSprite{marker: "value"}}
	game := Game{spriteTypes: map[string]reflect.Type{
		"pointer": reflect.TypeFor[projectTestSprite](),
		"iface":   reflect.TypeFor[projectTestSprite](),
		"value":   reflect.TypeFor[projectTestSprite](),
	}}
	fields := reflect.ValueOf(&holder).Elem()
	for i, wantName := range []string{"pointer", "iface", "value"} {
		name, sprite := game.allocSpriteField(fields, i)
		want := []Sprite{holder.pointer, holder.iface, &holder.value}[i]
		if name != wantName || sprite == nil || sprite != want {
			t.Fatalf("field %q = %v, want %q bound to its live field", name, sprite, wantName)
		}
	}
	if holder.pointer == original || holder.iface == original || holder.pointer == holder.iface {
		t.Fatal("pointer and interface fields did not receive separate fresh sprites")
	}
	if holder.value.marker != "value" || original.marker != "original" {
		t.Fatal("allocation changed value fields or previously referenced sprites")
	}
}

func TestPrepareSpriteFieldsReturnsFirstError(t *testing.T) {
	game := &struct {
		Game
		Skipped *spriteLoadTestSprite
		Data    any
		First   *spriteLoadTestSprite
		Later   *spriteLoadTestSprite
	}{}
	game.spriteTypes = map[string]reflect.Type{
		"Data":  reflect.TypeFor[int](),
		"First": reflect.TypeFor[spriteLoadTestSprite](),
		"Later": reflect.TypeFor[spriteLoadTestSprite](),
	}
	fs := &recordingProjectFS{}

	_, err := game.prepareProject(fs, &coreproject.ProjectConfig{}, reflect.ValueOf(game).Elem())
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), `load sprite "First"`) {
		t.Fatalf("prepareProject error = %v, want named sprite error wrapping os.ErrNotExist", err)
	}
	if game.Skipped != nil || game.First != nil || game.Data != nil || game.Later != nil {
		t.Fatal("failed preparation changed live fields")
	}
	if want := []string{"sprites/First/index.json"}; !reflect.DeepEqual(fs.reads, want) {
		t.Fatalf("resource reads = %v, want %v", fs.reads, want)
	}
}

func TestPrepareProjectReusesSpriteConfigurationAcrossStageEntries(t *testing.T) {
	game := &projectTestGame{}
	game.spriteTypes = map[string]reflect.Type{"projectTestSprite": reflect.TypeFor[projectTestSprite]()}
	fs := &recordingProjectFS{files: map[string]string{
		"sprites/projectTestSprite/index.json": testSpriteConfig,
	}}
	group := coreproject.StageShape{"type": "sprites", "target": "Items", "items": []any{coreproject.StageShape{"x": 1.0}}}
	project := &coreproject.ProjectConfig{Zorder: []any{"projectTestSprite", group, group, "projectTestSprite"}}

	plan, err := game.prepareProject(fs, project, reflect.ValueOf(game).Elem())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.sprites) != 1 || len(plan.stage) != 4 {
		t.Fatalf("prepared %d prototypes and %d stage entries", len(plan.sprites), len(plan.stage))
	}
	if want := []string{"sprites/projectTestSprite/index.json"}; !reflect.DeepEqual(fs.reads, want) {
		t.Fatalf("resource reads = %v, want %v", fs.reads, want)
	}
	if game.projectTestSprite != nil || game.Items != nil || len(game.spritePrototypes) != 0 || len(game.scene.items) != 0 {
		t.Fatal("successful preparation published fields or stage state")
	}
}

func TestPrepareProjectReadsTilemapOnceAndKeepsDecoratorOptional(t *testing.T) {
	nativeReads := []string{"map/tilemap.json", "map/decorator.json"}
	for _, test := range []struct {
		name, path       string
		files            map[string]string
		reads            []string
		wantErr, missing bool
	}{
		{"legacy", "map.json", map[string]string{"map.json": `{}`}, []string{"map.json"}, false, false},
		{"native", "map", map[string]string{"map/tilemap.json": `{"layers":[]}`, "map/decorator.json": `{}`}, nativeReads, false, false},
		{"missing decorator", "map", map[string]string{"map/tilemap.json": `{"layers":[]}`}, nativeReads, true, true},
		{"invalid decorator", "map", map[string]string{"map/tilemap.json": `{"layers":[]}`, "map/decorator.json": `{`}, nativeReads, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			game := &projectTestGame{}
			game.spritePrototypes = map[string]Sprite{"Existing": &projectTestSprite{}}
			fs := &recordingProjectFS{files: test.files}
			project := &coreproject.ProjectConfig{TilemapPath: test.path, Zorder: []any{"Existing"}}
			plan, err := game.prepareProject(fs, project, reflect.ValueOf(game).Elem())
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(fs.reads, test.reads) {
				t.Fatalf("resource reads = %v, want %v", fs.reads, test.reads)
			}
			if (plan.tilemap.DecoratorErr != nil) != test.wantErr || errors.Is(plan.tilemap.DecoratorErr, os.ErrNotExist) != test.missing {
				t.Fatalf("decorator error = %v", plan.tilemap.DecoratorErr)
			}
			if len(plan.stage) != 1 || plan.tilemap.IsNative() != (test.path == "map") {
				t.Fatal("tilemap preparation did not retain its format or proceed to stage preparation")
			}
			if test.path == "map.json" && plan.tilemap.Legacy == nil {
				t.Fatal("legacy tilemap data was not retained")
			}
		})
	}
}

func TestPrepareProjectEmptyGroupDoesNotReadPrototype(t *testing.T) {
	original := &projectTestSprite{}
	game := &projectTestGame{Items: []*projectTestSprite{original}}
	fs := &recordingProjectFS{}
	project := &coreproject.ProjectConfig{Zorder: []any{
		coreproject.StageShape{"type": "sprites", "target": "Items", "items": []any{}},
	}}
	plan, err := game.prepareProject(fs, project, reflect.ValueOf(game).Elem())
	if err != nil {
		t.Fatal(err)
	}
	if len(fs.reads) != 0 || len(plan.sprites) != 0 {
		t.Fatalf("empty group read resources %v or prepared a prototype", fs.reads)
	}
	if len(plan.stage) != 1 {
		t.Fatalf("prepared %d stage entries, want 1", len(plan.stage))
	}
	entry := plan.stage[0].sprite
	field := reflect.TypeFor[projectTestGame]().Field(entry.field)
	if field.Name != "Items" || entry.properties == nil || len(entry.properties) != 0 {
		t.Fatal("preparation lost the empty group's target or empty items")
	}
	if len(game.Items) != 1 || game.Items[0] != original {
		t.Fatal("preparation replaced the live group")
	}
}

func TestPrepareProjectRejectsNilCachedPrototype(t *testing.T) {
	for _, entry := range []any{
		"projectTestSprite",
		coreproject.StageShape{"type": "sprites", "target": "Items", "items": []any{coreproject.StageShape{}}},
	} {
		game := &projectTestGame{}
		game.spritePrototypes = map[string]Sprite{"projectTestSprite": (*projectTestSprite)(nil)}
		_, err := game.prepareProject(&recordingProjectFS{}, &coreproject.ProjectConfig{Zorder: []any{entry}}, reflect.ValueOf(game).Elem())
		if err == nil || !strings.Contains(err.Error(), "projectTestSprite") {
			t.Errorf("typed-nil prototype with entry %v: error = %v, want preflight rejection", entry, err)
		}
	}
}

func TestPrepareProjectRejectsPrototypeTypeCollision(t *testing.T) {
	for _, cached := range []bool{false, true} {
		t.Run(map[bool]string{false: "prepared field", true: "cached prototype"}[cached], func(t *testing.T) {
			game := &prototypeConflictGame{}
			if cached {
				game.spritePrototypes = map[string]Sprite{"projectTestSprite": &conflictingSprite{}}
			} else {
				game.spriteTypes = map[string]reflect.Type{"projectTestSprite": reflect.TypeFor[conflictingSprite]()}
			}
			fs := &recordingProjectFS{files: map[string]string{
				"sprites/projectTestSprite/index.json": testSpriteConfig,
			}}
			project := &coreproject.ProjectConfig{Zorder: []any{
				coreproject.StageShape{"type": "sprites", "target": "Items", "items": []any{coreproject.StageShape{}}},
			}}
			_, err := game.prepareProject(fs, project, reflect.ValueOf(game).Elem())
			if err == nil || !strings.Contains(err.Error(), "projectTestSprite") {
				t.Fatalf("prototype type collision error = %v, want preflight rejection", err)
			}
		})
	}
}

func TestPrepareProjectFailurePreservesLiveGame(t *testing.T) {
	for _, test := range []struct {
		name    string
		last    string
		project coreproject.ProjectConfig
		want    string
	}{
		{
			name: "late sprite configuration",
			last: `{"costumes":[null]}`,
			want: `load sprite "Last"`,
		},
		{
			name:    "tilemap before stage",
			last:    testSpriteConfig,
			project: coreproject.ProjectConfig{TilemapPath: "broken.json", Zorder: []any{"Missing"}},
			want:    `load tilemap "broken.json"`,
		},
		{
			name:    "late stage entry",
			last:    testSpriteConfig,
			project: coreproject.ProjectConfig{Zorder: []any{"projectTestSprite", coreproject.StageShape{}}},
			want:    `zorder[1]: invalid stage shape type`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			original := &projectTestSprite{marker: "pointer"}
			dynamic := &projectTestSprite{marker: "interface"}
			last := &projectTestSprite{marker: "last"}
			game := &projectTestGame{
				projectTestSprite: original,
				Dynamic:           dynamic,
				Value:             projectTestSprite{marker: "value"},
				Last:              last,
				Items:             []*projectTestSprite{original},
			}
			game.spriteTypes = make(map[string]reflect.Type)
			for _, name := range []string{"projectTestSprite", "Dynamic", "Value", "Last", "Missing"} {
				game.spriteTypes[name] = reflect.TypeFor[projectTestSprite]()
			}
			game.spritePrototypes = map[string]Sprite{"Existing": original}
			game.scene.items = []Shape{&original.SpriteImpl}
			beforeValue := &projectTestSprite{marker: "value"}
			fs := &recordingProjectFS{files: map[string]string{
				"sprites/projectTestSprite/index.json": testSpriteConfig,
				"sprites/Dynamic/index.json":           testSpriteConfig,
				"sprites/Value/index.json":             testSpriteConfig,
				"sprites/Last/index.json":              test.last,
				"broken.json":                          `{`,
			}}

			_, err := game.prepareProject(fs, &test.project, reflect.ValueOf(game).Elem())
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("prepareProject error = %v, want %q", err, test.want)
			}
			if game.projectTestSprite != original || game.Dynamic != dynamic || game.Last != last || !reflect.DeepEqual(&game.Value, beforeValue) {
				t.Fatal("preparation changed pointer, interface, or value sprite fields")
			}
			if original.marker != "pointer" || dynamic.marker != "interface" || last.marker != "last" || len(game.Items) != 1 || game.Items[0] != original {
				t.Fatal("preparation changed existing sprites or a stage group")
			}
			if len(game.spritePrototypes) != 1 || game.spritePrototypes["Existing"] != original || len(game.scene.items) != 1 || game.scene.items[0] != &original.SpriteImpl {
				t.Fatal("preparation published sprite prototypes or stage shapes")
			}
			wantReads := []string{
				"sprites/projectTestSprite/index.json", "sprites/Dynamic/index.json",
				"sprites/Value/index.json", "sprites/Last/index.json",
			}
			if test.project.TilemapPath != "" {
				wantReads = append(wantReads, test.project.TilemapPath)
			}
			if !reflect.DeepEqual(fs.reads, wantReads) {
				t.Fatalf("resource reads = %v, want %v", fs.reads, wantReads)
			}
		})
	}
}

func TestPrepareProjectPreservesStageFailureOrder(t *testing.T) {
	group := func(items ...any) coreproject.StageShape {
		return coreproject.StageShape{"type": "sprites", "target": "Items", "items": items}
	}
	for _, test := range []struct {
		name    string
		entries []any
		want    string
		reads   []string
	}{
		{"lazy prototype before later shape", []any{"Missing", coreproject.StageShape{}}, `zorder[0]: load sprite "Missing"`, []string{"sprites/Missing/index.json"}},
		{"group prototype before later shape", []any{group(coreproject.StageShape{}), coreproject.StageShape{}}, `zorder[0]: load sprite "projectTestSprite"`, []string{"sprites/projectTestSprite/index.json"}},
		{"group items before prototype", []any{group(coreproject.StageShape{}, 42)}, `zorder[0]: stage sprites target "Items" item[1]`, nil},
		{"shape before later prototype", []any{coreproject.StageShape{}, "Missing"}, `zorder[0]: invalid stage shape type`, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			game := &projectTestGame{}
			game.spriteTypes = map[string]reflect.Type{"Missing": reflect.TypeFor[projectTestSprite]()}
			fs := &recordingProjectFS{}
			_, err := game.prepareProject(fs, &coreproject.ProjectConfig{Zorder: test.entries}, reflect.ValueOf(game).Elem())
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("prepareProject error = %v, want %q", err, test.want)
			}
			if !reflect.DeepEqual(fs.reads, test.reads) {
				t.Fatalf("resource reads = %v, want %v", fs.reads, test.reads)
			}
		})
	}
}

// Stage layers, proxy initialization and touch targets.

type collisionLayerOrderGame struct {
	Game
}

type stageLayerOrderGame struct {
	Game
	Middle *collisionLayerOrderSprite
	Group  []*collisionLayerOrderSprite
}

type collisionLayerOrderSprite struct {
	SpriteImpl
	onMain func()
}

func (s *collisionLayerOrderSprite) Main() {
	if s.onMain != nil {
		s.onMain()
	}
}

func newCollisionLayerOrderSprite(g *Game, name string, onMain func()) *collisionLayerOrderSprite {
	sprite := &collisionLayerOrderSprite{onMain: onMain}
	sprite.g = g
	sprite.name = name
	sprite.sprite = sprite
	sprite.scriptEventBindings.bind(&g.scriptEvents, &sprite.SpriteImpl)
	sprite.components.initComponents(&sprite.SpriteImpl, &coreproject.SpriteConfig{})
	return sprite
}

func TestLoadStageEntriesReservesLayerZeroForPen(t *testing.T) {
	const penCanvasLayer = 0

	var game Game
	game.scene.init()

	back := newCollisionLayerOrderSprite(&game, "Back", nil)
	front := newCollisionLayerOrderSprite(&game, "Front", nil)
	game.spritePrototypes = map[string]Sprite{
		"Back":  back,
		"Front": front,
	}

	sprites, err := game.loadStageEntries(reflect.Value{}, []any{"Back", "Front"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(sprites), 2; got != want {
		t.Fatalf("loaded sprite count = %d, want %d", got, want)
	}
	if got, want := back.runtimeState.layer, penCanvasLayer+1; got != want {
		t.Fatalf("back layer = %d, want %d", got, want)
	}
	if got, want := front.runtimeState.layer, penCanvasLayer+2; got != want {
		t.Fatalf("front layer = %d, want %d", got, want)
	}
	if !back.runtimeState.isLayerDirty || !front.runtimeState.isLayerDirty {
		t.Fatal("loaded sprite layers must be marked dirty for engine synchronization")
	}
}

func TestLoadStageEntriesAssignsContiguousLayersToExpandedStageSprites(t *testing.T) {
	setupCloneSpriteMgr(t)

	var game stageLayerOrderGame
	game.scene.init()

	back := newCollisionLayerOrderSprite(&game.Game, "Back", nil)
	front := newCollisionLayerOrderSprite(&game.Game, "Front", nil)
	game.Middle = newCollisionLayerOrderSprite(&game.Game, "Middle", nil)
	groupProto := newCollisionLayerOrderSprite(&game.Game, "collisionLayerOrderSprite", nil)
	groupProto.visualObject.initWithSize(1, 1)
	groupProto.physics().bodyCollider.Type = collision.ColliderNone
	groupProto.physics().triggerCollider.Type = collision.ColliderNone
	game.spritePrototypes = map[string]Sprite{
		"Back":                      back,
		"Front":                     front,
		"collisionLayerOrderSprite": groupProto,
	}

	sprites, err := game.loadStageEntries(reflect.ValueOf(&game).Elem(), []any{
		"Back",
		coreproject.StageShape{
			"type":   "sprites",
			"target": "Group",
			"items": []any{
				coreproject.StageShape{"x": float64(-10)},
				coreproject.StageShape{"x": float64(10)},
			},
		},
		coreproject.StageShape{"type": "sprite", "target": "Middle"},
		"Front",
	})
	if err != nil {
		t.Fatal(err)
	}

	if got, want := len(sprites), 5; got != want {
		t.Fatalf("loaded sprite count = %d, want %d", got, want)
	}
	if got, want := len(game.Group), 2; got != want {
		t.Fatalf("expanded group size = %d, want %d", got, want)
	}

	wantOrder := []Shape{
		spriteOf(back),
		spriteOf(game.Group[0]),
		spriteOf(game.Group[1]),
		spriteOf(game.Middle),
		spriteOf(front),
	}
	if got := game.getAllShapes(); !reflect.DeepEqual(got, wantOrder) {
		t.Fatalf("loaded shape order = %v, want %v", got, wantOrder)
	}
	for i, shape := range wantOrder {
		spr := shape.(*SpriteImpl)
		if got, want := spr.runtimeState.layer, firstSpriteLayer+i; got != want {
			t.Fatalf("sprite %d layer = %d, want %d", i, got, want)
		}
		if !spr.runtimeState.isLayerDirty {
			t.Fatalf("sprite %d layer must be marked dirty for engine synchronization", i)
		}
	}
}

func TestInitRuntimeProxyAppliesCostumeBeforeAwake(t *testing.T) {
	var game Game
	setupCloneSpriteMgr(t)

	sprite := newCloneAwakeOrderSprite(&game, "SpriteA")

	sprite.initRuntimeProxy()

	if sprite.runtimeState.proxy == nil {
		t.Fatal("SyncSprite = nil, want initialized proxy")
	}
	if sprite.runtimeState.isCostumeDirty {
		t.Fatal("IsCostumeDirty = true, want false after initRuntimeProxy")
	}
}

func TestApplySpritePropsBeforeInitRuntimeProxy(t *testing.T) {
	var game Game
	mgr := setupCloneSpriteMgr(t)

	source := newCloneAwakeOrderSprite(&game, "SpriteA")
	source.costumeIndex = 0

	out := reflect.New(reflect.TypeOf(source).Elem()).Elem()
	shape := coreproject.StageShape{
		"visible":      false,
		"size":         2.0,
		"costumeIndex": 1.0,
	}
	properties, err := parseSpriteOverrides(shape)
	if err != nil {
		t.Fatal(err)
	}

	var dest *SpriteImpl
	dest, _ = instantiateStageSprite(out, source, properties)

	if dest == nil {
		t.Fatal("instantiateStageSprite returned nil sprite")
	}
	if dest.runtimeState.proxy == nil {
		t.Fatal("SyncSprite = nil, want initialized proxy")
	}
	if dest.runtimeState.isCostumeDirty {
		t.Fatal("IsCostumeDirty = true, want false after instantiateStageSprite")
	}
	if dest.costumeIndex != 1 {
		t.Fatalf("costumeIndex = %d, want 1", dest.costumeIndex)
	}
	if dest.spriteState.isVisible {
		t.Fatal("IsVisible = true, want false from stage shape override")
	}
	mgr.assertNoVisibleWrites(t)
	if dest.runtimeState.scale != 2 {
		t.Fatalf("Scale = %v, want 2", dest.runtimeState.scale)
	}
}

func TestInstantiateStageSpriteSkipsRuntimeCloneLifecycle(t *testing.T) {
	var game Game
	setupCloneSpriteMgr(t)
	source := newCloneAwakeOrderSprite(&game, "SpriteA")
	out := reflect.New(reflect.TypeOf(source).Elem()).Elem()
	properties, err := parseSpriteOverrides(coreproject.StageShape{"visible": true})
	if err != nil {
		t.Fatal(err)
	}
	dest, _ := instantiateStageSprite(out, source, properties)

	if dest.IsCloned() {
		t.Fatal("stage instance is marked cloned")
	}
	if dest.proxyPublication != nil {
		t.Fatal("stage instance has clone publication state")
	}
	if got := dest.CostumeIndex(); got != 1 {
		t.Fatalf("stage instance costume = %d, want 1 before awake", got)
	}
	if dest.spriteState.hasOnCloned || *source.sawAwakeInMain {
		t.Fatal("stage instantiation ran sprite Main")
	}
	if dest.runtimeState.proxy == nil {
		t.Fatal("stage instance proxy was not initialized")
	}
}

func TestRefreshTouchFiltersUsesCurrentTargets(t *testing.T) {
	game := &collisionLayerOrderGame{}
	game.autoTouchLayers = true
	game.touchFilters = map[string]*touchFilter{
		"SpriteA": {Layer: 1 << 0},
		"SpriteB": {Layer: 1 << 1},
	}

	var spriteA *collisionLayerOrderSprite
	spriteA = newCollisionLayerOrderSprite(&game.Game, "SpriteA", func() {
		delete(spriteA.physics().touchTargets, "SpriteB")
	})
	spriteB := newCollisionLayerOrderSprite(&game.Game, "SpriteB", nil)

	spriteA.physics().addTouchTargets("SpriteB")
	spriteB.physics().addTouchTargets("SpriteA")

	generation := game.lifecycle.generation()
	game.setupStageBootstrap(
		[]Sprite{spriteA, spriteB},
		&coreproject.ProjectConfig{},
		reflect.ValueOf(game).Elem(),
		generation,
	)
	game.lifecycle.runTasks(generation)
	game.refreshTouchFilters()

	if got := game.touchFilters["SpriteA"].Mask; got != 0 {
		t.Fatalf("SpriteA touch mask = %d, want 0", got)
	}
	if got := game.touchFilters["SpriteB"].Mask; got != game.touchFilters["SpriteA"].Layer {
		t.Fatalf("SpriteB touch mask = %d, want %d", got, game.touchFilters["SpriteA"].Layer)
	}
}

func TestBootstrapAppliesTouchTargetsFromMain(t *testing.T) {
	setupRuntimeScheduler(t)

	game := &collisionLayerOrderGame{}
	game.scene.init()
	game.autoTouchLayers = true
	game.touchFilters = map[string]*touchFilter{
		"SpriteA": {Layer: 1 << 0},
		"SpriteB": {Layer: 1 << 1},
	}

	var spriteA *collisionLayerOrderSprite
	spriteA = newCollisionLayerOrderSprite(&game.Game, "SpriteA", func() {
		spriteA.OnTouchStart__0("SpriteB", func() {})
	})
	spriteB := newCollisionLayerOrderSprite(&game.Game, "SpriteB", nil)
	game.scene.add(spriteOf(spriteA))
	game.scene.add(spriteOf(spriteB))

	generation := game.lifecycle.generation()
	game.setupStageBootstrap(
		[]Sprite{spriteA, spriteB},
		&coreproject.ProjectConfig{},
		reflect.ValueOf(game).Elem(),
		generation,
	)
	runBootstrapTasksWithScheduler(t, &game.Game, generation)

	if got := game.touchFilters["SpriteA"].Mask; got != game.touchFilters["SpriteB"].Layer {
		t.Fatalf("SpriteA touch mask = %d, want %d", got, game.touchFilters["SpriteB"].Layer)
	}
	if got := game.touchFilters["SpriteB"].Mask; got != 0 {
		t.Fatalf("SpriteB touch mask = %d, want 0", got)
	}
}

// Display, title and runtime fonts.

type loadGamePlatformMgr struct {
	gameTestPlatformMgr
	title                 string
	width, height, maxFPS int64
	fullscreen, stretch   bool
}

func (m *loadGamePlatformMgr) SetWindowTitle(title string) { m.title = title }

func (m *loadGamePlatformMgr) SetMaxFps(fps int64) { m.maxFPS = fps }

func (m *loadGamePlatformMgr) SetStretch(enabled bool, _, _ int64) { m.stretch = enabled }

func (m *loadGamePlatformMgr) SetWindowSize(width, height int64, _ bool) {
	m.width, m.height = width, height
}

func (m *loadGamePlatformMgr) SetWindowFullscreen(value bool) { m.fullscreen = value }

type recordingProjectFontBridge struct {
	defaultPath string
	paths       []string
	families    []string
	preferences []string
	message     string
}

func (b *recordingProjectFontBridge) ApplyProjectFonts(defaultPath string, paths, families, preferences engine.Array) string {
	b.defaultPath = defaultPath
	b.paths = paths.([]string)
	b.families = families.([]string)
	b.preferences = preferences.([]string)
	return b.message
}

func TestRuntimeTitleUsesProjectDirectory(t *testing.T) {
	projectDir := filepath.Join(t.TempDir(), "02-Dragon")
	sessionDir := filepath.Join(projectDir, ".temp")
	if err := os.MkdirAll(sessionDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sessionDir)
	t.Setenv("SPX_PROJECT_DIR", projectDir)
	t.Setenv("SPX_SCREENSHOT_KEY", "")

	for _, title := range []string{"", "My Dragon Game"} {
		t.Run(title, func(t *testing.T) {
			var game Game
			got := game.applyRuntimeConfig(Config{Title: title})
			want := title
			if want == "" {
				want = "02-Dragon (by spx)"
			}
			if got != want {
				t.Fatalf("title = %q, want %q", got, want)
			}
		})
	}
}

func TestGameDisplayConfigurationAndBackgroundMusic(t *testing.T) {
	t.Cleanup(func() { wrap.Init(engine.WaitMainThread) })
	game := setupStageLoadTestGame(t, gameTestFS{
		"sounds/主题曲/index.json": `{"path":"theme.wav"}`,
	})
	manager := &loadGamePlatformMgr{}
	pkgengine.PlatformMgr = manager
	previousScale := engine.WindowScale()
	t.Cleanup(func() {
		engine.SetWindowScale(previousScale)
		engine.SetDebugMode(false)
		spxlog.SetLevel(spxlog.LevelInfo)
	})
	project := &coreproject.ProjectConfig{
		Debug: true, FullScreen: true, WindowScale: 2, MaxFPS: 30,
		Bgm: "主题曲", Map: coreproject.MapConfig{Width: 480, Height: 360},
	}
	backend := &fakeAudioBackend{}
	game.soundMgr.Init(backend)
	gamer := reflect.ValueOf(game).Elem()
	plan, err := game.prepareProject(game.fs, project, gamer)
	if err != nil {
		t.Fatal(err)
	}
	// Applying the stage must use the settings captured during preparation.
	project.FullScreen, project.MaxFPS, project.StretchMode = false, 60, new(false)
	game.applyPreparedStage(gamer, project, game.lifecycle.generation(), &plan)
	if !manager.stretch || manager.maxFPS != 30 || game.displayState.WindowScale != 1 {
		t.Fatalf("stretch=%v maxFPS=%d scale=%v", manager.stretch, manager.maxFPS, game.displayState.WindowScale)
	}
	if !game.debugState.Debug || !manager.fullscreen || len(backend.plays) != 1 {
		t.Fatalf("debug=%v fullscreen=%v music plays=%v", game.debugState.Debug, manager.fullscreen, backend.plays)
	}
	game.SetWindowSize(640, 480)
	if manager.width != 640 || manager.height != 480 {
		t.Fatalf("window=%dx%d", manager.width, manager.height)
	}
}

func TestApplyRuntimeFontPlan(t *testing.T) {
	bridge := &recordingProjectFontBridge{}
	plan := coreproject.RuntimeFontPlan{
		DefaultPath: "res://engine/fonts/default.ttf",
		Faces: []coreproject.RuntimeFontFace{
			{Path: "asset://scratch.ttf", Family: "Scratch"},
			{Path: "asset://chinese.ttf", Family: "Chinese"},
		},
		Preferences: []string{"Scratch", "Chinese", "default"},
	}
	if err := applyRuntimeFontPlan(bridge, plan); err != nil {
		t.Fatal(err)
	}
	if bridge.defaultPath != plan.DefaultPath ||
		!reflect.DeepEqual(bridge.paths, []string{"asset://scratch.ttf", "asset://chinese.ttf"}) ||
		!reflect.DeepEqual(bridge.families, []string{"Scratch", "Chinese"}) ||
		!reflect.DeepEqual(bridge.preferences, plan.Preferences) {
		t.Fatalf("unexpected bridge payload: %+v", bridge)
	}
	bridge.preferences[0] = "changed by bridge"
	if plan.Preferences[0] != "Scratch" {
		t.Fatal("bridge preferences alias the input plan")
	}

	bridge.message = "engine rejected project fonts"
	if err := applyRuntimeFontPlan(bridge, plan); err == nil || err.Error() != bridge.message {
		t.Fatalf("applyRuntimeFontPlan error = %v, want %q", err, bridge.message)
	}
	if err := applyRuntimeFontPlan(nil, plan); err == nil {
		t.Fatal("applyRuntimeFontPlan(nil) succeeded")
	}

	for _, test := range []struct {
		name        string
		preferences []string
	}{
		{"nil preferences", nil},
		{"empty preferences", []string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			bridge := &recordingProjectFontBridge{}
			if err := applyRuntimeFontPlan(bridge, coreproject.RuntimeFontPlan{Preferences: test.preferences}); err != nil {
				t.Fatal(err)
			}
			if bridge.paths == nil || len(bridge.paths) != 0 || bridge.families == nil || len(bridge.families) != 0 {
				t.Fatalf("empty faces produced paths %v and families %v, want non-nil empty slices", bridge.paths, bridge.families)
			}
			if !reflect.DeepEqual(bridge.preferences, test.preferences) {
				t.Fatalf("preferences = %#v, want %#v", bridge.preferences, test.preferences)
			}
		})
	}
}

// Resource adapter capabilities.

type resourceTestDir struct {
	path   string
	closed int
}

func (*resourceTestDir) Open(string) (io.ReadCloser, error) {
	return nil, os.ErrNotExist
}

func (d *resourceTestDir) Close() error {
	d.closed++
	return nil
}

func (d *resourceTestDir) GetPath() string {
	return d.path
}

type listedResourceTestDir struct {
	*resourceTestDir
	entries []spxfs.DirEntry
	readDir string
}

func (d *listedResourceTestDir) ReadDir(name string) ([]spxfs.DirEntry, error) {
	d.readDir = name
	return d.entries, nil
}

type verifyingResourceTestDir struct {
	resourceTestDir
	verified string
	err      error
}

func (*verifyingResourceTestDir) Open(string) (io.ReadCloser, error) {
	panic("file verification must not open the source")
}

func (d *verifyingResourceTestDir) VerifyFile(name string) error {
	d.verified = name
	return d.err
}

func TestEngineAssetsPreserveOptionalReadDir(t *testing.T) {
	for _, path := range []string{"", "/"} {
		base := &resourceTestDir{path: path}
		if got := withEngineAssets(base); got != base {
			t.Fatalf("directory with empty asset path %q was wrapped: %T", path, got)
		}
	}
	withoutReadDir := withEngineAssets(&resourceTestDir{path: "res://assets"})
	if _, ok := withoutReadDir.(spxfs.ReadDirer); ok {
		t.Fatalf("engine adapter unexpectedly implements spxfs.ReadDirer: %T", withoutReadDir)
	}
	if got := withEngineAssets(withoutReadDir); got != withoutReadDir {
		t.Fatalf("engine adapter was wrapped again: %T", got)
	}

	base := &listedResourceTestDir{
		resourceTestDir: &resourceTestDir{path: "res://assets"},
		entries:         []spxfs.DirEntry{{Name: "Shared", IsDir: true}},
	}
	withReadDir := withEngineAssets(base)
	reader, ok := withReadDir.(spxfs.ReadDirer)
	if !ok {
		t.Fatalf("engine adapter does not implement spxfs.ReadDirer: %T", withReadDir)
	}
	if got := withEngineAssets(withReadDir); got != withReadDir {
		t.Fatalf("engine ReadDir adapter was wrapped again: %T", got)
	}
	entries, err := reader.ReadDir("fonts")
	if err != nil {
		t.Fatal(err)
	}
	if base.readDir != "fonts" {
		t.Fatalf("delegated ReadDir path = %q, want fonts", base.readDir)
	}
	if len(entries) != 1 || entries[0] != base.entries[0] {
		t.Fatalf("delegated ReadDir entries = %#v, want %#v", entries, base.entries)
	}
}

func TestEngineLookupStaysUnderSelectedRoot(t *testing.T) {
	for _, root := range []string{"assets", "res://assets"} {
		for _, name := range []string{"../escape", "./C:/file", "res://other", `sprites/A\B/icon.png`} {
			if paths := engineLookupPaths(root, name); len(paths) != 0 {
				t.Errorf("unexpected lookup for %q under %q: %q", name, root, paths)
			}
		}
	}
}

func TestEngineAssetsPreserveFileVerifier(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{
		{"success", nil},
		{"failure", errors.New("verification failed")},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := &verifyingResourceTestDir{resourceTestDir: resourceTestDir{path: "assets"}, err: test.err}
			err := spxfs.VerifyFile(withEngineAssets(base), "font.ttf")
			if err != test.err || base.verified != "font.ttf" {
				t.Fatalf("source verification = %q, %v; want font.ttf, %v", base.verified, err, test.err)
			}
		})
	}
}

func TestOpenResourcesLiteralResFilename(t *testing.T) {
	assets := t.TempDir()
	base, err := coreproject.ResourceDir(assets)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	if !spxfs.AllowsLiteralResPrefix(base) {
		t.Skip("only native Unix filesystem mode accepts bare res: filenames")
	}
	for name, content := range map[string]string{
		"index.json":    `{"backdrops":[{"path":"res:image.png"}]}`,
		"res:image.png": "asset",
	} {
		if err := os.WriteFile(filepath.Join(assets, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	opened, err := openGameResources(base, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.FS.Close()
	backdrops := opened.Project.Backdrops
	if len(backdrops) != 1 || backdrops[0].Path != "./res:image.png" {
		t.Fatalf("backdrops = %+v, want literal filename", backdrops)
	}
}

func TestOpenResourcesRejectsUnsupportedResource(t *testing.T) {
	for _, resource := range []any{123, "projectloader-unregistered://assets"} {
		opened, err := openGameResources(resource, nil)
		if err == nil || opened.FS != nil {
			t.Fatalf("openGameResources(%v) = %+v, %v; want resource error and no directory", resource, opened, err)
		}
	}
}

// Bootstrap admission and reset.

func TestGameStartBootstrapWithoutEngineThread(t *testing.T) {
	for _, name := range []string{"empty", "tasks", "stale"} {
		t.Run(name, func(t *testing.T) {
			currentScheduler, game := setupRuntimeEventGame(t)
			previousPlatform := pkgengine.PlatformMgr
			pkgengine.PlatformMgr = nil
			t.Cleanup(func() { pkgengine.PlatformMgr = previousPlatform })

			generation := game.lifecycle.generation()
			var calls atomic.Int32
			if name != "empty" {
				game.lifecycle.queue(generation, func() {
					calls.Add(1)
					game.lifecycle.queue(generation, func() { calls.Add(1) })
				})
			}
			if name == "stale" {
				game.lifecycle.reset()
			}

			queued := make(chan struct{})
			go func() {
				game.startBootstrap(generation)
				game.startBootstrap(generation)
				close(queued)
			}()
			select {
			case <-queued:
			case <-time.After(time.Second):
				t.Fatal("bootstrap scheduling waited for an engine-thread call")
			}
			currentScheduler.Update()
			if got, want := game.lifecycle.bootstrapDone.Load(), name != "stale"; got != want {
				t.Fatalf("bootstrap done = %v, want %v", got, want)
			}
			var wantCalls int32
			if name == "tasks" {
				wantCalls = 2
			}
			if got := calls.Load(); got != wantCalls {
				t.Fatalf("bootstrap calls = %d, want %d", got, wantCalls)
			}
		})
	}
}

func TestGameRunBootstrapTasksDrainsNestedCallbacks(t *testing.T) {
	var g Game
	generation := g.lifecycle.generation()
	var got []string

	g.lifecycle.queue(generation, func() {
		got = append(got, "first")
		g.lifecycle.queue(generation, func() {
			got = append(got, "nested")
		})
	})
	g.lifecycle.queue(generation, func() {
		got = append(got, "second")
	})

	g.lifecycle.runTasks(generation)

	want := []string{"first", "second", "nested"}
	if !slices.Equal(got, want) {
		t.Fatalf("runBootstrapTasks got %v, want %v", got, want)
	}
}

func TestGameBootstrapCanOrderGameStartBeforeSpriteStart(t *testing.T) {
	var g Game
	generation := g.lifecycle.generation()
	g.bindScriptEvents()

	var sprite SpriteImpl
	sprite.scriptEventBindings.bind(&g.scriptEvents, &sprite)

	g.lifecycle.queue(generation, func() {
		g.OnStart(func() {})
	})
	g.lifecycle.queue(generation, func() {
		sprite.OnStart(func() {})
	})

	g.lifecycle.runTasks(generation)

	got := g.scriptEvents.manager.Snapshot(coreevent.BucketStart)
	if len(got) != 2 {
		t.Fatalf("SnapshotStart len = %d, want 2", len(got))
	}
	if _, ok := got[0].Owner.(*Game); !ok {
		t.Fatalf("first start owner = %T, want *Game", got[0].Owner)
	}
	if _, ok := got[1].Owner.(*SpriteImpl); !ok {
		t.Fatalf("second start owner = %T, want *SpriteImpl", got[1].Owner)
	}
}

func TestGameRunBootstrapTasksStopsDrainingAfterReset(t *testing.T) {
	var g Game
	generation := g.lifecycle.generation()
	var got []string

	if !g.lifecycle.queue(generation, func() {
		got = append(got, "first")
		g.lifecycle.reset()
		g.lifecycle.queue(g.lifecycle.generation(), func() {
			got = append(got, "new")
		})
	}) {
		t.Fatal("queueBootstrap rejected current generation")
	}
	if !g.lifecycle.queue(generation, func() {
		got = append(got, "stale")
	}) {
		t.Fatal("queueBootstrap rejected current generation")
	}

	g.lifecycle.runTasks(generation)
	if len(got) != 1 || got[0] != "first" {
		t.Fatalf("old generation drained stale tasks: got %v, want [first]", got)
	}

	g.lifecycle.runTasks(g.lifecycle.generation())
	want := []string{"first", "new"}
	if !slices.Equal(got, want) {
		t.Fatalf("current generation tasks got %v, want %v", got, want)
	}
}

func TestGameBootstrapCompletionIgnoresStaleGeneration(t *testing.T) {
	var game Game
	stale := game.lifecycle.generation()

	game.lifecycle.loaded.Store(true)
	game.lifecycle.bootstrapDone.Store(true)
	game.lifecycle.startDispatched.Store(true)
	game.lifecycle.reset()

	if game.lifecycle.markLoaded(stale) {
		t.Fatal("stale bootstrap generation was marked running")
	}
	if game.lifecycle.completeBootstrap(stale) {
		t.Fatal("stale bootstrap generation was marked done")
	}
	if game.lifecycle.markStartDispatched(stale) {
		t.Fatal("stale bootstrap generation was marked started")
	}
	if game.lifecycle.loaded.Load() || game.lifecycle.bootstrapDone.Load() || game.lifecycle.startDispatched.Load() {
		t.Fatal("stale generation reopened lifecycle gates")
	}
}

func TestBootstrapStateTaskSnapshots(t *testing.T) {
	var state gameLifecycle
	generation := state.generation()
	var got []string
	if state.queue(generation, nil) {
		t.Error("accepted a nil bootstrap task")
	}
	if state.queue(generation+1, func() {}) {
		t.Error("accepted a bootstrap task for a different generation")
	}
	if t.Failed() {
		return
	}
	state.queue(generation, func() { got = append(got, "first") })
	if tasks := state.takeTasks(generation + 1); len(tasks) != 0 {
		t.Fatal("a different generation consumed current tasks")
	}
	first := state.takeTasks(generation)
	state.queue(generation, func() { got = append(got, "second") })
	for _, task := range first {
		task()
	}
	if !slices.Equal(got, []string{"first"}) {
		t.Fatalf("snapshot = %v, want [first]", got)
	}
	for _, task := range state.takeTasks(generation) {
		task()
	}
	if !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("task order = %v, want [first second]", got)
	}
	if len(state.takeTasks(generation)) != 0 {
		t.Fatal("consumed tasks were returned again")
	}
}

func TestBootstrapStateConcurrentClaim(t *testing.T) {
	var state gameLifecycle
	generation := state.generation()
	if state.claim(generation + 1) {
		t.Fatal("claimed a different generation")
	}
	var claims atomic.Int32
	var workers sync.WaitGroup
	for range 32 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			if state.claim(generation) {
				claims.Add(1)
			}
		}()
	}
	workers.Wait()
	if got := claims.Load(); got != 1 {
		t.Fatalf("successful claims = %d, want 1", got)
	}
	if !state.isCurrent(generation) || state.isCurrent(generation+1) {
		t.Fatal("claiming bootstrap changed the generation")
	}
}

func runBootstrapTasksWithScheduler(t *testing.T, game *Game, generation uint64) {
	t.Helper()

	done := make(chan struct{})
	go func() {
		game.lifecycle.runTasks(generation)
		close(done)
	}()
	deadline := time.Now().Add(time.Second)
	for {
		select {
		case <-done:
			return
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("bootstrap tasks did not finish while pumping scheduler")
		}
		scheduler.Update()
		time.Sleep(time.Millisecond)
	}
}

// Bootstrap awake, main and OnLoaded ordering.

type cameraFollowOverrideGame struct {
	Game
}

type cameraFollowOverrideSprite struct {
	SpriteImpl
	followTarget SpriteName
}

func (s *cameraFollowOverrideSprite) Main() {
	if s.followTarget != "" {
		s.g.Camera.Follow__1(s.followTarget)
	}
}

type bootstrapAwakeOrderSprite struct {
	SpriteImpl
	peer         *bootstrapAwakeOrderSprite
	sawSelfAwake bool
	sawPeerAwake bool
}

func (s *bootstrapAwakeOrderSprite) Main() {
	s.sawSelfAwake = s.CostumeIndex() == 0
	if s.peer != nil {
		s.sawPeerAwake = s.peer.CostumeIndex() == 0
	}
}

type bootstrapOnLoadedGame struct {
	Game
	onLoaded func(*bootstrapOnLoadedGame)
}

func (g *bootstrapOnLoadedGame) OnLoaded() { g.onLoaded(g) }

func newCameraFollowOverrideSprite(g *Game, name string, followTarget SpriteName) *cameraFollowOverrideSprite {
	sprite := &cameraFollowOverrideSprite{followTarget: followTarget}
	sprite.g = g
	sprite.name = name
	sprite.sprite = sprite
	sprite.scriptEventBindings.bind(&g.scriptEvents, &sprite.SpriteImpl)
	sprite.components.initComponents(&sprite.SpriteImpl, &coreproject.SpriteConfig{})
	return sprite
}

func newBootstrapAwakeOrderSprite(g *Game, name string) *bootstrapAwakeOrderSprite {
	sprite := &bootstrapAwakeOrderSprite{}
	sprite.g = g
	sprite.name = name
	sprite.sprite = sprite
	sprite.scriptEventBindings.bind(&g.scriptEvents, &sprite.SpriteImpl)
	sprite.components.initComponents(&sprite.SpriteImpl, &coreproject.SpriteConfig{})
	prepareAwakeCostumes(&sprite.SpriteImpl)
	sprite.runtimeState.proxy = &engine.Sprite{}
	return sprite
}

func prepareAwakeCostumes(sprite *SpriteImpl) {
	// With no default animation, awake restores the default costume. Start on
	// another costume so lifecycle tests observe that effect instead of a flag.
	sprite.costumes = []*costume{newCostumeWithSize(1, 1), newCostumeWithSize(1, 1)}
	sprite.setCostumeIndex(1)
	sprite.spriteState.isVisible = true
}

func TestPrepareStageBootstrapAwakesAllSpritesBeforeMain(t *testing.T) {
	var game Game
	spriteA := newBootstrapAwakeOrderSprite(&game, "SpriteA")
	spriteB := newBootstrapAwakeOrderSprite(&game, "SpriteB")
	spriteA.peer = spriteB
	spriteB.peer = spriteA
	generation := game.lifecycle.generation()
	game.setupStageBootstrap(
		[]Sprite{spriteA, spriteB},
		&coreproject.ProjectConfig{},
		reflect.ValueOf(&game).Elem(),
		generation,
	)
	game.lifecycle.runTasks(generation)
	if !spriteA.sawSelfAwake || !spriteA.sawPeerAwake {
		t.Fatalf("SpriteA main saw awake state self=%v peer=%v, want both true", spriteA.sawSelfAwake, spriteA.sawPeerAwake)
	}
	if !spriteB.sawSelfAwake || !spriteB.sawPeerAwake {
		t.Fatalf("SpriteB main saw awake state self=%v peer=%v, want both true", spriteB.sawSelfAwake, spriteB.sawPeerAwake)
	}
}

func TestPrepareStageBootstrapRunsSpriteMainsInZOrderUntilFirstYield(t *testing.T) {
	setupRuntimeScheduler(t)
	var game Game
	blocked := make(chan struct{})
	defer close(blocked)
	var spriteASeenThreadCount int64
	var spriteBSeenThreadCount int64
	spriteA := newCollisionLayerOrderSprite(&game, "SpriteA", func() {
		spriteASeenThreadCount = scheduler.LastThreadID()
		engine.WaitForChan(blocked)
	})
	spriteB := newCollisionLayerOrderSprite(&game, "SpriteB", func() {
		spriteBSeenThreadCount = scheduler.LastThreadID()
	})
	generation := game.lifecycle.generation()
	game.setupStageBootstrap(
		[]Sprite{spriteA, spriteB},
		&coreproject.ProjectConfig{},
		reflect.ValueOf(&game).Elem(),
		generation,
	)
	runBootstrapTasksWithScheduler(t, &game, generation)
	if spriteASeenThreadCount != 1 {
		t.Fatalf("SpriteA saw %d created threads before its first yield, want 1", spriteASeenThreadCount)
	}
	if spriteBSeenThreadCount != 2 {
		t.Fatalf("SpriteB saw %d created threads before its first yield, want 2", spriteBSeenThreadCount)
	}
}

func TestPrepareStageBootstrapRunsOnLoadedAfterAllMainsYield(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		currentScheduler := setupRuntimeScheduler(t)
		game := &bootstrapOnLoadedGame{}
		blocked := make(chan struct{})
		var calls []string
		var loadedReceiver *bootstrapOnLoadedGame
		loadedCalls, resumed := 0, 0
		game.onLoaded = func(receiver *bootstrapOnLoadedGame) {
			loadedReceiver = receiver
			loadedCalls++
			calls = append(calls, "OnLoaded")
		}

		var sprites []Sprite
		for _, name := range []string{"SpriteA", "SpriteB"} {
			sprite := newCollisionLayerOrderSprite(&game.Game, name, func() {
				for _, peer := range sprites {
					if spriteOf(peer).CostumeIndex() != 0 {
						t.Errorf("%s Main ran before every sprite was awake", name)
					}
				}
				calls = append(calls, name)
				engine.WaitForChan(blocked)
				resumed++
			})
			prepareAwakeCostumes(&sprite.SpriteImpl)
			sprite.runtimeState.proxy = &engine.Sprite{}
			sprites = append(sprites, sprite)
		}

		generation := game.lifecycle.generation()
		game.setupStageBootstrap(sprites, &coreproject.ProjectConfig{}, reflect.ValueOf(game).Elem(), generation)
		if len(calls) != 0 || currentScheduler.LastThreadID() != 0 {
			t.Fatal("queuing bootstrap callbacks started user code")
		}
		for _, sprite := range sprites {
			if spriteOf(sprite).CostumeIndex() != 1 {
				t.Fatal("queuing bootstrap callbacks woke a sprite")
			}
		}

		game.lifecycle.runTasks(generation)
		game.lifecycle.runTasks(generation)
		if want := []string{"SpriteA", "SpriteB", "OnLoaded"}; !slices.Equal(calls, want) {
			t.Fatalf("bootstrap callbacks = %v, want %v", calls, want)
		}
		if loadedReceiver != game || loadedCalls != 1 {
			t.Fatalf("OnLoaded receiver = %p, calls = %d; want %p once", loadedReceiver, loadedCalls, game)
		}
		if resumed != 0 {
			t.Fatal("OnLoaded waited for Main completion instead of its first yield")
		}
		close(blocked)
		synctest.Wait()
		if resumed != len(sprites) {
			t.Fatalf("completed sprite mains = %d, want %d", resumed, len(sprites))
		}
	})
}

func TestRunBootstrapMainUntilYieldReleasesFollowingBootstrapTasks(t *testing.T) {
	setupRuntimeScheduler(t)
	var game Game
	blocked := make(chan struct{})
	defer close(blocked)
	stageStarted := make(chan struct{})
	stageResumed := make(chan struct{})
	followingTaskRan := make(chan struct{})
	generation := game.lifecycle.generation()
	game.lifecycle.queue(generation, func() {
		runMainUntilYield(&game, func() {
			close(stageStarted)
			engine.WaitForChan(blocked)
			close(stageResumed)
		})
	})
	game.lifecycle.queue(generation, func() {
		close(followingTaskRan)
	})
	runBootstrapTasksWithScheduler(t, &game, generation)
	select {
	case <-stageStarted:
	default:
		t.Fatal("stage Main did not start")
	}
	select {
	case <-followingTaskRan:
	default:
		t.Fatal("following bootstrap task did not run after stage Main yielded")
	}
	select {
	case <-stageResumed:
		t.Fatal("stage Main resumed before its wait was released")
	default:
	}
}

func TestPrepareStageBootstrapAllowsOnStartAfterMainFirstYield(t *testing.T) {
	setupRuntimeScheduler(t)
	var game Game
	game.bindScriptEvents()
	blocked := make(chan struct{})
	defer close(blocked)
	started := make(chan struct{})
	var spriteA *collisionLayerOrderSprite
	spriteA = newCollisionLayerOrderSprite(&game, "SpriteA", func() {
		spriteA.OnStart(func() {
			close(started)
		})
		engine.WaitForChan(blocked)
	})
	spriteB := newCollisionLayerOrderSprite(&game, "SpriteB", nil)
	generation := game.lifecycle.generation()
	game.setupStageBootstrap(
		[]Sprite{spriteA, spriteB},
		&coreproject.ProjectConfig{},
		reflect.ValueOf(&game).Elem(),
		generation,
	)
	runBootstrapTasksWithScheduler(t, &game, generation)
	game.lifecycle.completeBootstrap(generation)
	game.dispatchStartEventIfNeeded()
	scheduler.Update()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("OnStart did not run after Main yielded once")
	}
}

func TestPrepareStageBootstrapKeepsManualCameraFollowLast(t *testing.T) {
	game := &cameraFollowOverrideGame{}
	game.scene.init()
	game.camera = &cameraImpl{g: &game.Game}
	game.Camera = game.camera

	spriteA := newCameraFollowOverrideSprite(&game.Game, "SpriteA", "")
	spriteB := newCameraFollowOverrideSprite(&game.Game, "SpriteB", "SpriteB")
	game.scene.add(spriteOf(spriteA))
	game.scene.add(spriteOf(spriteB))

	generation := game.lifecycle.generation()
	game.setupStageBootstrap(
		[]Sprite{spriteA, spriteB},
		&coreproject.ProjectConfig{Camera: &coreproject.CameraConfig{On: "SpriteA"}},
		reflect.ValueOf(game).Elem(),
		generation,
	)
	game.lifecycle.runTasks(generation)

	followTarget, ok := game.camera.followTarget.(*SpriteImpl)
	if !ok {
		t.Fatalf("camera follow target type = %T, want *SpriteImpl", game.camera.followTarget)
	}
	if followTarget != spriteOf(spriteB) {
		t.Fatalf("camera follow target = %q, want %q", followTarget.name, spriteOf(spriteB).name)
	}
}
