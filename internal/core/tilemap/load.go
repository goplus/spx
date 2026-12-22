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
	"fmt"
	"math"
	"path"
	"strings"

	spxfs "github.com/goplus/spx/v4/fs"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
)

type DecoratorJSON struct {
	Version    int             `json:"version"`
	Decorators []DecoratorNode `json:"decorators"`
}

// Info is all the game retains after applying a tilemap.
type Info struct {
	Name     string
	JSONPath string
	Native   bool
}

func (m Info) IsLoaded() bool { return m.JSONPath != "" }

// LoadResult keeps the decoded content alive only until placement.
type LoadResult struct {
	Info
	Legacy       *LegacyMap
	DecoratorDir string
	Decorators   []DecoratorNode
	DecoratorErr error
}

type WorldBounds struct {
	MinWorldX   int
	MinWorldY   int
	WorldWidth  int
	WorldHeight int
}

// Godot reads the tile data. Let encoding/json check the syntax without
// copying each layer's payload into a json.RawMessage during preflight.
type ignoredJSONValue struct{}

func (*ignoredJSONValue) UnmarshalJSON([]byte) error { return nil }

func Load(fs spxfs.Dir, mapPath string) (LoadResult, error) {
	if mapPath == "" {
		return LoadResult{}, nil
	}

	if configPath := ConfigPath(mapPath); configPath != mapPath {
		// Match the non-empty object required by SpxTileMapData::parse_from_file.
		var fields map[string]ignoredJSONValue
		if err := coreproject.LoadJSON(&fields, fs, configPath); err != nil {
			return LoadResult{}, err
		}
		if len(fields) == 0 {
			return LoadResult{}, fmt.Errorf("%s: expected a non-empty tilemap object", configPath)
		}
		loaded := LoadResult{
			Info:         Info{Name: path.Base(mapPath), JSONPath: configPath, Native: true},
			DecoratorDir: mapPath,
		}
		file := path.Join(mapPath, "decorator.json")
		var data DecoratorJSON
		if err := coreproject.LoadJSON(&data, fs, file); err != nil {
			loaded.DecoratorErr = fmt.Errorf("%s: %w", file, err)
		} else {
			loaded.Decorators = data.Decorators
		}
		return loaded, nil
	}

	var data LegacyMap
	if err := coreproject.LoadJSON(&data, fs, mapPath); err != nil {
		return LoadResult{}, err
	}
	return LoadResult{
		Info:         Info{Name: strings.TrimSuffix(path.Base(mapPath), ".json"), JSONPath: mapPath},
		Legacy:       &data,
		DecoratorDir: tilemapRelDir,
		Decorators:   data.Decorators,
	}, nil
}

// WorldBounds reports tile bounds representable by the runtime's int coordinates.
// Empty maps and bounds whose size or edges exceed that range return false.
func (m *LegacyMap) WorldBounds() (WorldBounds, bool) {
	if m == nil {
		return WorldBounds{}, false
	}

	tileSizeX := int64(m.TileMap.TileSize.Width)
	tileSizeY := int64(m.TileMap.TileSize.Height)

	var minX, minY int64 = math.MaxInt64, math.MaxInt64
	var maxX, maxY int64 = math.MinInt64, math.MinInt64

	for _, layer := range m.TileMap.Layers {
		for tile := range layer.tiles {
			tileX, tileY := int64(tile.X), int64(tile.Y)
			minX, maxX = min(minX, tileX), max(maxX, tileX)
			minY, maxY = min(minY, tileY), max(maxY, tileY)
		}
	}

	if minX > maxX {
		return WorldBounds{}, false
	}

	minWorldX := minX * tileSizeX
	maxWorldX := (maxX + 1) * tileSizeX
	minWorldY := (minY - 1) * tileSizeY
	maxWorldY := maxY * tileSizeY
	width, height := maxWorldX-minWorldX, maxWorldY-minWorldY
	// Both the SPX edges and the inverted camera limits must fit in an int.
	for _, value := range [...]int64{minWorldX, minWorldY, maxWorldX, maxWorldY, -minWorldY, -maxWorldY, width, height} {
		if value < math.MinInt || value > math.MaxInt {
			return WorldBounds{}, false
		}
	}
	return WorldBounds{
		MinWorldX:   int(minWorldX),
		MinWorldY:   int(minWorldY),
		WorldWidth:  int(width),
		WorldHeight: int(height),
	}, true
}

// ConfigPath returns the JSON file loaded for a configured tilemap file or directory.
func ConfigPath(mapPath string) string {
	if mapPath == "" || path.Ext(mapPath) == ".json" {
		return mapPath
	}
	return path.Join(mapPath, "tilemap.json")
}
