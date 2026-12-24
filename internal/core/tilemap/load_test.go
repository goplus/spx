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
	"errors"
	"io"
	"math"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/core/project"
)

type testDir map[string]string

func BenchmarkLoadNativeMap(b *testing.B) {
	const tile = "1,100,200,0,0"
	document := `{"layers":[{"tile_data":[` + strings.Repeat(tile+",", 299_999) + tile + `]}]}`
	dir := testDir{
		"map/tilemap.json":   document,
		"map/decorator.json": `{"decorators":[]}`,
	}
	b.SetBytes(int64(len(document)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Load(dir, "map"); err != nil {
			b.Fatal(err)
		}
	}
}

func TestPath(t *testing.T) {
	for _, test := range []struct {
		path         Path
		name, config string
		native       bool
	}{
		{"", "", "", false},
		{"tilemaps/.json", "", "tilemaps/.json", false},
		{"tilemaps/map1.json", "map1", "tilemaps/map1.json", false},
		{"tilemaps.json/map1", "map1", "tilemaps.json/map1/tilemap.json", true},
		{"map.json/", "map.json", "map.json/tilemap.json", true},
		{`./res:map\one`, `res:map\one`, `./res:map\one/tilemap.json`, true},
	} {
		p := test.path
		if p.Name() != test.name || p.ConfigPath() != test.config || p.IsNative() != test.native {
			t.Errorf("path %q: name=%q, config=%q, native=%v", p, p.Name(), p.ConfigPath(), p.IsNative())
		}
	}
}

func TestLoadLiteralMapPathsWithPackedIndex(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("backslash separates Windows paths")
	}
	dir := testDir{
		"index.json":              `{}`,
		"index_pack.json":         `{"sprites":{"Hero":{"name":"hero"}},"fonts":{}}`,
		`sprites\Hero\index.json`: `{"tilemap":{"format":371}}`,
		`\map/tilemap.json`:       `{"layers":[]}`,
		`\map/decorator.json`:     `{"decorators":[]}`,
	}
	opened, err := project.OpenBuilderResources(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.FS.Close()

	legacy, err := Load(opened.FS, `sprites\Hero\index.json`)
	if err != nil || legacy.Legacy == nil || legacy.Legacy.TileMap.Format != 371 {
		t.Errorf("literal map shadowed by sprite index: %+v, %v", legacy.Legacy, err)
	}
	native, err := Load(opened.FS, `\map`)
	if err != nil || native.DecoratorErr != nil {
		t.Errorf("native map: %v, decorators: %v", err, native.DecoratorErr)
	}
	if _, err := Load(opened.FS, "../outside.json"); err == nil || !strings.Contains(err.Error(), "escapes the asset directory") {
		t.Errorf("expected path traversal error, got %v", err)
	}
}

func TestLoadNativeMap(t *testing.T) {
	dir := testDir{
		"tilemaps.json/map1/tilemap.json":   `{"layers":[]}`,
		"tilemaps.json/map1/decorator.json": `{"version":1,"decorators":[{"name":"tree","path":"tree.png"}]}`,
	}

	got, err := Load(dir, "tilemaps.json/map1")
	if err != nil {
		t.Fatalf("Load(native) error: %v", err)
	}
	if got.Path != "tilemaps.json/map1" || got.Legacy != nil {
		t.Fatalf("directory map = %+v", got.Path)
	}
	base, nodes := got.Decorators()
	if base != "tilemaps.json/map1" || len(nodes) != 1 || nodes[0].Path != "tree.png" {
		t.Fatalf("directory decorators = %q, %+v", base, nodes)
	}
	if got.DecoratorErr != nil {
		t.Fatalf("Load(native) DecoratorErr = %v", got.DecoratorErr)
	}
}

func TestLoadNativeMapRequiresValidTilemapJSON(t *testing.T) {
	for _, test := range []struct{ name, content string }{
		{"missing", ""},
		{"malformed", `{`},
		{"malformed layer", `{"layers":[{"tile_data":[1,]}]}`},
		{"empty object", `{ }`},
		{"array", `[{}]`},
		{"null", `null`},
		{"scalar", `42`},
		{"trailing content", `{"layers":[]} trailing`},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := testDir{}
			if test.content != "" {
				files["tilemaps/map1/tilemap.json"] = test.content
			}
			if _, err := Load(files, "tilemaps/map1"); err == nil {
				t.Fatal("Load(native) error = nil")
			}
		})
	}
}

