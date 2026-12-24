/**************************************************************************/
/*  spx_scene_mgr.cpp                                                     */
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

#include "spx_scene_mgr.h"

#include "core/config/project_settings.h"
#include "scene/2d/physics/collision_shape_2d.h"
#include "scene/2d/sprite_2d.h"
#include "scene/resources/2d/capsule_shape_2d.h"
#include "scene/resources/2d/circle_shape_2d.h"
#include "scene/resources/2d/convex_polygon_shape_2d.h"
#include "scene/resources/2d/rectangle_shape_2d.h"

#include "spx_abi.h"
#include "spx_coordinate.h"
#include "spx_camera_mgr.h"
#include "spx_draw_tiles.h"
#include "spx_engine.h"
#include "spx_layer_sorter.h"
#include "spx_physics_mgr.h"
#include "spx_res_mgr.h"
#include "spx_sprite.h"
#include "spx_sprite_mgr.h"

void SpxSceneMgr::_request_export(SubViewport *viewport) {
	viewport_to_export = viewport->get_instance_id();
	elapsed = 0.0;
}

void SpxSceneMgr::_cancel_export() {
	if (auto *viewport = Object::cast_to<SubViewport>(ObjectDB::get_instance(viewport_to_export))) {
		if (Node *parent = viewport->get_parent()) {
			parent->remove_child(viewport);
		}
		viewport->queue_free();
	}
	viewport_to_export = ObjectID();
}

void SpxSceneMgr::_export_vp_png(SubViewport *viewport) {
	Ref<Image> image = viewport->get_texture()->get_image();
	Error err = image.is_valid() ? image->save_png(DEFAULT_SAVE_PATH) : ERR_UNAVAILABLE;
	String full_path = ProjectSettings::get_singleton()->globalize_path(DEFAULT_SAVE_PATH);
	if (err == OK) {
		print_line_rich("TileMap scene saved to: " + full_path);
	} else {
		print_error("Failed to save TileMap scene!");
	}

	viewport->queue_free();
}

void SpxSceneMgr::_clear_pure_sprites() {
	for (const auto &pair : id_pure_sprites) {
		if (Node *node = Object::cast_to<Node>(ObjectDB::get_instance(pair.value))) {
			node->queue_free();
		}
	}
	id_pure_sprites.clear();
}

void SpxSceneMgr::on_awake() {
	last_current_scene = get_tree()->get_current_scene();
	pure_sprite_root = memnew(Node2D);
	pure_sprite_root->set_name("pure_sprite_root");
	get_spx_root()->add_child(pure_sprite_root);
}

void SpxSceneMgr::on_update(float delta) {
	Node *current_scene = get_tree()->get_current_scene();
	auto *camera = cameraMgr;
	// An accepted change/reload has no current scene until Godot flushes it.
	if (camera->is_camera_available() ? current_scene != last_current_scene : current_scene != nullptr) {
		last_current_scene = current_scene;
		camera->on_scene_changed(current_scene);
	}
	if (viewport_to_export.is_valid()) {
		elapsed += delta;
		if (elapsed >= 1.0) {
			auto *viewport = Object::cast_to<SubViewport>(ObjectDB::get_instance(viewport_to_export));
			viewport_to_export = ObjectID();
			if (viewport) {
				_export_vp_png(viewport);
			}
		}
	}
}

void SpxSceneMgr::on_destroy() {
	last_current_scene = nullptr;
	_cancel_export();
	// Clear pure sprites without recreating the root node (we're destroying)
	_clear_pure_sprites();
	SpxLayerSorter::instance().reset();
	if (pure_sprite_root) {
		pure_sprite_root->queue_free();
	}
	pure_sprite_root = nullptr;
}

void SpxSceneMgr::on_reset(int reset_code) {
	_cancel_export();
	clear_pure_sprites();
}

void SpxSceneMgr::collect_sortable_sprites(Vector<ISortableSprite *> &out) {
	for (auto it = id_pure_sprites.begin(); it;) {
		auto current = it;
		++it;
		Node *node = Object::cast_to<Node>(ObjectDB::get_instance(current->value));
		if (!node || node->is_queued_for_deletion()) {
			id_pure_sprites.remove(current);
			continue;
		}
		auto *sprite = dynamic_cast<ISortableSprite *>(node);
		if (sprite && sprite->is_node_valid()) {
			out.push_back(sprite);
		}
	}
}

