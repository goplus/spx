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

package tilemap

import (
	"cmp"
	"path"
	"slices"
	"strings"

	"github.com/goplus/spbase/mathf"
)

type vec2i struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
}

// Vec2 represents a 2D coordinate in world space (pixels)
type Vec2 struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// tileSize represents the dimensions of a tile
type tileSize struct {
	Width  int32 `json:"width"`
	Height int32 `json:"height"`
}

// physicsData represents physics properties of a tile
type physicsData struct {
	CollisionPoints []Vec2 `json:"collision_points,omitempty"`
}

// tileInfo represents information about a single tile in the tileset
type tileInfo struct {
	AtlasCoords vec2i       `json:"atlas_coords"`
	Physics     physicsData `json:"physics,omitempty"`
}

// tileSource represents a tileset source
type tileSource struct {
	ID          int32      `json:"id"`
	TexturePath string     `json:"texture_path"`
	Tiles       []tileInfo `json:"tiles"`
}

// tileSet represents the complete tileset information
type tileSet struct {
	Sources []tileSource `json:"sources"`
}

type tileInstance struct {
	SourceID int32
	X, Y     int32
}

// tilemapLayer represents a tilemap layer with compact tile data format
type tilemapLayer struct {
	ID       int32   `json:"id"`
	Name     string  `json:"name"`
	ZIndex   int     `json:"z_index"`
	TileData []int32 `json:"tile_data"`
}

const tileRecordSize = 5

// tiles skips incomplete records and the two atlas coordinates at the end of each record.
func (l tilemapLayer) tiles(yield func(tileInstance) bool) {
	for i := range len(l.TileData) / tileRecordSize {
		record := l.TileData[i*tileRecordSize:]
		if !yield(tileInstance{SourceID: record[0], X: record[1], Y: record[2]}) {
			return
		}
	}
}

// tileMapData represents the complete tilemap data
type tileMapData struct {
	Format   int32          `json:"format"`
	TileSize tileSize       `json:"tile_size"`
	TileSet  tileSet        `json:"tileset"`
	Layers   []tilemapLayer `json:"layers"`
}

// DecoratorNode represents a Sprite2D node in the scene
type DecoratorNode struct {
	Name           string    `json:"name"`
	Path           string    `json:"path"`
	Parent         string    `json:"parent"`
	Position       Vec2      `json:"position"`
	Scale          Vec2      `json:"scale,omitempty"`
	Ratation       float64   `json:"rotation,omitempty"` // Keep the Go field spelling exposed through spx.DecoratorJSON.
	Pivot          Vec2      `json:"pivot,omitempty"`
	ZIndex         int32     `json:"z_index,omitempty"`
	ColliderType   string    `json:"collider_type,omitempty"` //"none","auto","circle","rect","capsule","polygon",
	ColliderPivot  Vec2      `json:"collider_pivot,omitempty"`
	ColliderParams []float64 `json:"collider_params,omitempty"`
}

// Prefab sprites share the same transform and collider fields as decorators.
type spriteNode struct {
	DecoratorNode
	Properties map[string]any `json:"properties,omitempty"`
}

// LegacyMap is the single-file JSON format exported from a TSCN scene.
type LegacyMap struct {
	TileMap    tileMapData     `json:"tilemap"`
	Decorators []DecoratorNode `json:"decorators"`
	Sprites    []spriteNode    `json:"sprites"`
}

const tilemapRelDir = "tilemaps"

// PlaceTiles registers textures and emits one batch per source in each layer.
func (m *LegacyMap) PlaceTiles(
	setTile func(texture string, points []float64),
	setLayer func(index int64),
	place func(positions []float64, texture string, layer int64),
) {
	sources := m.TileMap.TileSet.Sources
	textures := make(map[int32]string, len(sources))
	for _, source := range sources {
		texture := toTilemapPath(source.TexturePath)
		textures[source.ID] = texture
		points := make([]float64, 0)
		for _, tile := range source.Tiles {
			for _, point := range tile.Physics.CollisionPoints {
				points = append(points, point.X, point.Y)
			}
		}
		setTile(texture, points)
	}

	width, height := int64(m.TileMap.TileSize.Width), int64(m.TileMap.TileSize.Height)
	for _, layer := range m.TileMap.Layers {
		index := int64(layer.ZIndex)
		setLayer(index)
		tiles := slices.AppendSeq(make([]tileInstance, 0, len(layer.TileData)/tileRecordSize), layer.tiles)
		slices.SortFunc(tiles, func(a, b tileInstance) int {
			return cmp.Compare(a.SourceID, b.SourceID)
		})

		// A leading -1 source uses an empty texture in the legacy format.
		sourceID := int32(-1)
		texture := ""
		positions := make([]float64, 0, len(tiles)*2)
		for _, tile := range tiles {
			if tile.SourceID != sourceID {
				if len(positions) > 0 {
					place(positions, texture, index)
					positions = positions[:0]
				}
				sourceID = tile.SourceID
				texture = textures[sourceID]
			}
			x, y := int64(tile.X)*width, int64(tile.Y)*height
			positions = append(positions, float64(x), float64(y))
		}
		if len(positions) > 0 {
			place(positions, texture, index)
		}
	}
}

func (v Vec2) ToVec2() mathf.Vec2 {
	return mathf.NewVec2(v.X, v.Y)
}

func (v Vec2) Add(other Vec2) Vec2 {
	return Vec2{X: v.X + other.X, Y: v.Y + other.Y}
}

func (v Vec2) Sub(other Vec2) Vec2 {
	return Vec2{X: v.X - other.X, Y: v.Y - other.Y}
}

func toTilemapPath(p string) string {
	if strings.HasPrefix(p, tilemapRelDir) {
		return p
	}
	return path.Join(tilemapRelDir, p)
}