func TestLoadOptionalAndMalformedData(t *testing.T) {
	if got, err := Load(nil, ""); err != nil || !reflect.DeepEqual(got, LoadResult{}) {
		t.Fatalf("disabled tilemap = %+v, %v", got, err)
	}
	for _, content := range []string{"", "{", `{"decorators":[{"path":"tree.png"}]} trailing`} {
		t.Run(content, func(t *testing.T) {
			files := testDir{"tilemaps/map1/tilemap.json": `{"layers":[]}`}
			if content != "" {
				files["tilemaps/map1.json"] = content
				files["tilemaps/map1/decorator.json"] = content
			}
			if got, err := Load(files, "tilemaps/map1.json"); err == nil || !reflect.DeepEqual(got, LoadResult{}) {
				t.Fatalf("invalid legacy map = %+v, %v", got, err)
			}
			// A failed optional decorator must not discard the valid tilemap.
			got, err := Load(files, "tilemaps/map1")
			_, nodes := got.Decorators()
			if err != nil || got.Path != "tilemaps/map1" || nodes != nil || got.DecoratorErr == nil {
				t.Fatalf("invalid optional decorator = %+v, %v", got, err)
			}
		})
	}
}

func TestLoadLegacyMap(t *testing.T) {
	dir := testDir{
		"tilemaps/map1.json": `{
			"tilemap":{"tile_size":{"width":32,"height":16},"tileset":{"sources":[]},"layers":[{"tile_data":[1,2,3,0,0]}]},
			"decorators":[{"path":"tree.png"},{"path":"tilemaps/bush.png"}],
			"sprites":[{"name":"oak","rotation":30,"properties":{"kind":"tree"}}]
		}`,
	}

	got, err := Load(dir, "tilemaps/map1.json")
	if err != nil {
		t.Fatalf("Load(legacy) error: %v", err)
	}
	if got.Path != "tilemaps/map1.json" {
		t.Fatalf("legacy map = %+v", got.Path)
	}
	base, nodes := got.Decorators()
	if base != "tilemaps" || len(nodes) != 2 {
		t.Fatalf("legacy decorators = %q, %+v", base, nodes)
	}
	if got.Legacy == nil {
		t.Fatal("Load(legacy) Legacy = nil")
	}
	if sprites := got.Legacy.Sprites; len(sprites) != 1 || sprites[0].Name != "oak" || sprites[0].Ratation != 30 || sprites[0].Properties["kind"] != "tree" {
		t.Fatalf("legacy sprites = %+v", sprites)
	}
	if nodes[0].Path != "tree.png" || nodes[1].Path != "tilemaps/bush.png" {
		t.Fatalf("Load(legacy) changed decorator paths: %#v", nodes)
	}
}

func TestLayerTilesStopsWhenYieldReturnsFalse(t *testing.T) {
	layer := tilemapLayer{TileData: []int32{1, 2, -3, 0, 0, 4, 5, 6, 0, 0}}
	calls := 0
	layer.tiles(func(tileInstance) bool {
		calls++
		return false
	})
	if calls != 1 {
		t.Fatalf("yield called %d times, want 1", calls)
	}
}