Rect2 SpxSceneMgr::get_scene_bounds(Node *node) {
	Rect2 total_rect;

	for (int i = 0; i < node->get_child_count(false); i++) {
		Node *child = node->get_child(i, false);
		Rect2 child_rect;

		if (TileMapLayer *tml = Object::cast_to<TileMapLayer>(child)) {
			Rect2 tml_rect = get_tilemap_bounds(tml);
			if (tml_rect.has_area()) {
				child_rect = tml->get_global_transform().xform(tml_rect);
			}

		} else if (SpxSprite *sp = Object::cast_to<SpxSprite>(child)) {
			child_rect = sp->get_rect();
		}

		if (child_rect.has_area()) {
			total_rect = total_rect.has_area() ? total_rect.merge(child_rect) : child_rect;
		}

		Rect2 descendants_rect = get_scene_bounds(child);
		if (descendants_rect.has_area()) {
			total_rect = total_rect.has_area() ? total_rect.merge(descendants_rect) : descendants_rect;
		}
	}

	return total_rect;
}

Rect2 SpxSceneMgr::get_tilemap_bounds(TileMapLayer *layer) {
	if (!layer || layer->get_tile_set().is_null()) {
		return Rect2();
	}

	Rect2i used = layer->get_used_rect();

	if (used.size == Vector2i(0, 0)) {
		return Rect2();
	}

	Vector2 top_left = layer->map_to_local(used.position);
	Vector2 bottom_right = layer->map_to_local(used.position + used.size);

	return Rect2(top_left - Vector2(layer->get_tile_set()->get_tile_size()) / 2, bottom_right - top_left);
}

void SpxSceneMgr::export_scene_as_png(Node *root) {
	if (!root) {
		print_error("Root is null");
		return;
	}

	Rect2 rect = get_scene_bounds(root);
	if (rect.size == Vector2(0, 0)) {
		print_error("No TileMapLayer found in scene!");
		return;
	}

	_cancel_export();
	Node *copy = root->duplicate(Node::DUPLICATE_USE_INSTANTIATION);
	if (!copy) {
		print_error("Failed to duplicate scene for export!");
		return;
	}

	SubViewport *viewport = memnew(SubViewport);
	viewport->set_size(rect.size);
	viewport->set_update_mode(SubViewport::UPDATE_ALWAYS);
	viewport->set_clear_mode(SubViewport::CLEAR_MODE_ALWAYS);

	if (Node2D *n2d = Object::cast_to<Node2D>(copy)) {
		n2d->set_position(n2d->get_global_position() - rect.position);
	}
	viewport->add_child(copy);
	// Pending snapshots must not affect authored scene bounds.
	get_spx_root()->add_child(viewport, false, Node::INTERNAL_MODE_BACK);
	_request_export(viewport);
}

void SpxSceneMgr::change_scene_to_file(GdString path) {
	auto *camera = cameraMgr;
	const bool was_available = camera->is_camera_available();
	camera->set_camera_available(false);
	const Error result = get_tree()->change_scene_to_file(SpxStr(path));
	if (result != OK) {
		camera->set_camera_available(was_available);
	}
}

void SpxSceneMgr::destroy_all_sprites() {
	spriteMgr->destroy_all_sprites();
}

GdInt SpxSceneMgr::reload_current_scene() {
	auto *camera = cameraMgr;
	const bool was_available = camera->is_camera_available();
	camera->set_camera_available(false);
	const Error result = get_tree()->reload_current_scene();
	if (result != OK) {
		camera->set_camera_available(was_available);
	}
	return result;
}

void SpxSceneMgr::unload_current_scene() {
	// Unloading an empty tree does not cancel an already pending change.
	if (!get_tree()->get_current_scene()) {
		return;
	}
	auto *camera = cameraMgr;
	camera->set_camera_available(false);
	get_tree()->unload_current_scene();
	last_current_scene = get_tree()->get_current_scene();
	camera->on_scene_changed(last_current_scene);
}

void SpxSceneMgr::clear_pure_sprites() {
	_clear_pure_sprites();
	if (pure_sprite_root) {
		pure_sprite_root->queue_free();
		pure_sprite_root = memnew(Node2D);
		pure_sprite_root->set_name("pure_sprite_root");
		get_spx_root()->add_child(pure_sprite_root);
	}
}

void SpxSceneMgr::create_pure_sprite(GdString texture_path, GdVec2 pos, GdInt zindex) {
	if (pure_sprite_root == nullptr) {
		return;
	}
	create_render_sprite(texture_path, pos, 0, GdVec2(1, 1), zindex, GdVec2(0, 0));
}

void SpxSceneMgr::destroy_pure_sprite(GdObj id) {
	const auto *entry = id_pure_sprites.find(id);
	if (!entry) {
		return;
	}
	Node *node = Object::cast_to<Node>(ObjectDB::get_instance(entry->value()));
	id_pure_sprites.erase(id);
	if (node) {
		node->queue_free();
	}
}

