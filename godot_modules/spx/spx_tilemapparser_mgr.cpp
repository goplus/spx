/**************************************************************************/
/*  spx_tilemapparser_mgr.cpp                                             */
/**************************************************************************/
/*                         This file is part of:                          */
/*                             GODOT ENGINE                               */
/*                        https://godotengine.org                         */
/**************************************************************************/
/* Copyright (c) 2014-present Godot Engine contributors (see AUTHORS.md). */
/* Copyright (c) 2007-2014 Juan Linietsky, Ariel Manzur.                  */
/*                                                                        */
/* Permission is hereby granted, free of charge, to any person obtaining  */
/* a copy of this software and associated documentation files (the        */
/* "Software"), to deal in the Software without restriction, including    */
/* without limitation the rights to use, copy, modify, merge, publish,    */
/* distribute, sublicense, and/or sell copies of the Software, and to     */
/* permit persons to whom the Software is furnished to do so, subject to  */
/* the following conditions:                                              */
/*                                                                        */
/* The above copyright notice and this permission notice shall be         */
/* included in all copies or substantial portions of the Software.        */
/*                                                                        */
/* THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND,        */
/* EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF     */
/* MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. */
/* IN NO EVENT SHALL THE AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY   */
/* CLAIM, DAMAGES OR OTHER LIABILITY, WHETHER IN AN ACTION OF CONTRACT,   */
/* TORT OR OTHERWISE, ARISING FROM, OUT OF OR IN CONNECTION WITH THE      */
/* SOFTWARE OR THE USE OR OTHER DEALINGS IN THE SOFTWARE.                 */
/**************************************************************************/

#include "spx_tilemapparser_mgr.h"

#include "core/core_bind.h"
#include "core/io/marshalls.h"
#include "scene/2d/tile_map_layer.h"
#include "scene/resources/2d/tile_set.h"
#include "spx_asset_fs.h"
#include "spx_engine.h"
#include "spx_res_mgr.h"

// ============================================================================
// Godot Object Creation Methods
// ============================================================================

Ref<TileSet> SpxTilemapparserMgr::_create_tileset(const SpxTileSetData &data, const String &base_path) {
	Ref<TileSet> tileset;
	tileset.instantiate();

	tileset->set_tile_size(data.tile_size);

	for (int i = 0; i < data.physics_layers.size(); i++) {
		const SpxPhysicsLayerData &layer_data = data.physics_layers[i];
		tileset->add_physics_layer();
		tileset->set_physics_layer_collision_layer(i, layer_data.collision_layer);
		tileset->set_physics_layer_collision_mask(i, layer_data.collision_mask);
	}

	for (const SpxTileSetSourceData &source : data.sources) {
		_create_atlas_source(tileset, source, base_path);
	}

	return tileset;
}

void SpxTilemapparserMgr::_create_atlas_source(Ref<TileSet> tileset, const SpxTileSetSourceData &data, const String &base_path) {
	// Only support "atlas" type
	if (data.type != "atlas") {
		print_line("SpxTilemapparserMgr: Skipping non-atlas source type: " + data.type);
		return;
	}

	// Load texture using SPX resource manager (direct loading)
	if (data.texture.is_empty()) {
		print_error("SpxTilemapparserMgr: Source " + itos(data.id) + " has no texture");
		return;
	}

	// Match the mounted texture's cache key without simplify_path(), which
	// would turn literal backslashes into separators.
	String texture_path = data.texture;
	while (texture_path.begins_with("./")) {
		texture_path = texture_path.substr(2);
	}
	const String full_texture_path = base_path.path_join(texture_path);
	// Tilemap texture references are read here, outside Go's path resolver.
	if (data.texture.contains("\\") && !SpxAssetFS::has_literal_backslash(full_texture_path)) {
		print_error("SpxTilemapparserMgr: Literal backslash unsupported in texture path: " + full_texture_path);
		return;
	}
	Ref<Texture2D> texture = resMgr->load_texture_checked(full_texture_path, true);
	if (texture.is_null()) {
		print_error("SpxTilemapparserMgr: Failed to load texture: " + full_texture_path);
		return;
	}

	Ref<TileSetAtlasSource> atlas;
	atlas.instantiate();
	atlas->set_texture(texture);
	atlas->set_texture_region_size(data.texture_region_size);
	atlas->set_margins(data.margins);
	atlas->set_separation(data.separation);

	// Add source to tileset FIRST - this is required so that TileData can access
	// the TileSet's physics layers configuration. When add_source is called,
	// it triggers set_tile_set() which initializes the physics array in TileData.
	tileset->add_source(atlas, data.id);

	// Create tiles (now TileData will have correct physics layer count)
	for (const SpxTileData &tile_data : data.tiles) {
		atlas->create_tile(tile_data.atlas_coords, tile_data.size_in_atlas);

		TileData *td = atlas->get_tile_data(tile_data.atlas_coords, 0);
		if (td != nullptr) {
			_setup_tile_physics(td, tile_data, tileset->get_physics_layers_count());
		}
	}
}