func TestLegacyMapPlaceTilesCompactData(t *testing.T) {
	type event struct {
		kind  string
		path  string
		layer int64
		data  []float64
	}
	// Atlas coordinates do not affect placement; incomplete records are ignored.
	for tail := range 5 {
		tileData := []int32{
			2, 3, -2, 91, 92,
			1, -1, 4, 81, 82,
			2, 5, 6, 71, 72,
			-1, 1, 2, 61, 62,
			3, 7, 8, 51, 52,
		}
		tileData = append(tileData, []int32{1, 100, 200, 300}[:tail]...)
		data := &LegacyMap{TileMap: tileMapData{
			TileSize: tileSize{Width: 32, Height: 16},
			TileSet: tileSet{Sources: []tileSource{
				{ID: 2, TexturePath: "grass.png", Tiles: []tileInfo{{Physics: physicsData{CollisionPoints: []Vec2{{X: 1, Y: 2}, {X: 3, Y: 4}}}}}},
				{ID: 1, TexturePath: "tilemaps/stone.png"},
				{ID: -1, TexturePath: "sentinel.png"},
			}},
			Layers: []tilemapLayer{
				{ZIndex: 7, TileData: tileData},
				{ZIndex: -2, TileData: []int32{1, 2, 3, 11, 12}},
				{ZIndex: 9, TileData: []int32{2, 100}},
			},
		}}
		var got []event
		data.PlaceTiles(
			func(path string, points []float64) {
				got = append(got, event{kind: "tile", path: path, data: append([]float64(nil), points...)})
			},
			func(layer int64) { got = append(got, event{kind: "layer", layer: layer}) },
			func(positions []float64, path string, layer int64) {
				got = append(got, event{kind: "place", path: path, layer: layer, data: append([]float64(nil), positions...)})
			},
		)
		want := []event{
			{kind: "tile", path: "tilemaps/grass.png", data: []float64{1, 2, 3, 4}},
			{kind: "tile", path: "tilemaps/stone.png"},
			{kind: "tile", path: "tilemaps/sentinel.png"},
			{kind: "layer", layer: 7},
			// Preserve the initial -1 source sentinel and missing-source behavior.
			{kind: "place", layer: 7, data: []float64{32, 32}},
			{kind: "place", path: "tilemaps/stone.png", layer: 7, data: []float64{-32, 64}},
			{kind: "place", path: "tilemaps/grass.png", layer: 7, data: []float64{96, -32, 160, 96}},
			{kind: "place", layer: 7, data: []float64{224, 128}},
			{kind: "layer", layer: -2},
			{kind: "place", path: "tilemaps/stone.png", layer: -2, data: []float64{64, 48}},
			{kind: "layer", layer: 9},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("tail length %d: callback trace = %#v, want %#v", tail, got, want)
		}
		bounds, ok := data.WorldBounds()
		if !ok || bounds != (WorldBounds{MinWorldX: -32, MinWorldY: -48, WorldWidth: 288, WorldHeight: 176}) {
			t.Fatalf("tail length %d: bounds = %+v, ok = %v", tail, bounds, ok)
		}
	}
}

func TestTileSourceOrderAcrossInt32Range(t *testing.T) {
	data := &LegacyMap{TileMap: tileMapData{
		TileSet: tileSet{Sources: []tileSource{
			{ID: math.MinInt32, TexturePath: "min.png"},
			{ID: -1, TexturePath: "negative.png"},
			{ID: math.MaxInt32, TexturePath: "max.png"},
		}},
		Layers: []tilemapLayer{{TileData: []int32{math.MaxInt32, 0, 0, 0, 0, math.MinInt32, 1, 1, 0, 0, -1, 2, 2, 0, 0}}},
	}}
	var paths []string
	data.PlaceTiles(func(string, []float64) {}, func(int64) {}, func(_ []float64, path string, _ int64) {
		paths = append(paths, path)
	})
	if !slices.Equal(paths, []string{"tilemaps/min.png", "tilemaps/negative.png", "tilemaps/max.png"}) {
		t.Fatalf("tile source order = %v", paths)
	}
}

func TestLegacyMapWorldBounds(t *testing.T) {
	data := &LegacyMap{
		TileMap: tileMapData{
			TileSize: tileSize{Width: 32, Height: 16},
			Layers: []tilemapLayer{
				{TileData: []int32{1, 2, 3, 0, 0, 1, 4, 5, 0, 0}},
			},
		},
	}

	got, ok := data.WorldBounds()
	if !ok {
		t.Fatal("WorldBounds ok = false, want true")
	}
	want := WorldBounds{
		MinWorldX:   64,
		MinWorldY:   32,
		WorldWidth:  96,
		WorldHeight: 48,
	}
	if got != want {
		t.Fatalf("WorldBounds = %#v, want %#v", got, want)
	}
}

func TestLegacyMapWorldBoundsNoTiles(t *testing.T) {
	data := &LegacyMap{
		TileMap: tileMapData{
			TileSize: tileSize{Width: 32, Height: 16},
			Layers:   []tilemapLayer{{}},
		},
	}

	for _, empty := range []*LegacyMap{nil, {}, data} {
		if got, ok := empty.WorldBounds(); ok || got != (WorldBounds{}) {
			t.Fatalf("empty bounds = %+v, %v; want zero, false", got, ok)
		}
	}
}