GdObj SpxSceneMgr::create_render_sprite(GdString texture_path, GdVec2 pos, GdFloat degree, GdVec2 scale, GdInt zindex, GdVec2 pivot) {
	if (pure_sprite_root == nullptr) {
		return NULL_OBJECT_ID;
	}

	SpxRenderSprite *sprite = memnew(SpxRenderSprite);
	sprite->set_pivot(spx_to_godot_vec2(pivot));
	auto path_str = SpxStr(texture_path);
	Ref<Texture2D> texture = resMgr->load_texture(path_str, true);
	sprite->set_texture(texture);
	sprite->set_position(spx_to_godot_vec2(pos));
	sprite->set_rotation_degrees(degree);
	sprite->set_scale(Vector2(scale.x, scale.y));
	sprite->set_name(path_str.get_file());
	sprite->set_z_index(zindex);

	GdObj id = get_unique_id();
	sprite->set_sort_id(id);
	id_pure_sprites[id] = sprite->get_instance_id();

	pure_sprite_root->add_child(sprite);

	return id;
}

GdObj SpxSceneMgr::create_static_sprite(GdString texture_path, GdVec2 pos, GdFloat degree, GdVec2 scale, GdInt zindex, GdVec2 pivot, GdInt collider_type, GdVec2 collider_pivot, GdArray collider_params) {
	if (pure_sprite_root == nullptr) {
		return NULL_OBJECT_ID;
	}
	auto type = (ColliderType)collider_type;
	if (type == ColliderType::NONE) {
		return create_render_sprite(texture_path, pos, degree, scale, zindex, pivot);
	}
	auto data_len = collider_params == nullptr ? 0 : collider_params->size;
	const float *collider_data = nullptr;
	if (data_len > 0) {
		collider_data = SpxAbi::get_array<float>(collider_params, 0);
		if (collider_data == nullptr) {
			print_error("Invalid collider parameters array");
			return NULL_OBJECT_ID;
		}
	} else if (data_len < 0) {
		print_error("Invalid collider parameters array");
		return NULL_OBJECT_ID;
	}

	auto path_str = SpxStr(texture_path);
	// Create StaticBody2D
	SpxStaticSprite *static_body = memnew(SpxStaticSprite);
	static_body->set_position(spx_to_godot_vec2(pos));
	static_body->set_rotation_degrees(degree);
	static_body->set_name(path_str.get_file());

	// Load and create sprite child
	Sprite2D *sprite = memnew(Sprite2D);
	Ref<Texture2D> texture = resMgr->load_texture(path_str, true);
	sprite->set_texture(texture);
	sprite->set_z_index(zindex);
	static_body->add_child(sprite);
	sprite->set_position(spx_to_godot_vec2(pivot));

	// Create the requested collision shape.
	CollisionShape2D *collision_shape = memnew(CollisionShape2D);

	static_body->set_collider(collision_shape);
	static_body->add_child(collision_shape);
	collision_shape->set_position(spx_to_godot_vec2(collider_pivot));
	switch (type) {
		case ColliderType::CIRCLE: {
			Ref<CircleShape2D> circle = memnew(CircleShape2D);
			if (data_len > 0) {
				circle->set_radius(collider_data[0]);
			}
			collision_shape->set_shape(circle);
			break;
		}
		case ColliderType::RECT: {
			Ref<RectangleShape2D> rect = memnew(RectangleShape2D);
			if (data_len >= 2) {
				rect->set_size(Vector2(collider_data[0], collider_data[1]));
			}
			collision_shape->set_shape(rect);
			break;
		}
		case ColliderType::CAPSULE: {
			Ref<CapsuleShape2D> capsule = memnew(CapsuleShape2D);
			if (data_len >= 2) {
				capsule->set_radius(collider_data[0] / 2);
				capsule->set_height(collider_data[1]);
			}
			collision_shape->set_shape(capsule);
			break;
		}
		case ColliderType::POLYGON: {
			Ref<ConvexPolygonShape2D> polygon = memnew(ConvexPolygonShape2D);
			Vector<Vector2> points = {};
			auto len = data_len;
			for (int i = 0; i + 1 < len; i += 2) {
				points.append(spx_to_godot_vec2(Vector2(collider_data[i], collider_data[i + 1])));
			}
			polygon->set_points(points);
			collision_shape->set_shape(polygon);
			break;
		}
		default:
			print_error("Invalid collider type: " + itos((int)type));
			break;
	}

	static_body->set_scale(Vector2(scale.x, scale.y));
	// Assign unique ID and register
	GdObj id = get_unique_id();
	static_body->set_sort_id(id);
	id_pure_sprites[id] = static_body->get_instance_id();

	// Add to scene tree
	pure_sprite_root->add_child(static_body);

	return id;
}
