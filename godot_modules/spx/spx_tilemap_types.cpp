/**************************************************************************/
/*  spx_tilemap_types.cpp                                                 */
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

#include "spx_tilemap_types.h"

#include "core/io/file_access.h"
#include "core/io/json.h"

// ============================================================================
// Helper functions for parsing arrays
// ============================================================================

template <typename T>
static T _parse_vector2(const Dictionary &dict, const Variant &key, T fallback) {
	const Variant *value = dict.getptr(key);
	if (!value) {
		return fallback;
	}
	const Array coords = *value;
	return coords.size() >= 2 ? T(coords[0], coords[1]) : T();
}

template <typename T>
static void _parse_object_array(const Dictionary &dict, const Variant &key, Vector<T> &result) {
	result.clear();
	const Variant *array = dict.getptr(key);
	if (!array) {
		return;
	}
	const Array entries = *array;
	for (const Variant &value : entries) {
		T entry;
		entry.from_json(value);
		result.push_back(entry);
	}
}

void SpxPhysicsLayerData::from_json(const Dictionary &dict) {
	collision_layer = dict.get("collision_layer", 1);
	collision_mask = dict.get("collision_mask", 1);
}

void SpxTilePhysicsData::from_json(const Dictionary &dict) {
	layer = dict.get("layer", 0);

	polygons.clear();
	if (const Variant *value = dict.getptr("polygons")) {
		const Array entries = *value;
		for (const Variant &polygon : entries) {
			polygons.push_back(PackedFloat32Array(polygon));
		}
	}
}

void SpxTileData::from_json(const Dictionary &dict) {
	atlas_coords = _parse_vector2(dict, "atlas_coords", atlas_coords);
	size_in_atlas = _parse_vector2(dict, "size_in_atlas", Vector2i(1, 1));
	_parse_object_array(dict, "physics", physics);
}

void SpxTileSetSourceData::from_json(const Dictionary &dict) {
	id = dict.get("id", 0);
	type = dict.get("type", "atlas");
	texture = dict.get("texture", "");

	texture_region_size = _parse_vector2(dict, "texture_region_size", texture_region_size);
	margins = _parse_vector2(dict, "margins", margins);
	separation = _parse_vector2(dict, "separation", separation);
	_parse_object_array(dict, "tiles", tiles);
}

void SpxTileSetData::from_json(const Dictionary &dict) {
	tile_size = _parse_vector2(dict, "tile_size", tile_size);
	tile_shape = dict.get("tile_shape", "square");

	_parse_object_array(dict, "physics_layers", physics_layers);
	_parse_object_array(dict, "sources", sources);
}

void SpxTileMapLayerData::from_json(const Dictionary &dict) {
	name = dict.get("name", "");
	z_index = dict.get("z_index", 0);
	enabled = dict.get("enabled", true);

	offset = _parse_vector2(dict, "offset", offset);
	tile_map_data_base64 = dict.get("tile_map_data", "");
}

void SpxTileMapData::from_json(const Dictionary &dict) {
	version = dict.get("version", 1);
	name = dict.get("name", "");

	node_offset = _parse_vector2(dict, "node_offset", node_offset);
	if (const Variant *value = dict.getptr("tileset")) {
		tileset.from_json(*value);
	}

	_parse_object_array(dict, "layers", layers);
}

bool SpxTileMapData::parse_from_file(const String &json_path, SpxTileMapData &out_data) {
	Ref<FileAccess> file = FileAccess::open(json_path, FileAccess::READ);
	if (file.is_null()) {
		ERR_PRINT("SpxTileMapData: Failed to open JSON file: " + json_path);
		return false;
	}

	String json_content = file->get_as_text();

	if (json_content.is_empty()) {
		ERR_PRINT("SpxTileMapData: JSON file is empty: " + json_path);
		return false;
	}

	JSON json;
	Error err = json.parse(json_content);
	if (err != OK) {
		ERR_PRINT("SpxTileMapData: " + json_path + ":" + itos(json.get_error_line()) + ": " + json.get_error_message());
		return false;
	}

	const Variant data = json.get_data();
	if (data.get_type() != Variant::DICTIONARY || Dictionary(data).is_empty()) {
		ERR_PRINT("SpxTileMapData: Expected a non-empty JSON object: " + json_path);
		return false;
	}

	out_data.from_json(data);
	return true;
}