func TestLegacyMapPlaceTilesWidensCoordinateProducts(t *testing.T) {
	data := &LegacyMap{TileMap: tileMapData{
		TileSize: tileSize{Width: 64, Height: 64},
		TileSet:  tileSet{Sources: []tileSource{{ID: 1, TexturePath: "terrain.png"}}},
		Layers: []tilemapLayer{{TileData: []int32{
			1, 1 << 26, -(1 << 26), 0, 0,
			1, math.MinInt32, math.MaxInt32, 0, 0,
		}}},
	}}
	var positions []float64
	data.PlaceTiles(func(string, []float64) {}, func(int64) {}, func(got []float64, _ string, _ int64) {
		positions = append(positions, got...)
	})
	want := []float64{4294967296, -4294967296, -137438953472, 137438953408}
	if !slices.Equal(positions, want) {
		t.Fatalf("tile positions = %v, want %v", positions, want)
	}
}

func TestLegacyMapWorldBoundsIntegerEdges(t *testing.T) {
	tests := []struct {
		name                   string
		minX, maxX, minY, maxY int32
		width, height          int32
		want                   [4]int64
		bits                   int
	}{
		{"ordinary negative", -2, 1, -1, 2, 32, 16, [4]int64{-64, -32, 128, 64}, 32},
		{"upper x edge", math.MaxInt32, math.MaxInt32, 0, 0, 1, 1, [4]int64{math.MaxInt32, -1, 1, 1}, 64},
		{"lower y edge", 0, 0, math.MinInt32, math.MinInt32, 1, 1, [4]int64{0, -2147483649, 1, 1}, 64},
		{"upper y edge", 0, 0, 1 << 30, 1 << 30, 1, 2, [4]int64{0, math.MaxInt32 - 1, 1, 2}, 64},
		{"top negation", 0, 0, math.MinInt32 + 1, math.MinInt32 + 1, 1, 1, [4]int64{0, math.MinInt32, 1, 1}, 64},
		{"wide span", math.MinInt32, math.MaxInt32, 0, 0, 1, 1, [4]int64{math.MinInt32, -1, 4294967296, 1}, 64},
		{"negative tile size", math.MinInt32, math.MinInt32, math.MaxInt32, math.MaxInt32, -1, -1, [4]int64{2147483648, -2147483646, -1, -1}, 64},
		{"maximum positive span", math.MinInt32, math.MaxInt32, math.MinInt32, math.MaxInt32, math.MaxInt32, math.MaxInt32, [4]int64{-4611686016279904256, -4611686018427387903, 9223372032559808512, 9223372032559808512}, 64},
		{"minimum negative span", math.MinInt32, math.MaxInt32, math.MinInt32, math.MaxInt32, math.MinInt32, math.MinInt32, [4]int64{4611686018427387904, 4611686020574871552, math.MinInt64, math.MinInt64}, 64},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := &LegacyMap{TileMap: tileMapData{
				TileSize: tileSize{Width: test.width, Height: test.height},
				Layers: []tilemapLayer{{TileData: []int32{
					1, test.minX, test.minY, 0, 0,
					1, test.maxX, test.maxY, 0, 0,
				}}},
			}}
			got, ok := data.WorldBounds()
			if strconv.IntSize < test.bits {
				if ok || got != (WorldBounds{}) {
					t.Fatalf("unrepresentable bounds = (%+v, %v), want zero/false", got, ok)
				}
				return
			}
			want := WorldBounds{int(test.want[0]), int(test.want[1]), int(test.want[2]), int(test.want[3])}
			if !ok || got != want {
				t.Fatalf("bounds = (%+v, %v), want (%+v, true)", got, ok, want)
			}
		})
	}
}

func (d testDir) Open(name string) (io.ReadCloser, error) {
	content, ok := d[name]
	if !ok {
		return nil, errors.New("file not found")
	}
	return io.NopCloser(strings.NewReader(content)), nil
}

func (d testDir) Close() error {
	return nil
}