void SpxTilemapparserMgr::_setup_tile_physics(TileData *tile_data, const SpxTileData &data, int physics_layer_count) {
	for (const SpxTilePhysicsData &phys_data : data.physics) {
		const int layer_id = phys_data.layer;
		ERR_CONTINUE_MSG(layer_id < 0 || layer_id >= physics_layer_count, "Tile collision references an invalid physics layer.");

		for (int p = 0; p < phys_data.polygons.size(); p++) {
			const Vector<float> &polygon_flat = phys_data.polygons[p];

			// Convert flat array to Vector<Vector2>
			Vector<Vector2> polygon;
			int point_count = polygon_flat.size() / 2;
			polygon.resize(point_count);
			for (int k = 0; k < point_count; k++) {
				polygon.write[k] = Vector2(polygon_flat[k * 2], polygon_flat[k * 2 + 1]);
			}

			if (polygon.size() >= 3) {
				// Ensure enough polygons exist
				if (tile_data->get_collision_polygons_count(layer_id) <= p) {
					tile_data->set_collision_polygons_count(layer_id, p + 1);
				}
				tile_data->set_collision_polygon_points(layer_id, p, polygon);
			}
		}
	}
}

TileMapLayer *SpxTilemapparserMgr::_create_tilemap_layer(const SpxTileMapLayerData &data, Ref<TileSet> tileset, const Vector2 &node_offset) {
	TileMapLayer *layer = memnew(TileMapLayer);

	layer->set_name(data.name.is_empty() ? "layer" : data.name);
	layer->set_z_index(data.z_index);

	// Set offset (position) - combine layer offset with tilemap node offset for centering
	layer->set_position(data.offset + node_offset);

	layer->set_enabled(data.enabled);
	layer->set_tile_set(tileset);

	// Parse tile_map_data (Base64 encoded binary data)
	if (!data.tile_map_data_base64.is_empty()) {
		Vector<uint8_t> bytes = core_bind::Marshalls::get_singleton()->base64_to_raw(data.tile_map_data_base64);
		if (bytes.size() > 0) {
			layer->set_tile_map_data_from_array(bytes);
		}
	}

	return layer;
}

// ============================================================================
// Lifecycle Methods
// ============================================================================

static void free_tilemap_layers(const Vector<ObjectID> &layers, bool immediate = false) {
	for (ObjectID id : layers) {
		Node *layer = Object::cast_to<Node>(ObjectDB::get_instance(id));
		if (!layer) {
			continue;
		}
		if (immediate) {
			memdelete(layer);
		} else {
			layer->queue_free();
		}
	}
}

void SpxTilemapparserMgr::on_destroy() {
	destroy_all_tilemaps();
}

void SpxTilemapparserMgr::on_reset(int reset_code) {
	destroy_all_tilemaps();
}

// ============================================================================
// Main API
// ============================================================================

void SpxTilemapparserMgr::load_tilemap(GdString json_path) {
	_load_tilemap(json_path, false);
}

GdBool SpxTilemapparserMgr::replace_tilemap(GdString json_path) {
	return _load_tilemap(json_path, true);
}

bool SpxTilemapparserMgr::_load_tilemap(GdString json_path, bool replace_all) {
	String path = SpxStr(json_path);
	String engine_path = resMgr->_to_engine_path(path);

	SpxTileMapData data;
	if (!SpxTileMapData::parse_from_file(engine_path, data)) {
		return false;
	}

	String tilemap_name = data.name.is_empty() ? SpxAssetFS::get_file(SpxAssetFS::get_base_dir(path)) : data.name;
	if (tilemap_name.is_empty()) {
		tilemap_name = SpxAssetFS::get_file(path).get_basename();
	}

	if (!replace_all && tilemap_layers.has(tilemap_name)) {
		print_line("SpxTilemapparserMgr: Tilemap already loaded: " + tilemap_name);
		return true;
	}

	Node *spx_root = get_spx_root();
	ERR_FAIL_NULL_V(spx_root, false);
	// Keep the active layers until all new layers are attached.
	Ref<TileSet> tileset = _create_tileset(data.tileset, SpxAssetFS::get_base_dir(engine_path));
	Vector<ObjectID> layers;
	for (const SpxTileMapLayerData &layer_data : data.layers) {
		TileMapLayer *layer = _create_tilemap_layer(layer_data, tileset, data.node_offset);
		layers.push_back(layer->get_instance_id());
		spx_root->add_child(layer);
		if (layer->get_parent() != spx_root) {
			free_tilemap_layers(layers, true);
			return false;
		}
	}

	if (replace_all) {
		destroy_all_tilemaps();
	}
	tilemap_layers[tilemap_name] = layers;
	return true;
}

void SpxTilemapparserMgr::unload_tilemap(GdString name) {
	String tilemap_name = SpxStr(name);
	if (const Vector<ObjectID> *layers = tilemap_layers.getptr(tilemap_name)) {
		free_tilemap_layers(*layers);
		tilemap_layers.erase(tilemap_name);
	}
}

void SpxTilemapparserMgr::destroy_all_tilemaps() {
	for (const KeyValue<String, Vector<ObjectID>> &kv : tilemap_layers) {
		free_tilemap_layers(kv.value);
	}
	tilemap_layers.clear();
}

// ============================================================================
// Query API
// ============================================================================

GdBool SpxTilemapparserMgr::has_tilemap(GdString name) {
	return tilemap_layers.has(SpxStr(name));
}

GdInt SpxTilemapparserMgr::get_tilemap_layer_count(GdString name) {
	const Vector<ObjectID> *layers = tilemap_layers.getptr(SpxStr(name));
	return layers ? layers->size() : 0;
}
