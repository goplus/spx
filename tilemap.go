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

	"github.com/goplus/spbase/mathf"
	"github.com/goplus/spx/v4/internal/base/assetpath"
	spxlog "github.com/goplus/spx/v4/internal/base/log"
	"github.com/goplus/spx/v4/internal/base/numeric"
	"github.com/goplus/spx/v4/internal/core/collision"
	"github.com/goplus/spx/v4/internal/core/tilemap"
	"github.com/goplus/spx/v4/internal/engine"
)

type DecoratorJSON = tilemap.DecoratorJSON

// LoadTilemap loads a directory map (e.g. "tilemaps/map1") or a legacy JSON file.
// An empty path unloads the map. A failed read or native replacement leaves it in place.
func (p *Game) LoadTilemap(mapPath string) {
	loaded, err := tilemap.Load(p.fs, mapPath)
	if err != nil {
		spxlog.Panicf("Failed to load tilemap JSON file %s: %v", mapPath, err)
	}
	if err := p.installTilemap(loaded); err != nil {
		spxlog.Panicf("Failed to load tilemap %s: %v", mapPath, err)
	}
	p.applyTilemap(loaded)
}

// UnloadTilemap unloads the active map and its decorators.
func (p *Game) UnloadTilemap() {
	p.setActiveTilemap("")
}

// TilemapName returns the active map name, or an empty string if no map is loaded.
func (p *Game) TilemapName() string {
	return p.activeTilemap.Name()
}

// Tile Placement.
func (p *Game) PlaceTiles__0(positions []float64, texturePath string) {
	path := engine.ToAssetPath(texturePath)
	engine.Managers().TilemapMgr.PlaceTiles(numeric.ConvertFloatSlice[float32](positions), path)
}

func (p *Game) PlaceTiles__1(positions []float64, texturePath string, layerIndex int64) {
	path := engine.ToAssetPath(texturePath)
	engine.Managers().TilemapMgr.PlaceTilesWithLayer(numeric.ConvertFloatSlice[float32](positions), path, layerIndex)
}

func (p *Game) PlaceTile(x, y float64, texturePath string) {
	path := engine.ToAssetPath(texturePath)
	engine.Managers().TilemapMgr.PlaceTile(mathf.NewVec2(x, y), path)
}

// Tile Removal.
func (p *Game) EraseTile__0(x, y float64) {
	engine.Managers().TilemapMgr.EraseTile(mathf.NewVec2(x, y))
}

func (p *Game) EraseTile__1(x, y float64, layerIndex int64) {
	engine.Managers().TilemapMgr.EraseTileWithLayer(mathf.NewVec2(x, y), layerIndex)
}

// Tile Query.
func (p *Game) GetTile__0(x, y float64) string {
	return engine.Managers().TilemapMgr.GetTile(mathf.NewVec2(x, y))
}

func (p *Game) GetTile__1(x, y float64, layerIndex int64) string {
	return engine.Managers().TilemapMgr.GetTileWithLayer(mathf.NewVec2(x, y), layerIndex)
}

func setTileInfo(texturePath string, collisionPoints []float64) {
	engine.Managers().TilemapMgr.SetTileWithCollisionInfo(engine.ToAssetPath(texturePath), numeric.ConvertFloatSlice[float32](collisionPoints))
}

// installTilemap selects the map before display setup decides whether to use backdrops.
func (p *Game) installTilemap(loaded tilemap.LoadResult) error {
	if loaded.IsNative() {
		config := loaded.ConfigPath()
		if !engine.Managers().TilemapparserMgr.ReplaceTilemap(engine.ToAssetPath(config)) {
			return fmt.Errorf("native tilemap loader rejected %q", config)
		}
	}
	if loaded.DecoratorErr != nil {
		spxlog.Info("Tilemap: skipping optional decorators: %v", loaded.DecoratorErr)
	}
	p.setActiveTilemap(loaded.Path)
	return nil
}

func (p *Game) setActiveTilemap(next tilemap.Path) {
	// ReplaceTilemap retires the old layers when switching to a native map.
	if p.activeTilemap.IsNative() && !next.IsNative() {
		engine.Managers().TilemapparserMgr.DestroyAllTilemaps()
	}
	if p.activeTilemap != "" {
		engine.Managers().SceneMgr.ClearPureSprites()
	}
	p.activeTilemap = next
}

// applyTilemap places content after display setup and synchronizes the camera and pen.
func (p *Game) applyTilemap(loaded tilemap.LoadResult) {
	if legacy := loaded.Legacy; legacy != nil {
		legacy.PlaceTiles(setTileInfo, engine.Managers().TilemapMgr.SetLayerIndex, p.PlaceTiles__1)
		p.updateTilemapBounds(legacy)
	}
	placeDecorators(loaded.Decorators())
	if p.camera != nil {
		p.camera.setLimits()
	}
	p.syncPenCanvasToWorld()
}

func placeDecorators(dir string, decorators []tilemap.DecoratorNode) {
	const headingOffset = -90.0
	managers := engine.Managers()
	for _, item := range decorators {
		texture := engine.ToAssetPath(assetpath.Join(dir, item.Path))
		size := managers.ResMgr.GetImageSize(texture)
		pivot := item.Pivot.ToVec2()
		colliderPivot := item.ColliderPivot.ToVec2().Add(pivot)
		managers.SceneMgr.CreateStaticSprite(texture, item.Position.ToVec2(), item.Ratation+headingOffset,
			item.Scale.ToVec2(), int64(item.ZIndex), pivot.Sub(size.Divf(2)),
			collision.ParseColliderShapeType(item.ColliderType, 0), colliderPivot, item.ColliderParams)
	}
}

func (p *Game) updateTilemapBounds(legacy *tilemap.LegacyMap) {
	bounds, ok := legacy.WorldBounds()
	if !ok {
		spxlog.Debug("Tilemap: no representable tile bounds")
		return
	}
	p.displayState.MinWorldX = bounds.MinWorldX
	p.displayState.MinWorldY = bounds.MinWorldY
	p.displayState.WorldWidth = bounds.WorldWidth
	p.displayState.WorldHeight = bounds.WorldHeight
}
