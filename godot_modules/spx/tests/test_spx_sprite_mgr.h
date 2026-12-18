/**************************************************************************/
/*  test_spx_sprite_mgr.h                                                 */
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

#ifndef TEST_SPX_SPRITE_MGR_H
#define TEST_SPX_SPRITE_MGR_H

#include "../spx_camera_mgr.h"
#include "../spx_image_texture.h"
#include "../spx_layer_sorter.h"
#include "../spx_physics_mgr.h"
#include "../spx_sprite.h"
#include "../spx_sprite_mgr.h"
#include "core/error/error_macros.h"
#include "core/object/script_language.h"
#include "core/templates/hash_set.h"
#include "scene/2d/visible_on_screen_notifier_2d.h"
#include "scene/resources/2d/capsule_shape_2d.h"
#include "scene/resources/2d/circle_shape_2d.h"
#include "scene/resources/2d/convex_polygon_shape_2d.h"
#include "scene/resources/2d/rectangle_shape_2d.h"
#include "scene/resources/atlas_texture.h"
#include "scene/resources/material.h"
#include "scene/resources/packed_scene.h"
#include "scene/resources/placeholder_textures.h"
#include "scene/resources/shader.h"
#include "spx_test_fixtures.h"

#include <cmath>

namespace TestSpxSpriteMgr {

struct GodotErrorCounter {
	int count = 0;
	ErrorHandlerList handler;

	GodotErrorCounter() {
		handler.userdata = &count;
		handler.errfunc = [](void *p_data, const char *, const char *, int, const char *, const char *, bool, ErrorHandlerType p_type) {
			if (p_type == ERR_HANDLER_ERROR) {
				++*static_cast<int *>(p_data);
			}
		};
		add_error_handler(&handler);
	}
	~GodotErrorCounter() { remove_error_handler(&handler); }
};

struct ScriptLanguageFixture {
	ScriptLanguage *language = nullptr;

	ScriptLanguageFixture() {
		// --test skips the language initialization normally performed by Main.
		for (int i = 0; i < ScriptServer::get_language_count(); ++i) {
			if (ScriptServer::get_language(i)->get_type() == "GDScript") {
				language = ScriptServer::get_language(i);
				language->init();
				break;
			}
		}
		REQUIRE(language != nullptr);
	}

	~ScriptLanguageFixture() {
		if (language) {
			language->finish();
		}
	}
};

TEST_CASE("[SceneTree][SPX] Sprite manager converts coordinates and owns sprite lifetime") {
	TestSpx::EngineScene scene;
	SpxSpriteMgr *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2(10, 20));
	SpxSprite *sprite = manager->get_sprite(id);
	REQUIRE(sprite != nullptr);
	CHECK(manager->is_sprite_alive(id));
	CHECK(sprite->get_position() == Vector2(10, -20));
	manager->set_transform(id, Vector2(-12, 30), 0.5, Vector2(2, 3), false, Vector2(4, 5));
	CHECK(Vector2(manager->get_position(id)) == Vector2(-12, 30));
	CHECK(sprite->get_position() == Vector2(-12, -30));
	CHECK(manager->get_rotation(id) == doctest::Approx(0.5));
	CHECK(Vector2(manager->get_scale(id)) == Vector2(2, 3));
	CHECK_FALSE(manager->get_visible(id));
	manager->set_visible(id, true);
	CHECK(sprite->is_visible());
	manager->set_position(id, Vector2(7, 8));
	CHECK(sprite->get_position() == Vector2(7, -8));
	manager->set_rotation(id, 0.25);
	CHECK(sprite->get_rotation() == doctest::Approx(0.25));
	manager->set_scale(id, Vector2(1.5, 2));
	CHECK(sprite->get_scale() == Vector2(1.5, 2));
	manager->set_render_scale(id, Vector2(0.5, 0.75));
	CHECK(Vector2(manager->get_render_scale(id)) == Vector2(0.5, 0.75));
	manager->set_pivot(id, Vector2(3, 9));
	CHECK(Vector2(manager->get_pivot(id)) == Vector2(3, 9));
	manager->set_z_index(id, 8);
	CHECK(manager->get_z_index(id) == 8);
	CHECK(sprite->get_z_index() == 8);
	manager->set_type_name(id, "Dragon");
	CHECK(sprite->get_spx_type_name() == "Dragon");
	manager->set_process(id, false);
	manager->set_physic_process(id, false);
	CHECK_FALSE(sprite->is_processing());
	CHECK_FALSE(sprite->is_physics_processing());
	Node2D *child = memnew(Node2D);
	child->set_name("attachment");
	sprite->add_child(child);
	manager->set_child_position(id, "attachment", Vector2(5, 6));
	CHECK(child->get_position() == Vector2(5, -6));
	CHECK(Vector2(manager->get_child_position(id, "attachment")) == Vector2(5, 6));
	manager->set_child_rotation(id, "attachment", 0.75);
	CHECK(manager->get_child_rotation(id, "attachment") == doctest::Approx(0.75));
	manager->set_child_scale(id, "attachment", Vector2(2, 4));
	CHECK(Vector2(manager->get_child_scale(id, "attachment")) == Vector2(2, 4));
	CHECK(child->get_scale() == Vector2(2, 4));
	Node *logic = memnew(Node);
	logic->set_name("logic");
	sprite->add_child(logic);
	for (const char *path : { "missing", "logic" }) {
		manager->set_child_position(id, path, Vector2(9, 8));
		manager->set_child_rotation(id, path, 1);
		manager->set_child_scale(id, path, Vector2(3, 4));
		CHECK(Vector2(manager->get_child_position(id, path)) == Vector2());
		CHECK(manager->get_child_rotation(id, path) == 0);
		CHECK(Vector2(manager->get_child_scale(id, path)) == Vector2());
	}
	CHECK(logic->get_parent() == sprite);
	CHECK(child->get_scale() == Vector2(2, 4));
	const GdObj clone = manager->clone_sprite(id);
	REQUIRE(clone != NULL_OBJECT_ID);
	CHECK(clone != id);
	CHECK(Vector2(manager->get_position(clone)) == Vector2(7, 8));
	manager->set_position(clone, Vector2(1, 2));
	CHECK(Vector2(manager->get_position(id)) == Vector2(7, 8));
	Vector<ISortableSprite *> sprites;
	manager->collect_sortable_sprites(sprites);
	CHECK(sprites.size() == 2);
	CHECK(manager->destroy_sprite(id));
	CHECK(sprite->is_queued_for_deletion());
	CHECK_FALSE(manager->is_sprite_alive(id));
	CHECK(manager->get_sprite(id) == nullptr);
	sprites.clear();
	manager->collect_sortable_sprites(sprites);
	REQUIRE(sprites.size() == 1);
	CHECK(sprites[0] == manager->get_sprite(clone));
	ERR_PRINT_OFF;
	CHECK_FALSE(manager->destroy_sprite(id));
	CHECK(manager->clone_sprite(id) == NULL_OBJECT_ID);
	ERR_PRINT_ON;
}

TEST_CASE("[SceneTree][SPX] Destroyed sprite handles return defaults and cannot mutate queued nodes") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2(3, 4));
	auto *sprite = manager->get_sprite(id);
	manager->set_velocity(id, Vector2(5, 6));
	const Transform2D transform = sprite->get_transform();
	const auto frames = sprite->get_anim2d()->get_sprite_frames();
	const auto shape = sprite->get_collider(false)->get_shape();
	Node *parent = sprite->get_parent();
	REQUIRE(manager->destroy_sprite(id));
	const GdObj survivor = manager->create_bare_sprite(Vector2(7, 8));
	REQUIRE(survivor != id);

	// A queued node still exists until the frame ends. Every public operation
	// must respect pending deletion, including setters that load assets.
	ERR_PRINT_OFF;
	for (auto setter : { &SpxSpriteMgr::set_dont_destroy_on_load, &SpxSpriteMgr::pause_anim,
			 &SpxSpriteMgr::stop_anim, &SpxSpriteMgr::move_and_slide }) {
		(manager->*setter)(id);
	}
	for (auto setter : { &SpxSpriteMgr::set_process, &SpxSpriteMgr::set_physic_process,
			 &SpxSpriteMgr::set_debug_collision_visible, &SpxSpriteMgr::set_visible,
			 &SpxSpriteMgr::set_anim_centered, &SpxSpriteMgr::set_anim_flip_h,
			 &SpxSpriteMgr::set_anim_flip_v, &SpxSpriteMgr::set_use_gravity,
			 &SpxSpriteMgr::set_collision_enabled, &SpxSpriteMgr::set_trigger_enabled,
			 &SpxSpriteMgr::clear_collider_shape }) {
		(manager->*setter)(id, false);
	}
	for (auto setter : { &SpxSpriteMgr::set_position, &SpxSpriteMgr::set_scale,
			 &SpxSpriteMgr::set_render_scale, &SpxSpriteMgr::set_pivot,
			 &SpxSpriteMgr::set_anim_offset, &SpxSpriteMgr::set_velocity,
			 &SpxSpriteMgr::add_force, &SpxSpriteMgr::add_impulse }) {
		(manager->*setter)(id, Vector2(90, 80));
	}
	for (auto setter : { &SpxSpriteMgr::set_rotation, &SpxSpriteMgr::set_anim_speed_scale,
			 &SpxSpriteMgr::set_gravity, &SpxSpriteMgr::set_mass,
			 &SpxSpriteMgr::set_gravity_scale, &SpxSpriteMgr::set_drag,
			 &SpxSpriteMgr::set_friction }) {
		(manager->*setter)(id, 12);
	}
	for (auto setter : { &SpxSpriteMgr::set_z_index, &SpxSpriteMgr::set_anim_frame,
			 &SpxSpriteMgr::set_physics_mode, &SpxSpriteMgr::set_collision_layer,
			 &SpxSpriteMgr::set_collision_mask, &SpxSpriteMgr::set_trigger_layer,
			 &SpxSpriteMgr::set_trigger_mask }) {
		(manager->*setter)(id, 2);
	}
	for (auto setter : { &SpxSpriteMgr::set_type_name, &SpxSpriteMgr::set_material_shader,
			 &SpxSpriteMgr::set_texture, &SpxSpriteMgr::set_texture_direct,
			 &SpxSpriteMgr::set_anim, &SpxSpriteMgr::play_backwards_anim }) {
		(manager->*setter)(id, "res://missing_destroyed_sprite_asset");
	}
	for (auto setter : { &SpxSpriteMgr::set_collider_rect, &SpxSpriteMgr::set_collider_capsule,
			 &SpxSpriteMgr::set_trigger_rect, &SpxSpriteMgr::set_trigger_capsule }) {
		(manager->*setter)(id, Vector2(1, 2), Vector2(10, 20));
	}
	for (auto setter : { &SpxSpriteMgr::set_collider_circle, &SpxSpriteMgr::set_trigger_circle }) {
		(manager->*setter)(id, Vector2(1, 2), 10);
	}
	for (auto setter : { &SpxSpriteMgr::set_collider_polygon, &SpxSpriteMgr::set_trigger_polygon }) {
		(manager->*setter)(id, Vector2(), nullptr);
	}
	for (auto setter : { &SpxSpriteMgr::set_texture_atlas, &SpxSpriteMgr::set_texture_atlas_direct }) {
		(manager->*setter)(id, "res://missing_destroyed_sprite_asset", Rect2(0, 0, 1, 1));
	}
	manager->set_transform(id, Vector2(10, 20), 1, Vector2(2, 3), false, Vector2(4, 5));
	manager->set_color(id, Color(1, 0, 0));
	manager->set_child_position(id, "RenderRoot", Vector2(10, 20));
	manager->set_child_rotation(id, "RenderRoot", 1);
	manager->set_child_scale(id, "RenderRoot", Vector2(2, 3));
	manager->set_material_params(id, "amount", 5);
	manager->set_material_params_vec(id, "bounds", 1, 2, 3, 4);
	manager->set_material_params_vec4(id, "bounds", Vector4(1, 2, 3, 4));
	manager->set_material_params_color(id, "color", Color(1, 0, 0));
	manager->play_anim(id, "missing", 1, true, false);

	for (auto getter : { &SpxSpriteMgr::get_position, &SpxSpriteMgr::get_scale,
			 &SpxSpriteMgr::get_render_scale, &SpxSpriteMgr::get_pivot,
			 &SpxSpriteMgr::get_anim_offset, &SpxSpriteMgr::get_velocity,
			 &SpxSpriteMgr::get_last_motion, &SpxSpriteMgr::get_position_delta,
			 &SpxSpriteMgr::get_floor_normal, &SpxSpriteMgr::get_wall_normal,
			 &SpxSpriteMgr::get_real_velocity }) {
		CHECK(Vector2((manager->*getter)(id)) == Vector2());
	}
	for (auto getter : { &SpxSpriteMgr::is_sprite_alive, &SpxSpriteMgr::is_debug_collision_visible,
			 &SpxSpriteMgr::get_visible, &SpxSpriteMgr::is_playing_anim,
			 &SpxSpriteMgr::is_anim_centered, &SpxSpriteMgr::is_anim_flipped_h,
			 &SpxSpriteMgr::is_anim_flipped_v, &SpxSpriteMgr::is_on_floor,
			 &SpxSpriteMgr::is_on_floor_only, &SpxSpriteMgr::is_on_wall,
			 &SpxSpriteMgr::is_on_wall_only, &SpxSpriteMgr::is_on_ceiling,
			 &SpxSpriteMgr::is_on_ceiling_only, &SpxSpriteMgr::is_use_gravity,
			 &SpxSpriteMgr::is_collision_enabled, &SpxSpriteMgr::is_trigger_enabled }) {
		CHECK_FALSE((manager->*getter)(id));
	}
	for (auto getter : { &SpxSpriteMgr::get_rotation, &SpxSpriteMgr::get_gravity,
			 &SpxSpriteMgr::get_mass, &SpxSpriteMgr::get_drag, &SpxSpriteMgr::get_friction }) {
		CHECK((manager->*getter)(id) == 0);
	}
	for (auto getter : { &SpxSpriteMgr::get_anim_speed_scale, &SpxSpriteMgr::get_anim_playing_speed,
			 &SpxSpriteMgr::get_gravity_scale }) {
		CHECK((manager->*getter)(id) == 1);
	}
	for (auto getter : { &SpxSpriteMgr::get_z_index, &SpxSpriteMgr::get_anim_frame,
			 &SpxSpriteMgr::get_physics_mode, &SpxSpriteMgr::get_collision_layer,
			 &SpxSpriteMgr::get_collision_mask, &SpxSpriteMgr::get_trigger_layer,
			 &SpxSpriteMgr::get_trigger_mask }) {
		CHECK((manager->*getter)(id) == 0);
	}
	for (auto getter : { &SpxSpriteMgr::get_texture, &SpxSpriteMgr::get_material_shader,
			 &SpxSpriteMgr::get_anim, &SpxSpriteMgr::get_current_anim_name }) {
		CHECK((manager->*getter)(id) == nullptr);
	}
	CHECK(Color(manager->get_color(id)) == Color());
	CHECK(Vector2(manager->get_child_position(id, "RenderRoot")) == Vector2());
	CHECK(manager->get_child_rotation(id, "RenderRoot") == 0);
	CHECK(Vector2(manager->get_child_scale(id, "RenderRoot")) == Vector2());
	CHECK(manager->get_material_params(id, "amount") == 0);
	CHECK(Vector4(manager->get_material_params_vec4(id, "bounds")) == Vector4());
	CHECK(Color(manager->get_material_params_color(id, "color")) == Color());
	CHECK_FALSE(manager->check_collision(id, survivor, false, false));
	CHECK_FALSE(manager->check_collision(survivor, id, false, false));
	CHECK_FALSE(manager->check_collision_with_sprite(id, survivor, 0.5, true));
	CHECK_FALSE(manager->check_collision_with_sprite(survivor, id, 0.5, true));
	CHECK_FALSE(manager->check_collision_with_point(id, Vector2(3, 4), false));
	CHECK_FALSE(manager->check_collision_by_color(id, Color(1, 0, 0), 0.1, 0.5));
	CHECK_FALSE(manager->check_collision_by_colors(id, Color(1, 0, 0), Color(0, 1, 0), 0.1, 0.5));
	CHECK_FALSE(manager->check_collision_by_alpha(id, 0.5));
	CHECK_FALSE(manager->destroy_sprite(id));
	CHECK(manager->clone_sprite(id) == NULL_OBJECT_ID);
	ERR_PRINT_ON;

	CHECK(sprite->is_queued_for_deletion());
	CHECK(sprite->get_parent() == parent);
	CHECK(sprite->get_transform() == transform);
	CHECK(sprite->get_velocity() == Vector2(5, -6));
	CHECK(sprite->get_anim2d()->get_sprite_frames() == frames);
	CHECK(sprite->get_collider(false)->get_shape() == shape);
	CHECK(sprite->is_visible());
	CHECK(Vector2(manager->get_position(survivor)) == Vector2(7, 8));
	Vector<ISortableSprite *> sprites;
	manager->collect_sortable_sprites(sprites);
	REQUIRE(sprites.size() == 1);
	CHECK(sprites[0] == manager->get_sprite(survivor));
}

TEST_CASE("[SceneTree][SPX] Sprite collider and trigger shapes preserve SPX coordinates") {
	TestSpx::EngineScene scene;
	SpxSpriteMgr *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2());
	SpxSprite *sprite = manager->get_sprite(id);
	REQUIRE(sprite != nullptr);
	auto *body = Object::cast_to<CollisionShape2D>(sprite->get_node(NodePath("Collider2D")));
	auto *trigger = Object::cast_to<CollisionShape2D>(sprite->get_node(NodePath("Area2D/Trigger2D")));
	REQUIRE(body != nullptr);
	REQUIRE(trigger != nullptr);
	for (bool use_trigger : { false, true }) {
		CollisionShape2D *shape = use_trigger ? trigger : body;
		if (use_trigger) {
			manager->set_trigger_rect(id, Vector2(2, 3), Vector2(10, 20));
		} else {
			manager->set_collider_rect(id, Vector2(2, 3), Vector2(10, 20));
		}
		Ref<RectangleShape2D> rectangle = shape->get_shape();
		REQUIRE(rectangle.is_valid());
		CHECK(rectangle->get_size() == Vector2(10, 20));
		CHECK(shape->get_position() == Vector2(2, -3));
		if (use_trigger) {
			manager->set_trigger_circle(id, Vector2(-1, 4), 6);
		} else {
			manager->set_collider_circle(id, Vector2(-1, 4), 6);
		}
		Ref<CircleShape2D> circle = shape->get_shape();
		REQUIRE(circle.is_valid());
		CHECK(circle->get_radius() == 6);
		if (use_trigger) {
			manager->set_trigger_capsule(id, Vector2(), Vector2(8, 20));
		} else {
			manager->set_collider_capsule(id, Vector2(), Vector2(8, 20));
		}
		Ref<CapsuleShape2D> capsule = shape->get_shape();
		REQUIRE(capsule.is_valid());
		CHECK(capsule->get_radius() == 4);
		CHECK(capsule->get_height() == 20);
		float coordinates[] = { -4, -3, 4, -3, 0, 6 };
		GdArrayInfo points = {};
		points.type = GD_ARRAY_TYPE_FLOAT;
		points.size = 6;
		points.data = coordinates;
		if (use_trigger) {
			manager->set_trigger_polygon(id, Vector2(1, 2), &points);
		} else {
			manager->set_collider_polygon(id, Vector2(1, 2), &points);
		}
		Ref<ConvexPolygonShape2D> polygon = shape->get_shape();
		REQUIRE(polygon.is_valid());
		CHECK(polygon->get_points() == Vector<Vector2>({ Vector2(-4, 3), Vector2(4, 3), Vector2(0, -6) }));
		ERR_PRINT_OFF;
		if (use_trigger) {
			manager->set_trigger_polygon(id, Vector2(), nullptr);
		} else {
			manager->set_collider_polygon(id, Vector2(), nullptr);
		}
		ERR_PRINT_ON;
		CHECK(shape->get_shape() == polygon);
	}
	manager->set_collision_layer(id, 5);
	manager->set_collision_mask(id, 10);
	manager->set_trigger_layer(id, 8);
	manager->set_trigger_mask(id, 3);
	CHECK(manager->get_collision_layer(id) == 5);
	CHECK(sprite->get_collision_layer() == 5);
	CHECK(manager->get_collision_mask(id) == 10);
	CHECK(manager->get_trigger_layer(id) == 8);
	CHECK(manager->get_trigger_mask(id) == 3);
	ERR_PRINT_OFF;
	manager->set_trigger_layer(id, -1);
	manager->set_trigger_mask(id, GdInt(UINT32_MAX) + 1);
	ERR_PRINT_ON;
	CHECK(manager->get_trigger_layer(id) == 8);
	CHECK(manager->get_trigger_mask(id) == 3);
	for (bool enabled : { true, false }) {
		manager->set_collision_enabled(id, enabled);
		manager->set_trigger_enabled(id, enabled);
		CHECK(manager->is_collision_enabled(id) == enabled);
		CHECK(manager->is_trigger_enabled(id) == enabled);
	}
}

TEST_CASE("[SceneTree][SPX] Sprite material parameters affect the attached shader") {
	TestSpx::TempDirectory files("spx_material");
	files.write("sprite.gdshader", "shader_type canvas_item; uniform vec4 color : source_color; uniform float amount; uniform vec4 bounds;");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2());
	SpxSprite *sprite = manager->get_sprite(id);
	REQUIRE(sprite != nullptr);
	auto *animated = Object::cast_to<AnimatedSprite2D>(sprite->get_node(NodePath("RenderRoot/Anim2D")));
	REQUIRE(animated != nullptr);
	CHECK(manager->get_material_shader(id) == nullptr);
	const Color tint(0.25, 0.5, 0.75, 0.5);
	manager->set_color(id, tint);
	CHECK(animated->get_self_modulate() == tint);
	CHECK(Color(manager->get_color(id)) == tint);
	const CharString path = files.file("sprite.gdshader").utf8();
	manager->set_material_shader(id, path.get_data());
	Ref<ShaderMaterial> material = animated->get_material();
	REQUIRE(material.is_valid());
	REQUIRE(material->get_shader().is_valid());
	CHECK(TestSpx::take_string(manager->get_material_shader(id)) == files.file("sprite.gdshader"));
	manager->set_material_params(id, "amount", 0.75);
	CHECK(manager->get_material_params(id, "amount") == doctest::Approx(0.75));
	CHECK(double(material->get_shader_parameter("amount")) == doctest::Approx(0.75));
	manager->set_material_params_vec4(id, "bounds", Vector4(1, 2, 3, 4));
	CHECK(Vector4(manager->get_material_params_vec4(id, "bounds")) == Vector4(1, 2, 3, 4));
	CHECK(Vector4(material->get_shader_parameter("bounds")) == Vector4(1, 2, 3, 4));
	manager->set_material_params_vec(id, "bounds", 4, 3, 2, 1);
	CHECK(Vector4(material->get_shader_parameter("bounds")) == Vector4(4, 3, 2, 1));
	manager->set_material_params_color(id, "color", tint);
	CHECK(Color(manager->get_material_params_color(id, "color")) == tint);
	manager->set_color(id, Color(1, 0, 0, 1));
	CHECK(Color(manager->get_color(id)) == Color(1, 0, 0, 1));
	CHECK(Color(material->get_shader_parameter("color")) == Color(1, 0, 0, 1));
}

TEST_CASE("[SceneTree][SPX] Sprite material access follows replacement and clearing") {
	TestSpx::TempDirectory files("spx_material_replacement");
	files.write("sprite.gdshader", "shader_type canvas_item; uniform vec4 color : source_color; uniform float amount; uniform vec4 bounds; uniform vec4 uv_remap;");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2());
	auto *sprite = manager->get_sprite(id);
	auto *animation = sprite->get_anim2d();
	const CharString path = files.file("sprite.gdshader").utf8();
	manager->set_material_shader(id, path.get_data());
	Ref<ShaderMaterial> original = animation->get_material();
	REQUIRE(original.is_valid());
	manager->set_material_params(id, "amount", 0.25);
	manager->set_color(id, Color(1, 0, 0));

	Ref<ShaderMaterial> replacement;
	replacement.instantiate();
	replacement->set_shader(original->get_shader());
	replacement->set_shader_parameter("amount", 0.5);
	replacement->set_shader_parameter("color", Color(0, 1, 0));
	animation->set_material(replacement);
	CHECK(manager->get_material_params(id, "amount") == doctest::Approx(0.5));
	CHECK(Color(manager->get_color(id)) == Color(0, 1, 0));
	CHECK(TestSpx::take_string(manager->get_material_shader(id)) == files.file("sprite.gdshader"));
	manager->set_material_params(id, "amount", 0.75);
	manager->set_material_params_vec4(id, "bounds", Vector4(1, 2, 3, 4));
	manager->set_material_params_color(id, "color", Color(0, 0, 1));
	sprite->set_uv_remap(Vector4(0.1, 0.2, 0.3, 0.4));
	CHECK(double(replacement->get_shader_parameter("amount")) == doctest::Approx(0.75));
	CHECK(Vector4(manager->get_material_params_vec4(id, "bounds")) == Vector4(1, 2, 3, 4));
	CHECK(Color(manager->get_material_params_color(id, "color")) == Color(0, 0, 1));
	CHECK(Vector4(replacement->get_shader_parameter("uv_remap")) == Vector4(0.1, 0.2, 0.3, 0.4));
	CHECK(double(original->get_shader_parameter("amount")) == doctest::Approx(0.25));
	CHECK(Color(original->get_shader_parameter("color")) == Color(1, 0, 0));
	const ObjectID original_id = original->get_instance_id();
	original.unref();
	CHECK(ObjectDB::get_instance(original_id) == nullptr);

	animation->set_material(Ref<Material>());
	const Color tint(0.2, 0.4, 0.6, 0.8);
	manager->set_color(id, tint);
	CHECK(animation->get_self_modulate() == tint);
	CHECK(Color(manager->get_color(id)) == tint);
	CHECK(manager->get_material_shader(id) == nullptr);
	manager->set_material_params(id, "amount", 1);
	CHECK(manager->get_material_params(id, "amount") == 0);
	CHECK(double(replacement->get_shader_parameter("amount")) == doctest::Approx(0.75));
	const ObjectID replacement_id = replacement->get_instance_id();
	replacement.unref();
	CHECK(ObjectDB::get_instance(replacement_id) == nullptr);

	Ref<CanvasItemMaterial> canvas_material;
	canvas_material.instantiate();
	animation->set_material(canvas_material);
	manager->set_color(id, Color(1, 1, 0));
	CHECK(Color(manager->get_color(id)) == Color(1, 1, 0));
	CHECK(animation->get_material() == canvas_material);
	CHECK(manager->get_material_shader(id) == nullptr);
	manager->set_material_shader(id, path.get_data());
	Ref<ShaderMaterial> created = animation->get_material();
	REQUIRE(created.is_valid());
	CHECK(TestSpx::take_string(manager->get_material_shader(id)) == files.file("sprite.gdshader"));
}

TEST_CASE("[SceneTree][SPX] Authored sprite shaders receive current atlas UVs without material setters") {
	TestSpx::EngineScene scene;
	const GdObj id = scene.engine->get_sprite()->create_bare_sprite(Vector2());
	auto *sprite = scene.engine->get_sprite()->get_sprite(id);
	auto *animation = sprite->get_anim2d();
	Ref<PlaceholderTexture2D> texture;
	texture.instantiate();
	texture->set_size(Vector2(100, 80));
	Ref<AtlasTexture> atlas;
	atlas.instantiate();
	atlas->set_atlas(texture);
	atlas->set_region(Rect2(25, 20, 50, 40));
	Ref<SpriteFrames> frames;
	frames.instantiate();
	frames->add_frame("default", atlas);
	frames->add_frame("default", texture);
	animation->set_sprite_frames(frames);
	Ref<Shader> shader;
	shader.instantiate();
	shader->set_code("shader_type canvas_item; uniform vec4 atlas_uv_rect2; uniform bool atlas_frame_enabled;");
	Ref<ShaderMaterial> material;
	material.instantiate();
	material->set_shader(shader);
	animation->set_material(material);

	sprite->on_start();
	CHECK(animation->get_material() == material);
	CHECK(Vector4(material->get_shader_parameter("atlas_uv_rect2")) == Vector4(0.25, 0.25, 0.5, 0.5));
	CHECK(bool(material->get_shader_parameter("atlas_frame_enabled")));
	sprite->set_anim_frame(1);
	CHECK(Vector4(material->get_shader_parameter("atlas_uv_rect2")) == Vector4(0, 0, 1, 1));
	CHECK_FALSE(bool(material->get_shader_parameter("atlas_frame_enabled")));
	Ref<ShaderMaterial> replacement;
	replacement.instantiate();
	replacement->set_shader(shader);
	animation->set_material(replacement);
	sprite->set_anim_frame(0);
	CHECK(Vector4(replacement->get_shader_parameter("atlas_uv_rect2")) == Vector4(0.25, 0.25, 0.5, 0.5));
	CHECK(bool(replacement->get_shader_parameter("atlas_frame_enabled")));
	CHECK(Vector4(material->get_shader_parameter("atlas_uv_rect2")) == Vector4(0, 0, 1, 1));
	CHECK_FALSE(bool(material->get_shader_parameter("atlas_frame_enabled")));
}

TEST_CASE("[SceneTree][SPX] Installing a sprite shader syncs the current atlas frame") {
	TestSpx::TempDirectory files("spx_atlas_shader_sync");
	files.write("sprite.gdshader", "shader_type canvas_item; uniform vec4 atlas_uv_rect2; uniform bool atlas_frame_enabled;");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2());
	auto *sprite = manager->get_sprite(id);
	auto *animation = sprite->get_anim2d();
	Ref<PlaceholderTexture2D> texture;
	texture.instantiate();
	texture->set_size(Vector2(100, 80));
	Ref<AtlasTexture> atlas;
	atlas.instantiate();
	atlas->set_atlas(texture);
	atlas->set_region(Rect2(25, 20, 50, 40));
	Ref<SpriteFrames> frames;
	frames.instantiate();
	frames->add_frame("default", atlas);
	animation->set_sprite_frames(frames);
	CHECK(animation->get_material().is_null());

	const CharString shader_path = files.file("sprite.gdshader").utf8();
	manager->set_material_shader(id, shader_path.get_data());
	Ref<ShaderMaterial> material = animation->get_material();
	REQUIRE(material.is_valid());
	CHECK(Vector4(material->get_shader_parameter("atlas_uv_rect2")) == Vector4(0.25, 0.25, 0.5, 0.5));
	CHECK(bool(material->get_shader_parameter("atlas_frame_enabled")));
}

TEST_CASE("[SceneTree][SPX] Packed scenes isolate authored shader materials per sprite") {
	bool retry_start = false;
	SUBCASE("Complete authored components") {}
	SUBCASE("Retry after restoring a missing component") {
		retry_start = true;
	}
	TestSpx::TempDirectory files("spx_scene_material");
	String source = R"([gd_scene load_steps=6 format=3]
[sub_resource type="PlaceholderTexture2D" id="Texture"]
size = Vector2(100, 80)
[sub_resource type="AtlasTexture" id="Atlas"]
atlas = SubResource("Texture")
region = Rect2(25, 20, 50, 40)
[sub_resource type="SpriteFrames" id="Frames"]
animations = [{"frames": [{"duration": 1.0, "texture": SubResource("Atlas")}, {"duration": 1.0, "texture": SubResource("Texture")}], "loop": true, "name": &"default", "speed": 5.0}]
[sub_resource type="Shader" id="Shader"]
code = "shader_type canvas_item; uniform vec4 atlas_uv_rect2; uniform float amount; uniform sampler2D detail;"
[sub_resource type="ShaderMaterial" id="Material"]
shader = SubResource("Shader")
shader_parameter/amount = 0.25
shader_parameter/atlas_uv_rect2 = Vector4(0, 0, 0, 0)
shader_parameter/detail = SubResource("Texture")
[node name="Pair" type="Node2D"]
)";
	for (int i = 0; i < 2; ++i) {
		const String name = i == 0 ? "First" : "Second";
		source += "[node name=\"" + name + "\" type=\"SpxSprite\" parent=\".\"]\n";
		source += "[node name=\"RenderRoot\" type=\"Node2D\" parent=\"" + name + "\"]\n";
		source += "[node name=\"Anim2D\" type=\"AnimatedSprite2D\" parent=\"" + name + "/RenderRoot\"]\n";
		source += "material = SubResource(\"Material\")\nsprite_frames = SubResource(\"Frames\")\nframe = " + itos(i) + "\n";
		source += "[node name=\"Collider2D\" type=\"CollisionShape2D\" parent=\"" + name + "\"]\n";
		source += "[node name=\"Area2D\" type=\"Area2D\" parent=\"" + name + "\"]\n";
		source += "[node name=\"Trigger2D\" type=\"CollisionShape2D\" parent=\"" + name + "/Area2D\"]\n";
	}
	files.write("pair.tscn", source);
	TestSpx::EngineScene scene;
	Ref<PackedScene> packed = ResourceLoader::load(files.file("pair.tscn"));
	REQUIRE(packed.is_valid());
	SpxSprite *sprites[4];
	Ref<ShaderMaterial> materials[4];
	Ref<ShaderMaterial> authored;
	for (int instance = 0; instance < 2; ++instance) {
		Node *root = packed->instantiate();
		REQUIRE(root != nullptr);
		scene.root->add_child(root);
		for (int child = 0; child < 2; ++child) {
			const int index = instance * 2 + child;
			auto *sprite = Object::cast_to<SpxSprite>(root->get_node(NodePath(child == 0 ? "First" : "Second")));
			REQUIRE(sprite != nullptr);
			auto *animation = Object::cast_to<AnimatedSprite2D>(sprite->get_node(NodePath("RenderRoot/Anim2D")));
			REQUIRE(animation != nullptr);
			Ref<ShaderMaterial> original = animation->get_material();
			REQUIRE(original.is_valid());
			CHECK_FALSE(original->is_local_to_scene());
			if (authored.is_null()) {
				authored = original;
			}
			CHECK(original == authored);
			Ref<Material> first_material;
			if (retry_start) {
				Node *area = sprite->get_node(NodePath("Area2D"));
				sprite->remove_child(area);
				ERR_PRINT_OFF;
				sprite->on_start();
				ERR_PRINT_ON;
				first_material = animation->get_material();
				CHECK(first_material != authored);
				sprite->add_child(area);
			}
			sprite->on_start();
			if (retry_start) {
				CHECK(animation->get_material() == first_material);
			}
			sprites[index] = sprite;
			materials[index] = animation->get_material();
			REQUIRE(materials[index].is_valid());
			CHECK(materials[index] != authored);
			CHECK(materials[index]->get_shader() == authored->get_shader());
			CHECK(materials[index]->get_shader_parameter("detail") == authored->get_shader_parameter("detail"));
			CHECK(double(sprite->get_material_params("amount")) == doctest::Approx(0.25));
		}
	}
	const Vector4 atlas_uv(0.25, 0.25, 0.5, 0.5), full_uv(0, 0, 1, 1);
	for (int i = 0; i < 4; ++i) {
		CHECK(Vector4(materials[i]->get_shader_parameter("atlas_uv_rect2")) == (i % 2 == 0 ? atlas_uv : full_uv));
		for (int j = 0; j < i; ++j) {
			CHECK(materials[i] != materials[j]);
		}
	}
	CHECK(Vector4(authored->get_shader_parameter("atlas_uv_rect2")) == Vector4());
	sprites[0]->set_anim_frame(1);
	sprites[1]->set_anim_frame(0);
	sprites[0]->set_material_params("amount", 0.75);
	CHECK(Vector4(materials[0]->get_shader_parameter("atlas_uv_rect2")) == full_uv);
	CHECK(Vector4(materials[1]->get_shader_parameter("atlas_uv_rect2")) == atlas_uv);
	CHECK(Vector4(materials[2]->get_shader_parameter("atlas_uv_rect2")) == atlas_uv);
	CHECK(Vector4(materials[3]->get_shader_parameter("atlas_uv_rect2")) == full_uv);
	CHECK(double(materials[0]->get_shader_parameter("amount")) == doctest::Approx(0.75));
	CHECK(double(materials[2]->get_shader_parameter("amount")) == doctest::Approx(0.25));

	// Explicit sharing after startup, including a repeated start, stays intentional.
	sprites[0]->get_anim2d()->set_material(materials[2]);
	sprites[0]->on_start();
	CHECK(sprites[0]->get_anim2d()->get_material() == materials[2]);
	CHECK(Vector4(materials[2]->get_shader_parameter("atlas_uv_rect2")) == full_uv);
	materials[2]->set_shader_parameter("amount", 0.5);
	CHECK(double(sprites[0]->get_material_params("amount")) == doctest::Approx(0.5));
	CHECK(double(sprites[2]->get_material_params("amount")) == doctest::Approx(0.5));
}

TEST_CASE("[SceneTree][SPX] Native sprite clones isolate shader parameters and atlas UVs") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2());
	auto *sprite = manager->get_sprite(id);
	Ref<PlaceholderTexture2D> texture;
	texture.instantiate();
	texture->set_size(Vector2(100, 80));
	Ref<AtlasTexture> atlas;
	atlas.instantiate();
	atlas->set_atlas(texture);
	atlas->set_region(Rect2(25, 20, 50, 40));
	Ref<SpriteFrames> frames;
	frames.instantiate();
	frames->add_frame("default", atlas);
	frames->add_frame("default", texture);
	sprite->get_anim2d()->set_sprite_frames(frames);
	Ref<Shader> shader;
	shader.instantiate();
	shader->set_code("shader_type canvas_item; uniform vec4 atlas_uv_rect2; uniform float amount; uniform sampler2D detail;");
	Ref<ShaderMaterial> material;
	material.instantiate();
	material->set_shader(shader);
	material->set_shader_parameter("amount", 0.25);
	material->set_shader_parameter("detail", texture);
	sprite->get_anim2d()->set_material(material);
	sprite->set_anim_frame(0);
	const Vector4 atlas_uv(0.25, 0.25, 0.5, 0.5);
	CHECK(Vector4(material->get_shader_parameter("atlas_uv_rect2")) == atlas_uv);

	const GdObj clone_id = manager->clone_sprite(id);
	REQUIRE(clone_id != NULL_OBJECT_ID);
	auto *clone = manager->get_sprite(clone_id);
	REQUIRE(clone);
	Ref<ShaderMaterial> cloned_material = clone->get_anim2d()->get_material();
	REQUIRE(cloned_material.is_valid());
	CHECK(cloned_material != material);
	CHECK(material->get_shader_parameter("atlas_uv_rect2").get_type() == Variant::VECTOR4);
	CHECK(Vector4(material->get_shader_parameter("atlas_uv_rect2")) == atlas_uv);
	CHECK(sprite->get_anim2d()->get_material() == material);
	CHECK(cloned_material->get_shader() == shader);
	CHECK(Ref<Texture2D>(cloned_material->get_shader_parameter("detail")) == texture);
	CHECK(double(cloned_material->get_shader_parameter("amount")) == doctest::Approx(0.25));
	CHECK(Vector4(cloned_material->get_shader_parameter("atlas_uv_rect2")) == atlas_uv);
	clone->set_anim_frame(1);
	clone->set_material_params("amount", 0.75);
	CHECK(Vector4(cloned_material->get_shader_parameter("atlas_uv_rect2")) == Vector4(0, 0, 1, 1));
	CHECK(double(cloned_material->get_shader_parameter("amount")) == doctest::Approx(0.75));
	CHECK(Vector4(material->get_shader_parameter("atlas_uv_rect2")) == atlas_uv);
	CHECK(double(material->get_shader_parameter("amount")) == doctest::Approx(0.25));

	// A caller can still explicitly share a material after cloning.
	clone->get_anim2d()->set_material(material);
	clone->set_material_params("amount", 0.5);
	CHECK(double(material->get_shader_parameter("amount")) == doctest::Approx(0.5));
}

TEST_CASE("[SceneTree][SPX] Native sprite clones tolerate incomplete authored visual components") {
	TestSpx::TempDirectory files("spx_clone_components");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	files.write("incomplete.tscn", "[gd_scene format=3]\n[node name=\"Incomplete\" type=\"SpxSprite\"]\n");
	const CharString path = files.file("incomplete.tscn").utf8();
	ERR_PRINT_OFF;
	const GdObj id = manager->create_sprite(path.get_data(), Vector2(3, 4));
	ERR_PRINT_ON;
	REQUIRE(id != NULL_OBJECT_ID);
	ERR_PRINT_OFF;
	const GdObj clone_id = manager->clone_sprite(id);
	ERR_PRINT_ON;
	REQUIRE(clone_id != NULL_OBJECT_ID);
	auto *clone = manager->get_sprite(clone_id);
	REQUIRE(clone);
	CHECK(clone->get_anim2d() == nullptr);
	CHECK(manager->get_sprite(id)->get_anim2d() == nullptr);
	CHECK(Vector2(manager->get_position(clone_id)) == Vector2(3, 4));
	Rect2 bounds;
	CHECK_FALSE(clone->get_sort_bounds(bounds));
	CHECK(clone->get_material_shader() == nullptr);
}

TEST_CASE("[SceneTree][SPX] Authored frame signals before sprite startup preserve the selected frame") {
	ScriptLanguageFixture language;
	TestSpx::TempDirectory files("spx_authored_frame_signal");
	files.write("animation.gd", "extends AnimatedSprite2D\nfunc _ready():\n\tframe = 1\n");
	files.write("sprite.tscn", R"([gd_scene load_steps=4 format=3]
[ext_resource type="Script" path="animation.gd" id="1"]
[sub_resource type="PlaceholderTexture2D" id="Texture"]
size = Vector2(8, 6)
[sub_resource type="SpriteFrames" id="Frames"]
animations = [{"frames": [{"duration": 1.0, "texture": SubResource("Texture")}, {"duration": 1.0, "texture": SubResource("Texture")}], "loop": true, "name": &"default", "speed": 5.0}]
[node name="Authored" type="SpxSprite"]
[node name="RenderRoot" type="Node2D" parent="."]
[node name="Anim2D" type="AnimatedSprite2D" parent="RenderRoot"]
sprite_frames = SubResource("Frames")
script = ExtResource("1")
[node name="Collider2D" type="CollisionShape2D" parent="."]
[node name="Area2D" type="Area2D" parent="."]
[node name="Trigger2D" type="CollisionShape2D" parent="Area2D"]
[connection signal="frame_changed" from="RenderRoot/Anim2D" to="." method="on_sprite_frame_changed"]
)");
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	static int early_frame_changes;
	early_frame_changes = 0;
	scene.engine->get_callbacks()->func_on_sprite_frame_changed = [](GdObj id) {
		++early_frame_changes;
		// Authored _ready runs before the manager publishes the sprite.
		CHECK(SpxEngine::get_singleton()->get_sprite()->get_sprite(id) == nullptr);
	};
	const CharString path = files.file("sprite.tscn").utf8();
	const GdObj id = scene.engine->get_sprite()->create_sprite(path.get_data(), Vector2());
	REQUIRE(id != NULL_OBJECT_ID);
	auto *sprite = scene.engine->get_sprite()->get_sprite(id);
	REQUIRE(sprite->get_anim2d()->get_script_instance() != nullptr);
	CHECK(early_frame_changes == 1);
	CHECK(sprite->get_anim_frame() == 1);
	CHECK(sprite->get_texture() != nullptr);
	scene.engine->get_callbacks()->func_on_sprite_frame_changed = [](GdObj) {};
}

TEST_CASE("[SceneTree][SPX] Sprite animation controls update playback and frame transforms") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	GdObj id = manager->create_bare_sprite(Vector2());
	auto *sprite = manager->get_sprite(id);
	auto *animated = sprite->get_anim2d();
	Ref<SpriteFrames> frames;
	frames.instantiate();
	Ref<PlaceholderTexture2D> texture;
	texture.instantiate();
	texture->set_size(Vector2(16, 8));
	for (const char *name : { "walk", "jump" }) {
		frames->add_animation(name);
		frames->set_animation_speed(name, 12);
		frames->add_frame(name, texture);
		frames->add_frame(name, texture);
	}
	animated->set_sprite_frames(frames);
	sprite->on_start();
	manager->play_anim(id, "walk", 2, false, false);
	CHECK(manager->is_playing_anim(id));
	CHECK(TestSpx::take_string(manager->get_anim(id)) == "walk");
	CHECK(TestSpx::take_string(manager->get_current_anim_name(id)) == "walk");
	CHECK_FALSE(animated->get_sprite_frames()->get_animation_loop("walk"));
	manager->set_anim_frame(id, 1);
	CHECK(manager->get_anim_frame(id) == 1);
	CHECK(animated->get_frame() == 1);
	manager->set_anim_speed_scale(id, 0.5);
	CHECK(manager->get_anim_speed_scale(id) == 0.5);
	CHECK(manager->get_anim_playing_speed(id) == 1);
	manager->pause_anim(id);
	CHECK_FALSE(manager->is_playing_anim(id));
	CHECK(manager->get_anim_frame(id) == 1);
	manager->play_backwards_anim(id, "jump");
	CHECK(manager->is_playing_anim(id));
	CHECK(manager->get_anim_playing_speed(id) == -0.5);
	manager->set_anim(id, "walk");
	CHECK(TestSpx::take_string(manager->get_anim(id)) == "walk");
	CHECK(manager->get_anim_playing_speed(id) == -0.5);
	manager->stop_anim(id);
	CHECK_FALSE(manager->is_playing_anim(id));
	CHECK(manager->get_anim_frame(id) == 0);
	for (bool flag : { false, true }) {
		manager->set_anim_centered(id, flag);
		manager->set_anim_flip_h(id, flag);
		manager->set_anim_flip_v(id, flag);
		CHECK(manager->is_anim_centered(id) == flag);
		CHECK(manager->is_anim_flipped_h(id) == flag);
		CHECK(manager->is_anim_flipped_v(id) == flag);
		CHECK(animated->is_centered() == flag);
		CHECK(animated->is_flipped_h() == flag);
		CHECK(animated->is_flipped_v() == flag);
	}
	manager->set_anim_offset(id, Vector2(3, 5));
	CHECK(Vector2(manager->get_anim_offset(id)) == Vector2(3, 5));
	CHECK(animated->get_offset() == Vector2(3, -5));
	const auto old_frames = animated->get_sprite_frames();
	const StringName old_animation = animated->get_animation();
	ERR_PRINT_OFF;
	manager->set_anim(id, "missing");
	ERR_PRINT_ON;
	CHECK(animated->get_sprite_frames() == old_frames);
	CHECK(animated->get_animation() == old_animation);
}

TEST_CASE("[SceneTree][SPX] Incomplete sprite components keep visual and collision operations inert") {
	TestSpx::TempDirectory files("spx_incomplete_sprite");
	files.write("sprite.gdshader", "shader_type canvas_item;");
	TestSpx::EngineScene scene;
	SpxSprite *sprite = memnew(SpxSprite);
	scene.root->add_child(sprite);
	ERR_PRINT_OFF;
	sprite->on_start();
	ERR_PRINT_ON;
	CHECK(sprite->get_anim2d() == nullptr);
	CHECK(sprite->get_texture() == nullptr);
	CHECK(sprite->get_rect() == Rect2(0, 0, 1, 1));
	CHECK(sprite->get_material_shader() == nullptr);
	const auto shader = files.file("sprite.gdshader").utf8();
	sprite->set_material_shader(shader.get_data());
	sprite->set_color(Color(1, 0, 0));
	CHECK(Color(sprite->get_color()) == Color(GdColor()));
	sprite->set_material_params("amount", 1);
	sprite->set_material_params_vec4("bounds", Vector4(1, 2, 3, 4));
	sprite->set_material_params_color("color", Color(1, 0, 0));
	sprite->set_uv_remap(Vector4(1, 1, 0, 0));
	CHECK(sprite->get_material_params("amount") == 0);
	CHECK(Vector4(sprite->get_material_params_vec4("bounds")) == Vector4());
	CHECK(Color(sprite->get_material_params_color("color")) == Color(GdColor()));
	sprite->set_render_scale(Vector2(2, 3));
	sprite->set_render_offset(Vector2(4, 5));
	sprite->set_render_offset(Vector2(4, 5));
	sprite->set_dynamic_frame_offset_enabled(true);
	CHECK(sprite->is_dynamic_frame_offset_enabled());
	CHECK(Vector2(sprite->get_render_scale()) == Vector2(2, 3));
	sprite->set_collider_rect(Vector2(), Vector2(8, 8));
	sprite->set_trigger_circle(Vector2(), 4);
	CHECK_FALSE(sprite->check_collision(nullptr, false, false));
	CHECK_FALSE(sprite->check_collision(sprite, false, false));
	CHECK_FALSE(sprite->check_collision_with_point(Vector2(), true));
	CHECK(sprite->get_collider(false) == nullptr);
	CHECK(sprite->get_collider(true) == nullptr);
	ERR_PRINT_OFF;
	sprite->play_anim("missing", 1, true, false);
	sprite->play_backwards_anim("missing");
	sprite->pause_anim();
	sprite->stop_anim();
	sprite->set_anim("missing");
	sprite->set_anim_frame(2);
	sprite->set_anim_speed_scale(2);
	sprite->set_anim_centered(true);
	sprite->set_anim_flip_h(true);
	sprite->set_anim_flip_v(true);
	CHECK_FALSE(sprite->is_playing_anim());
	CHECK(sprite->get_anim() == nullptr);
	CHECK(sprite->get_anim_frame() == 0);
	CHECK(sprite->get_anim_speed_scale() == 1);
	CHECK(sprite->get_anim_playing_speed() == 0);
	CHECK_FALSE(sprite->is_anim_centered());
	CHECK_FALSE(sprite->is_anim_flipped_h());
	CHECK_FALSE(sprite->is_anim_flipped_v());
	CHECK(Vector2(sprite->get_anim_offset()) == Vector2());
	sprite->set_texture("missing.png");
	sprite->set_texture_atlas("missing.png", Rect2(0, 0, 1, 1));
	sprite->set_trigger_layer(3);
	sprite->set_trigger_mask(3);
	CHECK(sprite->get_trigger_layer() == 0);
	CHECK(sprite->get_trigger_mask() == 0);
	ERR_PRINT_ON;
	CHECK(sprite->get_anim2d() == nullptr);
	CHECK(sprite->get_texture() == nullptr);
	CHECK(sprite->get_trigger() == nullptr);

	// Invalid authored scenes can acquire their missing components later.
	// Repeating startup must neither discard existing children nor bind twice.
	auto *collider = memnew(CollisionShape2D);
	collider->set_name("Collider2D");
	sprite->add_child(collider);
	ERR_PRINT_OFF;
	sprite->on_start();
	ERR_PRINT_ON;
	CHECK(sprite->get_collider(false) == collider);
	CHECK(sprite->get_anim2d() == nullptr);
	auto *animation = memnew(AnimatedSprite2D);
	sprite->add_child(animation);
	ERR_PRINT_OFF;
	sprite->on_start();
	ERR_PRINT_ON;
	CHECK(sprite->get_anim2d() == animation);
	CHECK(sprite->get_trigger() == nullptr);
	auto *area = memnew(Area2D);
	area->set_name("Area2D");
	sprite->add_child(area);
	ERR_PRINT_OFF;
	sprite->on_start();
	ERR_PRINT_ON;
	CHECK(sprite->get_trigger() == nullptr);
	auto *trigger = memnew(CollisionShape2D);
	trigger->set_name("Trigger2D");
	area->add_child(trigger);
	sprite->on_start();
	sprite->on_start();
	CHECK(sprite->get_trigger() == trigger);
	CHECK(animation->get_parent() == sprite->get_node(NodePath("RenderRoot")));
	List<Object::Connection> connections;
	area->get_signal_connection_list("area_entered", &connections);
	CHECK(connections.size() == 1);
}

TEST_CASE("[SceneTree][SPX] Sprite materials reject missing shaders without changing visible state") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2());
	auto *sprite = manager->get_sprite(id);
	const Color tint(0.2, 0.4, 0.6, 0.8);
	manager->set_color(id, tint);
	manager->set_material_params(id, "amount", 1);
	manager->set_material_params_color(id, "color", Color(1, 0, 0));
	manager->set_material_params_vec4(id, "bounds", Vector4(1, 2, 3, 4));
	sprite->set_uv_remap(Vector4(1, 1, 0, 0));
	CHECK(manager->get_material_params(id, "amount") == 0);
	CHECK(Vector4(manager->get_material_params_vec4(id, "bounds")) == Vector4());
	CHECK(Color(manager->get_material_params_color(id, "color")) == Color(GdColor()));
	ERR_PRINT_OFF;
	manager->set_material_shader(id, "res://missing_spx_shader.gdshader");
	ERR_PRINT_ON;
	CHECK(sprite->get_anim2d()->get_material().is_null());
	CHECK(Color(manager->get_color(id)).is_equal_approx(tint));
	CHECK(manager->get_material_shader(id) == nullptr);

	Ref<ShaderMaterial> empty_material;
	empty_material.instantiate();
	sprite->get_anim2d()->set_material(empty_material);
	const Color fallback(0.8, 0.6, 0.4, 0.2);
	manager->set_color(id, fallback);
	CHECK(Color(manager->get_color(id)).is_equal_approx(fallback));
	CHECK(sprite->get_anim2d()->get_self_modulate().is_equal_approx(fallback));
	CHECK(manager->get_material_shader(id) == nullptr);
}

TEST_CASE("[SceneTree][SPX] Point collision falls back to trigger geometry without readable pixels") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2(20, 30));
	const GdObj other = manager->create_bare_sprite(Vector2(20, 30));
	manager->set_trigger_rect(id, Vector2(5, 7), Vector2(10, 10));
	manager->set_collider_circle(id, Vector2(), 1);
	manager->get_sprite(id)->get_anim2d()->set_sprite_frames(Ref<SpriteFrames>());
	CHECK(manager->check_collision_with_point(id, Vector2(25, 37), true));
	CHECK_FALSE(manager->check_collision_with_point(id, Vector2(100, 100), true));
	manager->set_visible(id, false);
	CHECK_FALSE(manager->check_collision_with_point(id, Vector2(25, 37), true));
	CHECK(manager->check_collision_with_point(id, Vector2(25, 37), false));
	manager->set_visible(id, true);
	Ref<Image> readable_image = Image::create_empty(8, 8, false, Image::FORMAT_RGBA8);
	readable_image->fill(Color(1, 0, 0, 1));
	Ref<SpriteFrames> readable_frames;
	readable_frames.instantiate();
	readable_frames->add_frame("default", SpxImageTexture::create_from_image(readable_image));
	manager->get_sprite(id)->get_anim2d()->set_sprite_frames(readable_frames);
	CHECK(manager->check_collision_with_point(id, Vector2(20, 30), false));
	CHECK_FALSE(manager->check_collision_with_point(id, Vector2(100, 100), false));
	Ref<Image> transparent_image = Image::create_empty(8, 8, false, Image::FORMAT_RGBA8);
	transparent_image->fill(Color(1, 0, 0, 0));
	Ref<SpriteFrames> transparent_frames;
	transparent_frames.instantiate();
	transparent_frames->add_frame("default", SpxImageTexture::create_from_image(transparent_image));
	manager->get_sprite(id)->get_anim2d()->set_sprite_frames(transparent_frames);
	CHECK_FALSE(manager->check_collision_with_point(id, Vector2(20, 30), false));
	Ref<PlaceholderTexture2D> placeholder;
	placeholder.instantiate();
	placeholder->set_size(Vector2(8, 8));
	Ref<SpriteFrames> unreadable_frames;
	unreadable_frames.instantiate();
	unreadable_frames->add_frame("default", placeholder);
	manager->get_sprite(id)->get_anim2d()->set_sprite_frames(unreadable_frames);
	CHECK(manager->check_collision_with_point(id, Vector2(25, 37), false));
	manager->get_sprite(id)->get_trigger()->set_shape(Ref<Shape2D>());
	CHECK_FALSE(manager->check_collision_with_point(id, Vector2(25, 37), false));
	CHECK_FALSE(manager->check_collision(id, other, true, true));
	CHECK_FALSE(manager->check_collision_by_alpha(id, 0.5));
	CHECK_FALSE(manager->check_collision_by_color(id, Color(1, 0, 0), 0.1, 0.5));
	ERR_PRINT_OFF;
	CHECK_FALSE(manager->is_anim_flipped_h(0));
	GdArrayInfo wrong_points{ 6, GD_ARRAY_TYPE_INT64, nullptr };
	manager->set_collider_polygon(id, Vector2(), &wrong_points);
	ERR_PRINT_ON;
	CHECK(Ref<CircleShape2D>(manager->get_sprite(id)->get_collider(false)->get_shape()).is_valid());
}

TEST_CASE("[SceneTree][SPX] Sprite force and impulse APIs convert SPX vectors before integration") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2());
	manager->set_physics_mode(id, SpxSprite::DYNAMIC);
	manager->set_use_gravity(id, false);
	manager->set_drag(id, 0);
	manager->set_friction(id, 0);
	manager->set_mass(id, 2);
	manager->add_force(id, Vector2(10, 20));
	manager->add_impulse(id, Vector2(6, 8));
	SceneTree::get_singleton()->physics_process(0.1);
	CHECK(Vector2(manager->get_velocity(id)).is_equal_approx(Vector2(4, 6)));
	CHECK(manager->get_sprite(id)->get_velocity().is_equal_approx(Vector2(4, -6)));
	SceneTree::get_singleton()->physics_process(0.1);
	CHECK(Vector2(manager->get_velocity(id)).is_equal_approx(Vector2(5, 8)));
	manager->set_velocity(id, Vector2());
	const Vector2 position = manager->get_position(id);
	manager->move_and_slide(id);
	CHECK(Vector2(manager->get_position(id)) == position);
	ERR_PRINT_OFF;
	CHECK(Vector2(manager->get_floor_normal(id)) == Vector2());
	CHECK(Vector2(manager->get_wall_normal(id)) == Vector2());
	ERR_PRINT_ON;
}

#ifdef THREADS_ENABLED
TEST_CASE("[SceneTree][SPX] Sprite getters and mutations reject worker access") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2(3, 4));
	manager->set_anim_flip_h(id, true);
	struct Request {
		SpxSpriteMgr *manager;
		GdObj id;
		Vector2 position;
		bool flipped = true;
		bool retrieved = true;
		float positions[2] = { 11, 12 };
	} request{ manager, id, Vector2(9, 9) };
	Thread worker;
	ERR_PRINT_OFF;
	const auto thread = worker.start([](void *p_data) {
		auto &data = *static_cast<Request *>(p_data);
		data.manager->set_position(data.id, Vector2(8, 9));
		data.position = data.manager->get_position(data.id);
		data.flipped = data.manager->is_anim_flipped_h(data.id);
		const float transforms[] = { 1, 0, float(data.id), 100, 200, 0, 1, 1, 0, 0, 1 };
		const float visuals[] = { 1, float(data.id), 2, 3, 0, 0, 0, 0, 0, 0 };
		float physics[] = { 1, 1, 0, 0, 100, 200, 0 };
		const uint32_t low = uint32_t(data.id), high = uint32_t(uint64_t(data.id) >> 32);
		memcpy(&physics[2], &low, sizeof(low));
		memcpy(&physics[3], &high, sizeof(high));
		data.manager->batch_update_transforms(transforms, 11);
		data.manager->batch_update_visuals(visuals, 10);
		data.manager->batch_update_physics(physics, 7);
		data.retrieved = data.manager->batch_retrieve_positions(&data.id, 1, data.positions, 2);
	}, &request);
	if (worker.is_started()) {
		worker.wait_to_finish();
	}
	ERR_PRINT_ON;
	REQUIRE(thread != Thread::UNASSIGNED_ID);
	CHECK(request.position == Vector2());
	CHECK_FALSE(request.flipped);
	CHECK_FALSE(request.retrieved);
	CHECK(request.positions[0] == 11);
	CHECK(request.positions[1] == 12);
	CHECK(Vector2(manager->get_position(id)) == Vector2(3, 4));
	CHECK(Vector2(manager->get_render_scale(id)) == Vector2(1, 1));
	CHECK(Vector2(manager->get_velocity(id)) == Vector2());
	CHECK(manager->is_anim_flipped_h(id));
}
#endif

TEST_CASE("[SceneTree][SPX] Sprite signals stay silent while the runtime is inactive") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2());
	auto *sprite = manager->get_sprite(id);
	static int calls;
	calls = 0;
	auto count = [](GdObj) { ++calls; };
	auto *callbacks = scene.engine->get_callbacks();
	callbacks->func_on_sprite_animation_looped = count;
	callbacks->func_on_sprite_animation_finished = count;
	callbacks->func_on_sprite_screen_entered = count;
	callbacks->func_on_sprite_screen_exited = count;
	callbacks->func_on_trigger_enter = [](GdObj, GdObj) { ++calls; };
	callbacks->func_on_trigger_exit = [](GdObj, GdObj) { ++calls; };
	sprite->get_anim2d()->emit_signal("animation_looped");
	sprite->get_anim2d()->emit_signal("animation_finished");
	Node *notifier = sprite->get_node(NodePath("RenderRoot/VisibleNotifier2D"));
	notifier->emit_signal("screen_entered");
	notifier->emit_signal("screen_exited");
	sprite->get_area2d()->emit_signal("area_entered", sprite->get_area2d());
	sprite->get_area2d()->emit_signal("area_exited", sprite->get_area2d());
	CHECK(calls == 0);
}

TEST_CASE("[SceneTree][SPX] Sprite texture bounds and frame offsets follow authored visuals") {
	TestSpx::TempDirectory files("spx_frame_bounds");
	files.write("sprite.gdshader", "shader_type canvas_item; uniform vec4 atlas_uv_rect2;");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const GdObj id = manager->create_bare_sprite(Vector2(10.25, -20.25));
	auto *sprite = manager->get_sprite(id);
	auto *animation = sprite->get_anim2d();
	Ref<SpriteFrames> frames;
	frames.instantiate();
	frames->add_frame("default", Ref<Texture2D>());
	animation->set_sprite_frames(frames);
	CHECK(sprite->get_texture() == nullptr);
	CHECK(sprite->get_rect() == Rect2(0, 0, 1, 1));
	Rect2 bounds;
	CHECK_FALSE(sprite->get_sort_bounds(bounds));
	Ref<PlaceholderTexture2D> texture;
	texture.instantiate();
	texture->set_size(Vector2(8, 6));
	frames->set_frame("default", 0, texture);
	CHECK(sprite->get_rect() == Rect2(6.25, 17.25, 8, 6));
	REQUIRE(sprite->get_sort_bounds(bounds));
	CHECK(bounds == Rect2(6.25, 17.25, 8, 6));
	animation->set_scale(Vector2(2, 3));
	REQUIRE(sprite->get_sort_bounds(bounds));
	CHECK(bounds == Rect2(2.25, 11.25, 16, 18));
	animation->set_scale(Vector2(1, 1));
	auto *extra_visual = memnew(Sprite2D);
	animation->add_child(extra_visual, false, Node::INTERNAL_MODE_BACK);
	CHECK_FALSE(sprite->get_sort_bounds(bounds));
	memdelete(extra_visual);

	auto *viewport = sprite->get_viewport();
	const bool snap = viewport->is_snap_2d_transforms_to_pixel_enabled();
	viewport->set_snap_2d_transforms_to_pixel(true);
	CHECK(sprite->get_rect() == Rect2(6, 17, 8, 6));
	animation->set_offset(Vector2(0.2, 0.3));
	REQUIRE(sprite->get_sort_bounds(bounds));
	CHECK(bounds == Rect2(6.25, 17.25, 8, 6));
	animation->set_offset(Vector2());
	viewport->set_snap_2d_transforms_to_pixel(snap);
	Ref<ImageTexture> empty;
	empty.instantiate();
	frames->set_frame("default", 0, empty);
	CHECK(sprite->get_rect() == Rect2(10.25, 20.25, 1, 1));
	frames->set_frame("default", 0, texture);
	sprite->set_render_offset(Vector2(2, 3));
	sprite->set_anim_offset(Vector2(5, 6));
	sprite->set_dynamic_frame_offset_enabled(true);
	CHECK(animation->get_offset() == Vector2(3, 3));
	sprite->set_dynamic_frame_offset_enabled(false);
	CHECK_FALSE(sprite->is_dynamic_frame_offset_enabled());
	CHECK(animation->get_offset() == Vector2(5, 6));
	const auto shader_path = files.file("sprite.gdshader").utf8();
	manager->set_material_shader(id, shader_path.get_data());
	sprite->on_start();
	Ref<ShaderMaterial> material = animation->get_material();
	REQUIRE(material.is_valid());
	CHECK(Vector4(material->get_shader_parameter("atlas_uv_rect2")) == Vector4(0, 0, 1, 1));
}

TEST_CASE("[SceneTree][SPX] Sort bounds conservatively retain scripted and extra visuals") {
	ScriptLanguageFixture language;
	TestSpx::TempDirectory files("spx_scripted_sort_bounds");
	files.write("draw.gd", "extends Node2D\nfunc _draw():\n\tdraw_rect(Rect2(-100, -100, 200, 200), Color.RED)\n");
	Ref<Script> script = ResourceLoader::load(files.file("draw.gd"));
	REQUIRE(script.is_valid());
	REQUIRE(script->is_valid());
	TestSpx::EngineScene scene;
	auto *rendered = memnew(SpxRenderSprite);
	Ref<PlaceholderTexture2D> texture;
	texture.instantiate();
	texture->set_size(Vector2(8, 6));
	rendered->set_texture(texture);
	scene.root->add_child(rendered);
	Rect2 bounds;
	REQUIRE(rendered->get_sort_bounds(bounds));
	CHECK(bounds == Rect2(-4, -3, 8, 6));
	SUBCASE("Script on the sprite can draw outside the texture") {
		rendered->set_script(script);
		REQUIRE(rendered->get_script_instance() != nullptr);
		CHECK_FALSE(rendered->get_sort_bounds(bounds));
		CHECK(rendered->is_sort_visible());
		rendered->hide();
		CHECK_FALSE(rendered->is_sort_visible());
		rendered->show();
		CHECK(rendered->is_sort_visible());
	}
	SUBCASE("Logic children do not expand bounds but scripted descendants can") {
		auto *logic = memnew(Node);
		rendered->add_child(logic);
		auto *custom = memnew(Node2D);
		logic->add_child(custom);
		CHECK(rendered->get_sort_bounds(bounds));
		custom->set_script(script);
		REQUIRE(custom->get_script_instance() != nullptr);
		CHECK_FALSE(rendered->get_sort_bounds(bounds));
	}
	SUBCASE("Hidden visuals do not expand bounds until shown") {
		auto *extra = memnew(Sprite2D);
		extra->set_texture(texture);
		extra->set_position(Vector2(100, 100));
		extra->hide();
		rendered->add_child(extra, false, Node::INTERNAL_MODE_BACK);
		CHECK(rendered->get_sort_bounds(bounds));
		CHECK(bounds == Rect2(-4, -3, 8, 6));
		extra->show();
		CHECK_FALSE(rendered->get_sort_bounds(bounds));
	}
}

TEST_CASE("[SceneTree][SPX] Sortable render and static sprites retain pivots and tree lifetime") {
	TestSpx::EngineScene scene;
	auto *parent = memnew(Node2D);
	parent->set_position(Vector2(10, 20));
	scene.root->add_child(parent);
	auto *rendered = memnew(SpxRenderSprite);
	auto *body = memnew(SpxStaticSprite);
	rendered->set_sort_id(7);
	body->set_sort_id(8);
	rendered->set_pivot(Vector2(2, 3));
	body->set_pivot(Vector2(2, 3));
	CHECK(rendered->get_sort_id_internal() == 7);
	CHECK(body->get_sort_id_internal() == 8);
	CHECK(Vector2(rendered->get_pivot()) == Vector2(2, 3));
	CHECK(Vector2(body->get_pivot()) == Vector2(2, 3));
	for (Node2D *node : { static_cast<Node2D *>(rendered), static_cast<Node2D *>(body) }) {
		auto *sortable = dynamic_cast<ISortableSprite *>(node);
		REQUIRE(sortable != nullptr);
		CHECK_FALSE(sortable->is_node_valid());
		parent->add_child(node);
		node->set_position(Vector2(5, 6));
		CHECK(sortable->is_node_valid());
		CHECK(sortable->is_sort_static());
		CHECK(sortable->get_sort_position() == Vector2(13, 23));
		sortable->set_sort_z_index(-5);
		CHECK(sortable->get_sort_z_index() == -5);
		CHECK(node->get_z_index() == -5);
	}
	Rect2 bounds;
	CHECK_FALSE(rendered->get_sort_bounds(bounds));
	CHECK_FALSE(body->get_sort_bounds(bounds));
	Ref<PlaceholderTexture2D> texture;
	texture.instantiate();
	texture->set_size(Vector2(8, 6));
	rendered->set_texture(texture);
	auto *visual = memnew(Sprite2D);
	body->add_child(memnew(CollisionShape2D));
	body->add_child(visual);
	CHECK_FALSE(body->get_sort_bounds(bounds));
	visual->set_texture(texture);
	CHECK(rendered->get_sort_bounds(bounds));
	CHECK(bounds == Rect2(11, 23, 8, 6));
	CHECK(body->get_sort_bounds(bounds));
	CHECK(bounds == Rect2(11, 23, 8, 6));
	auto *extra_visual = memnew(Sprite2D);
	body->add_child(extra_visual);
	CHECK_FALSE(body->get_sort_bounds(bounds));
	memdelete(extra_visual);
	CHECK(rendered->get_sort_id() == 7);
	CHECK(body->get_sort_id() == 8);
}

struct PixelSensingFixture {
	explicit PixelSensingFixture(TestSpx::EngineScene::Mode p_mode = TestSpx::EngineScene::MANAGERS_ONLY) :
			scene(p_mode) {}

	TestSpx::EngineScene scene;
	SpxSpriteMgr *manager = scene.engine->get_sprite();

	void set_stage_limits(int p_left, int p_right, int p_top, int p_bottom) {
		auto *camera = scene.engine->get_camera();
		camera->set_camera_limit(SIDE_LEFT, p_left);
		camera->set_camera_limit(SIDE_RIGHT, p_right);
		camera->set_camera_limit(SIDE_TOP, p_top);
		camera->set_camera_limit(SIDE_BOTTOM, p_bottom);
	}

	void set_texture(GdObj p_id, const Ref<Texture2D> &p_texture) {
		Ref<SpriteFrames> frames;
		frames.instantiate();
		frames->add_frame("default", p_texture);
		manager->get_sprite(p_id)->get_anim2d()->set_sprite_frames(frames);
	}

	void set_solid(GdObj p_id, const Color &p_color, int p_width = 8, int p_height = 8) {
		Ref<Image> image = Image::create_empty(p_width, p_height, false, Image::FORMAT_RGBA8);
		image->fill(p_color);
		set_texture(p_id, SpxImageTexture::create_from_image(image));
	}
};

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Pixel sensing skips hidden distant and unreadable visuals") {
	const GdObj self = manager->create_bare_sprite(Vector2());
	const GdObj near = manager->create_bare_sprite(Vector2());
	const GdObj far = manager->create_bare_sprite(Vector2(100, 100));
	const GdObj unreadable = manager->create_bare_sprite(Vector2());
	set_solid(self, Color(1, 0, 0));
	set_solid(near, Color(0, 1, 0));
	set_solid(far, Color(1, 0, 0));
	Ref<PlaceholderTexture2D> placeholder;
	placeholder.instantiate();
	placeholder->set_size(Vector2(8, 8));
	set_texture(unreadable, placeholder);
	manager->set_visible(near, false);
	CHECK_FALSE(manager->check_collision_with_sprite(self, near, 0.5, true));
	CHECK_FALSE(manager->check_collision_by_alpha(self, 0.5));
	// The dummy renderer cannot read back the pen viewport used by color sensing.
	ERR_PRINT_OFF;
	CHECK_FALSE(manager->check_collision_by_color(self, Color(1, 0, 0), 0.1, 0.5));
	ERR_PRINT_ON;
	CHECK_FALSE(manager->check_collision_with_sprite(self, far, 0.5, true));
	CHECK_FALSE(manager->check_collision_with_sprite(self, unreadable, 0.5, true));
	manager->set_visible(near, true);
	// A visible first operand must not hide a transparent second operand's
	// alpha test. Restoring the second image must restore both query paths.
	set_solid(near, Color(0, 1, 0, 0));
	CHECK_FALSE(manager->check_collision_with_sprite(self, near, 0.5, true));
	CHECK_FALSE(manager->check_collision_by_alpha(self, 0.5));
	set_solid(near, Color(0, 1, 0));
	CHECK(manager->check_collision_with_sprite(self, near, 0.5, true));
	CHECK(manager->check_collision_by_alpha(self, 0.5));
	ERR_PRINT_OFF;
	CHECK(manager->check_collision_by_color(self, Color(0, 1, 0), 0.1, 0.5));
	ERR_PRINT_ON;
	set_solid(unreadable, Color(0, 0, 1));
	manager->set_z_index(unreadable, 10);
	ERR_PRINT_OFF;
	CHECK(manager->check_collision_by_color(self, Color(0, 0, 1), 0.1, 0.5));
	CHECK_FALSE(manager->check_collision_by_color(self, Color(0, 1, 0), 0.1, 0.5));
	ERR_PRINT_ON;
	// Queued sprites and sprites without a current frame contribute no pixels.
	manager->destroy_sprite(unreadable);
	manager->get_sprite(near)->get_anim2d()->set_sprite_frames(Ref<SpriteFrames>());
	CHECK_FALSE(manager->check_collision_by_alpha(self, 0.5));
	set_solid(near, Color(0, 1, 0));
	// NaN pixels must not pass either operand's alpha threshold.
	Ref<Image> invalid_alpha = Image::create_empty(8, 8, false, Image::FORMAT_RGBAF);
	invalid_alpha->fill(Color(1, 0, 0, NAN));
	set_texture(self, SpxImageTexture::create_from_image(invalid_alpha));
	CHECK_FALSE(manager->check_collision_with_sprite(self, near, 0.5, true));
	CHECK_FALSE(manager->check_collision_with_sprite(near, self, 0.5, true));
	CHECK_FALSE(manager->check_collision_by_alpha(self, 0.5));
	set_solid(self, Color(1, 0, 0, 0));
	CHECK_FALSE(manager->check_collision_with_sprite(self, near, 0.5, true));
	set_texture(self, placeholder);
	CHECK_FALSE(manager->check_collision_with_sprite(self, near, 0.5, true));
	CHECK_FALSE(manager->check_collision_by_alpha(self, 0.5));
	CHECK_FALSE(manager->check_collision_by_color(self, Color(0, 0, 1), 0.1, 0.5));
	manager->get_sprite(self)->get_anim2d()->set_sprite_frames(Ref<SpriteFrames>());
	CHECK_FALSE(manager->check_collision_with_sprite(self, near, 0.5, true));
	CHECK_FALSE(manager->check_collision_by_color(self, Color(0, 0, 1), 0.1, 0.5));
	CHECK_FALSE(manager->check_collision_by_alpha(self, 0.5));
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Stage edge sensing and bounce follow the selected collision mode") {
	auto *physics = scene.engine->get_physics();
	set_stage_limits(-10, 10, -10, 10);
	const GdObj id = manager->create_bare_sprite(Vector2(8, 0));
	manager->set_trigger_rect(id, Vector2(), Vector2(8, 8));
	Ref<Image> image = Image::create_empty(8, 8, false, Image::FORMAT_RGBA8);
	image->fill(Color(0, 0, 0, 0));
	image->fill_rect(Rect2i(3, 3, 2, 2), Color(1, 1, 1));
	const Ref<ImageTexture> texture = SpxImageTexture::create_from_image(image);
	set_texture(id, texture);

	// Only transparent padding and the trigger extend beyond the right edge.
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	CHECK(physics->check_nearest_touched_stage_boundary(id) == 0);
	physics->set_collision_system_type(false);
	CHECK(physics->check_touched_stage_boundary(id, BOUND_RIGHT));
	CHECK(physics->check_nearest_touched_stage_boundary(id) == BOUND_RIGHT);

	// Replace the same texture after its outline was cached. The outermost
	// covered pixel center is now 3.5 units from the center of the frame.
	manager->clear_collider_shape(id, true);
	image->fill(Color(1, 1, 1));
	SpxImageTexture::replace_image(texture, image);
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	physics->set_collision_system_type(true);
	manager->set_position(id, Vector2(6.5f, 0));
	CHECK_FALSE(physics->check_touched_stage_boundary(id, BOUND_RIGHT));
	CHECK(physics->check_nearest_touched_stage_boundary(id) == BOUND_RIGHT);
	manager->set_position(id, Vector2(7, 7));
	CHECK(physics->check_touched_stage_boundaries(id) == (BOUND_TOP | BOUND_RIGHT));
	CHECK(physics->check_nearest_touched_stage_boundary(id) == BOUND_TOP);

	manager->set_position(id, Vector2(-20, 0));
	CHECK(physics->check_touched_stage_boundaries(id) == BOUND_LEFT);
	image->fill(Color(0, 0, 0, 0));
	SpxImageTexture::replace_image(texture, image);
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	CHECK(physics->check_nearest_touched_stage_boundary(id) == 0);
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Rotated transparent corners do not cause edge contact") {
	auto *physics = scene.engine->get_physics();
	set_stage_limits(-10, 10, -10, 10);
	const GdObj id = manager->create_bare_sprite(Vector2(3, 0));
	manager->set_trigger_rect(id, Vector2(), Vector2(24, 24));
	CHECK(physics->check_touched_stage_boundaries(id) == 0); // No costume.
	Ref<PlaceholderTexture2D> pending;
	pending.instantiate();
	pending->set_size(Vector2(0, 8));
	set_texture(id, pending);
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	set_solid(id, Color(1, 1, 1));
	CHECK(physics->check_nearest_touched_stage_boundary(id) == 0); // Entire frame inside.

	// The cross reaches all four sides of its texture, but has no ink at the corners.
	Ref<Image> image = Image::create_empty(16, 16, false, Image::FORMAT_RGBA8);
	image->fill(Color(0, 0, 0, 0));
	image->fill_rect(Rect2i(7, 0, 1, 16), Color(1, 1, 1));
	image->fill_rect(Rect2i(0, 7, 16, 1), Color(1, 1, 1));
	set_texture(id, SpxImageTexture::create_from_image(image));
	manager->set_rotation(id, Math_PI / 4);
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	CHECK(physics->check_nearest_touched_stage_boundary(id) == 0);
	manager->set_position(id, Vector2(6, 0));
	CHECK(physics->check_touched_stage_boundaries(id) == BOUND_RIGHT);
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Camera edges follow the current costume outline through flips and rotation") {
	auto *physics = scene.engine->get_physics();
	const Rect2 view = scene.engine->get_camera()->get_global_camera_rect();
	const GdObj id = manager->create_bare_sprite(Vector2(view.position.x + 1, -view.get_center().y));
	manager->set_trigger_rect(id, Vector2(), Vector2(4, 4));
	Ref<Image> image = Image::create_empty(8, 8, false, Image::FORMAT_RGBA8);
	image->fill(Color(0, 0, 0, 0));
	image->fill_rect(Rect2i(6, 3, 2, 2), Color(1, 1, 1));
	set_texture(id, SpxImageTexture::create_from_image(image));
	CHECK_FALSE(physics->check_touched_camera_boundary(id, BOUND_LEFT));
	physics->set_collision_system_type(false);
	CHECK(physics->check_touched_camera_boundary(id, BOUND_LEFT));
	physics->set_collision_system_type(true);
	manager->get_sprite(id)->get_anim2d()->set_flip_h(true);
	CHECK((physics->check_touched_camera_boundaries(id) & BOUND_LEFT) != 0);
	CHECK(physics->check_nearest_touched_camera_boundary(id) == BOUND_LEFT);
	manager->set_rotation(id, Math_PI);
	CHECK_FALSE(physics->check_touched_camera_boundary(id, BOUND_LEFT));
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Color sensing ignores the border of a backdrop beyond the stage limits") {
	set_stage_limits(14, 26, 24, 36);

	const Color red(1, 0, 0);
	const Color blue(0, 0, 1);
	const Color black(0, 0, 0);
	const Vector2 center(20, -30);
	const GdObj backdrop = manager->create_backdrop("");
	manager->set_position(backdrop, center);
	Ref<Image> background = Image::create_empty(24, 24, false, Image::FORMAT_RGBA8);
	background->fill(black);
	background->fill_rect(Rect2i(3, 3, 18, 18), blue);
	set_texture(backdrop, SpxImageTexture::create_from_image(background));
	const GdObj self = manager->create_bare_sprite(center);
	set_solid(self, red, 32, 4);

	// The dummy renderer cannot read back the pen viewport used by color sensing.
	ERR_PRINT_OFF;
	CHECK_FALSE(manager->check_collision_by_color(self, black, 0.01, 0.99));
	CHECK_FALSE(manager->check_collision_by_colors(self, red, black, 0.01, 0.99));
	CHECK(manager->check_collision_by_color(self, blue, 0.01, 0.99));
	CHECK(manager->check_collision_by_colors(self, red, blue, 0.01, 0.99));
	// The same border becomes detectable when the map expands to include it.
	scene.engine->get_camera()->set_camera_limit(SIDE_RIGHT, 32);
	CHECK(manager->check_collision_by_color(self, black, 0.01, 0.99));
	CHECK(manager->check_collision_by_colors(self, red, black, 0.01, 0.99));
	manager->set_position(self, Vector2(20, -40));
	CHECK_FALSE(manager->check_collision_by_color(self, black, 0.01, 0.99));
	CHECK_FALSE(manager->check_collision_by_color(self, Color(1, 1, 1), 0.01, 0.99));
	// Until a valid map is configured, the costume itself sets the sampling bounds.
	set_stage_limits(0, 0, 0, 0);
	CHECK(manager->check_collision_by_color(self, black, 0.01, 0.99));
	CHECK(manager->check_collision_by_colors(self, red, black, 0.01, 0.99));
	ERR_PRINT_ON;
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Pixel and alpha sensing clip opaque overlap to the stage") {
	set_stage_limits(-10, 10, -10, 10);
	const GdObj a = manager->create_bare_sprite(Vector2());
	const GdObj b = manager->create_bare_sprite(Vector2());
	set_solid(a, Color(1, 0, 0));
	set_solid(b, Color(0, 1, 0));
	auto check_at = [&](Vector2 p_center, bool p_expected) {
		manager->set_position(a, p_center);
		manager->set_position(b, p_center);
		CHECK(manager->check_collision_with_sprite(a, b, 0.5, true) == p_expected);
		CHECK(manager->check_collision_by_alpha(a, 0.5) == p_expected);
	};
	check_at(Vector2(), true);
	// An 8x8 costume centered at 14 still samples the endpoint at 10.
	for (Vector2 axis : { Vector2(1, 0), Vector2(-1, 0), Vector2(0, 1), Vector2(0, -1) }) {
		check_at(axis * 14, true);
		check_at(axis * 15, false);
	}

	// Both bounds straddle the right edge. Only the opaque strip moves.
	for (int column : { 6, 0 }) {
		Ref<Image> strip = Image::create_empty(8, 8, false, Image::FORMAT_RGBA8);
		strip->fill(Color(0, 0, 0, 0));
		strip->fill_rect(Rect2i(column, 0, 2, 8), Color(0, 1, 0));
		set_texture(b, SpxImageTexture::create_from_image(strip));
		check_at(Vector2(10, 0), column == 0);
	}
	set_stage_limits(0, 0, 0, 0);
	check_at(Vector2(30, 0), true);
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Pixel sensing follows world limits beyond the camera view") {
	set_stage_limits(-100000, 100000, -100000, 100000);
	const Rect2 view = scene.engine->get_camera()->get_global_camera_rect();
	const int x = (int)Math::ceil(view.get_end().x) + 32;
	REQUIRE(x + 4 < 100000);
	const GdObj a = manager->create_bare_sprite(Vector2(x, 0));
	const GdObj b = manager->create_bare_sprite(Vector2(x, 0));
	set_solid(a, Color(1, 0, 0));
	set_solid(b, Color(0, 1, 0));
	CHECK(manager->check_collision_with_sprite(a, b, 0.5, true));
	CHECK(manager->check_collision_by_alpha(a, 0.5));
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Stage clipping preserves the overlap grid for serial and tiled pixel sensing") {
	manager->set_pixel_collision_sampling_step(4);
	const GdObj a = manager->create_bare_sprite(Vector2(128, -128));
	const GdObj b = manager->create_bare_sprite(Vector2(128, -128));
	set_solid(a, Color(1, 0, 0), 256, 256);
	manager->get_sprite(b)->get_anim2d()->set_texture_filter(CanvasItem::TEXTURE_FILTER_NEAREST);
	// The overlap starts at (0, 0). Integer samples 196 and 198 map to texels
	// 195 and 197 respectively. Only 196 lies on the original step-four grid.
	for (int texel : { 195, 197 }) {
		Ref<Image> image = Image::create_empty(256, 256, false, Image::FORMAT_RGBA8);
		image->fill(Color(0, 0, 0, 0));
		image->set_pixel(texel, texel, Color(0, 1, 0));
		set_texture(b, SpxImageTexture::create_from_image(image));
		// One tile, then four tiles with the same target in the last tile.
		for (int start : { 130, 2 }) {
			set_stage_limits(start, 256, start, 256);
			CHECK(manager->check_collision_with_sprite(a, b, 0.5, true) == (texel == 195));
			CHECK(manager->check_collision_by_alpha(a, 0.5) == (texel == 195));
		}
	}

	// The sprites overlap, but the entire overlap lies outside the stage.
	set_solid(b, Color(0, 1, 0), 256, 256);
	set_stage_limits(300, 400, 300, 400);
	CHECK_FALSE(manager->check_collision_with_sprite(a, b, 0.5, true));
	CHECK_FALSE(manager->check_collision_by_alpha(a, 0.5));

	// No overlap-grid point survives. Color sensing still starts at the clipped corner.
	set_stage_limits(2, 3, 2, 3);
	CHECK_FALSE(manager->check_collision_with_sprite(a, b, 0.5, true));
	ERR_PRINT_OFF;
	CHECK(manager->check_collision_by_color(a, Color(0, 1, 0), 0.01, 0.5));
	ERR_PRINT_ON;
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Large scaled costumes can exceed the worker tile count") {
	const GdObj a = manager->create_bare_sprite(Vector2());
	const GdObj b = manager->create_bare_sprite(Vector2());
	// Two small textures cover more than INT_MAX tiles. The first sample hits.
	for (GdObj id : { a, b }) {
		set_solid(id, Color(1, 0, 0));
		manager->get_sprite(id)->get_anim2d()->set_scale(Vector2(262144, 262144));
	}
	CHECK(manager->check_collision_with_sprite(a, b, 0.5, true));
	ERR_PRINT_OFF;
	CHECK(manager->check_collision_by_color(a, Color(1, 0, 0), 0.01, 0.5));
	ERR_PRINT_ON;
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Color sensing keeps flipped opaque edges covered") {
	const GdObj self = manager->create_bare_sprite(Vector2());
	const GdObj other = manager->create_bare_sprite(Vector2());
	set_solid(self, Color(1, 0, 0));
	set_solid(other, Color(0, 0, 1));
	manager->get_sprite(other)->get_anim2d()->set_flip_h(true);

	// The dummy renderer cannot read back the pen viewport used by color sensing.
	ERR_PRINT_OFF;
	CHECK_FALSE(manager->check_collision_by_color(self, Color(1, 1, 1), 0.01, 0.99));
	CHECK(manager->check_collision_by_color(self, Color(0, 0, 1), 0.01, 0.99));
	manager->get_sprite(other)->get_anim2d()->set_flip_h(false);
	manager->get_sprite(other)->get_anim2d()->set_flip_v(true);
	CHECK_FALSE(manager->check_collision_by_color(self, Color(1, 1, 1), 0.01, 0.99));
	ERR_PRINT_ON;
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] A rotated subpixel line samples the rounded sprite position") {
	const Vector2 position(-0.5, -0.5);
	const GdObj line = manager->create_bare_sprite(position);
	const GdObj point = manager->create_bare_sprite(Vector2());
	set_solid(line, Color(1, 0, 0), 700, 2);
	set_solid(point, Color(1, 0, 0), 1, 1);
	manager->get_sprite(line)->get_anim2d()->set_scale(Vector2(0.014f, 0.014f));
	manager->set_rotation(line, Math_PI / 6.0f);

	CHECK(manager->check_collision_with_sprite(line, point, 0.007f, true));
	CHECK(manager->check_collision_with_sprite(point, line, 0.007f, true));
	CHECK(Vector2(manager->get_position(line)) == position);
	const real_t below_negative_half = std::nextafter(real_t(-0.5), real_t(-1));
	manager->set_position(line, Vector2(below_negative_half, below_negative_half));
	CHECK_FALSE(manager->check_collision_with_sprite(line, point, 0.007f, true));
	const real_t below_half = std::nextafter(real_t(0.5), real_t(0));
	manager->set_position(line, Vector2(below_half, below_half));
	CHECK(manager->check_collision_with_sprite(line, point, 0.007f, true));
	manager->set_position(line, Vector2(0.5, 0.5));
	CHECK_FALSE(manager->check_collision_with_sprite(line, point, 0.007f, true));
}

TEST_CASE_FIXTURE(PixelSensingFixture, "[SceneTree][SPX] Integer-grid sensing does not stop a five-pixel laser half a pixel early") {
	const GdObj laser = manager->create_bare_sprite(Vector2(120, -83));
	const GdObj receiver = manager->create_bare_sprite(Vector2(120, -107));
	set_solid(laser, Color(1, 0, 0), 20, 20);
	set_solid(receiver, Color(1, 0, 0), 44, 44);
	manager->get_sprite(laser)->get_anim2d()->set_scale(Vector2(5.00743f / 20.0f, 5.0f / 20.0f));
	manager->get_sprite(receiver)->get_anim2d()->set_scale(Vector2(43.2f / 44.0f, 43.2f / 44.0f));
	manager->set_rotation(laser, Math_PI / 2.0f);

	// The laser ends near 85.5037 while the receiver begins at 85.4. A center
	// grid tests 85.5 too early; integer points 85 and 86 are not shared yet.
	CHECK_FALSE(manager->check_collision_with_sprite(laser, receiver, 0.007f, true));
	manager->set_position(laser, Vector2(120, -84));
	// After one more unit of motion, integer point 86 belongs to both silhouettes.
	CHECK(manager->check_collision_with_sprite(laser, receiver, 0.007f, true));
	manager->set_rotation(laser, 0.0f);
	CHECK(manager->check_collision_with_sprite(laser, receiver, 0.007f, true));
}

TEST_CASE("[SceneTree][SPX] Sprite physics controls preserve mode and velocity conventions") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	GdObj id = manager->create_bare_sprite(Vector2());
	auto *sprite = manager->get_sprite(id);
	manager->set_gravity(id, 50);
	manager->set_mass(id, 2);
	manager->set_use_gravity(id, false);
	manager->set_gravity_scale(id, 0.5);
	manager->set_drag(id, 0.25);
	manager->set_friction(id, 0.75);
	CHECK(manager->get_gravity(id) == 50);
	CHECK(manager->get_mass(id) == 2);
	CHECK_FALSE(manager->is_use_gravity(id));
	CHECK(manager->get_gravity_scale(id) == 0.5);
	CHECK(manager->get_drag(id) == 0.25);
	CHECK(manager->get_friction(id) == 0.75);
	for (int mode : { SpxSprite::DYNAMIC, SpxSprite::KINEMATIC, SpxSprite::STATIC, SpxSprite::NO_PHYSICS }) {
		manager->set_physics_mode(id, mode);
		CHECK(manager->get_physics_mode(id) == mode);
		CHECK(sprite->get_physics_mode() == mode);
	}
	manager->set_velocity(id, Vector2(20, 40));
	CHECK(Vector2(manager->get_velocity(id)) == Vector2(20, 40));
	CHECK(sprite->get_velocity() == Vector2(20, -40));
	CHECK_FALSE(manager->is_on_floor(id));
	CHECK_FALSE(manager->is_on_floor_only(id));
	CHECK_FALSE(manager->is_on_wall(id));
	CHECK_FALSE(manager->is_on_wall_only(id));
	CHECK_FALSE(manager->is_on_ceiling(id));
	CHECK_FALSE(manager->is_on_ceiling_only(id));
	CHECK(Vector2(manager->get_last_motion(id)) == Vector2());
	CHECK(Vector2(manager->get_position_delta(id)) == Vector2());
	CHECK(Vector2(manager->get_real_velocity(id)) == Vector2());
	manager->set_dont_destroy_on_load(id);
	CHECK(sprite->get_parent()->get_name() == StringName("dont_destroy_root"));
	GdObj disposable = manager->create_bare_sprite(Vector2(1, 2));
	manager->on_reset(0);
	CHECK_FALSE(manager->is_sprite_alive(id));
	CHECK_FALSE(manager->is_sprite_alive(disposable));
	manager->destroy_all_sprites();
	CHECK_FALSE(manager->is_sprite_alive(id));
}

TEST_CASE("[SPX] Sprite pairs normalize identity and distribute sequential IDs") {
	CHECK(SpritePair(1, 2) == SpritePair(2, 1));
	CHECK(SpritePair(1, 2).std_hash() == SpritePair(2, 1).std_hash());
	HashSet<uint32_t> hashes;
	constexpr int sprite_count = 128;
	for (int first = 1; first <= sprite_count; ++first) {
		for (int second = first + 1; second <= sprite_count; ++second) {
			hashes.insert(static_cast<uint32_t>(SpritePair(first, second).std_hash()));
		}
	}
	// Permit collisions, but reject XOR's severe clustering of sequential IDs.
	CHECK(hashes.size() > sprite_count * (sprite_count - 1) / 2 * 9 / 10);
}

TEST_CASE("[SceneTree][SPX] Explicit shape sensing uses trigger shapes independently of body colliders") {
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *manager = scene.engine->get_sprite();
	scene.engine->get_physics()->set_collision_system_type(false);
	const GdObj bridge = manager->create_bare_sprite(Vector2());
	const GdObj player = manager->create_bare_sprite(Vector2(12, 0));
	for (GdObj id : { bridge, player }) {
		manager->set_trigger_rect(id, Vector2(), Vector2(20, 10));
	}
	manager->set_physics_mode(bridge, SpxSprite::NO_PHYSICS);
	manager->set_collision_enabled(bridge, false);
	manager->set_physics_mode(player, SpxSprite::KINEMATIC);
	manager->set_collider_rect(player, Vector2(), Vector2(2, 2));
	// A sprite configured without a body collider can still raise touch events.
	manager->get_sprite(bridge)->get_collider(false)->set_shape(Ref<Shape2D>());
	CHECK_FALSE(manager->check_collision(bridge, player, false, false));
	CHECK(manager->check_collision(bridge, player, true, true));
	CHECK(manager->check_collision_with_sprite(bridge, player, 0.007, false));
	CHECK(manager->check_collision_with_sprite(player, bridge, 0.007, false));

	// Enabled controls notifications, not whether valid geometry can be queried.
	for (GdObj id : { bridge, player }) {
		manager->set_trigger_enabled(id, false);
		CHECK(manager->check_collision_with_sprite(bridge, player, 0.007, false));
		CHECK(manager->check_collision_with_sprite(player, bridge, 0.007, false));
		manager->set_trigger_enabled(id, true);
		auto *trigger = manager->get_sprite(id)->get_collider(true);
		Ref<Shape2D> shape = trigger->get_shape();
		trigger->set_shape(Ref<Shape2D>());
		CHECK_FALSE(manager->check_collision_with_sprite(bridge, player, 0.007, false));
		CHECK_FALSE(manager->check_collision_with_sprite(player, bridge, 0.007, false));
		trigger->set_shape(shape);
		CHECK(manager->check_collision_with_sprite(bridge, player, 0.007, false));
		CHECK(manager->check_collision_with_sprite(player, bridge, 0.007, false));
	}

	static SpxSpriteMgr *callback_manager = nullptr;
	static int enters = 0;
	static bool touching_on_enter = false;
	callback_manager = manager;
	enters = 0;
	touching_on_enter = false;
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj self, GdObj other) {
		++enters;
		touching_on_enter = callback_manager->check_collision_with_sprite(self, other, 0.007, false);
	};
	manager->on_trigger_enter(bridge, player);
	CHECK(enters == 1);
	CHECK(touching_on_enter);

	// Residual or explicitly configured body shapes must not override triggers.
	manager->set_collider_rect(bridge, Vector2(100, 0), Vector2(2, 2));
	manager->set_collider_rect(player, Vector2(-100, 0), Vector2(2, 2));
	CHECK_FALSE(manager->check_collision(bridge, player, false, false));
	manager->on_trigger_enter(player, bridge);
	CHECK(enters == 2);
	CHECK(touching_on_enter);

	// Conversely, overlapping body colliders do not imply touching when the
	// trigger shapes are separated.
	for (GdObj id : { bridge, player }) {
		manager->set_collider_rect(id, Vector2(), Vector2(50, 50));
	}
	manager->set_position(player, Vector2(30, 0));
	CHECK(manager->check_collision(bridge, player, false, false));
	CHECK_FALSE(manager->check_collision_with_sprite(bridge, player, 0.007, false));
	CHECK_FALSE(manager->check_collision_with_sprite(player, bridge, 0.007, false));

	manager->set_position(player, Vector2(12, 0));
	CHECK(manager->check_collision_with_sprite(bridge, player, 0.007, false));
	for (GdObj id : { bridge, player }) {
		manager->set_visible(id, false);
		CHECK_FALSE(manager->check_collision_with_sprite(bridge, player, 0.007, false));
		CHECK_FALSE(manager->check_collision_with_sprite(player, bridge, 0.007, false));
		manager->set_visible(id, true);
	}
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) {};
	callback_manager = nullptr;
}

TEST_CASE("[SceneTree][SPX] Pixel touch events track overlap, visibility and destroyed sprites") {
	TestSpx::TempDirectory files("spx_pixel_events");
	files.write_png("solid.png", Vector2i(8, 8), Color(1, 0, 0, 1));
	files.write_png("clear.png", Vector2i(8, 8), Color(1, 0, 0, 0));
	const CharString solid = files.file("solid.png").utf8(), clear = files.file("clear.png").utf8();
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *manager = scene.engine->get_sprite();
	auto *physics = scene.engine->get_physics();
	const GdObj a = manager->create_bare_sprite(Vector2()), b = manager->create_bare_sprite(Vector2(2, 0));
	for (GdObj id : { a, b }) {
		manager->set_texture(id, solid.get_data());
		manager->set_collider_rect(id, Vector2(), Vector2(8, 8));
		manager->set_trigger_rect(id, Vector2(), Vector2(8, 8));
	}
	CHECK(manager->check_collision(a, b, false, false));
	CHECK(manager->check_collision_with_sprite(a, b, 0.5, false));
	CHECK(manager->check_collision_with_sprite(a, b, 0.5, true));
	CHECK(manager->check_collision_by_alpha(a, 0.5));
	CHECK_FALSE(manager->check_collision_by_alpha(a, 1));
	CHECK(manager->check_collision_with_point(a, Vector2(), true));
	CHECK_FALSE(manager->check_collision_with_point(a, Vector2(100, 100), true));
	manager->set_visible(a, false);
	CHECK_FALSE(manager->check_collision_with_point(a, Vector2(), true));
	CHECK_FALSE(manager->check_collision_with_sprite(a, b, 0.5, true));
	manager->set_visible(a, true);
	static Vector<SpritePair> enters, exits;
	enters.clear();
	exits.clear();
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj first, GdObj second) { enters.push_back(SpritePair(first, second)); };
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj first, GdObj second) { exits.push_back(SpritePair(first, second)); };
	CHECK(enters.is_empty());
	manager->on_update(0.016);
	REQUIRE(enters.size() == 2);
	CHECK(enters[0] == SpritePair(a, b));
	manager->on_update(0.016);
	CHECK(enters.size() == 2);
	manager->set_visible(a, false);
	manager->on_update(0.016);
	CHECK(exits.size() == 2);
	manager->set_visible(a, true);
	manager->on_update(0.016);
	CHECK(enters.size() == 4);
	manager->set_texture(b, clear.get_data());
	CHECK_FALSE(manager->check_collision_with_sprite(a, b, 0.5, true));
	manager->on_update(0.016);
	CHECK(exits.size() == 4);
	manager->set_texture(b, solid.get_data());
	manager->on_update(0.016);
	CHECK(enters.size() == 6);
	manager->set_position(b, Vector2(100, 0));
	manager->on_update(0.016);
	CHECK(exits.size() == 6);
	manager->set_position(b, Vector2(2, 0));
	manager->on_update(0.016);
	REQUIRE(enters.size() == 8);
	auto *sprite = manager->get_sprite(b);
	memdelete(sprite);
	CHECK_FALSE(manager->is_sprite_alive(b));
	CHECK(exits.size() == 7); // Only the surviving sprite receives exit.
	manager->on_update(0.016);
	CHECK(enters.size() == 8);
	physics->set_collision_system_type(false);
	manager->on_trigger_enter(a, 0);
	manager->on_trigger_exit(a, 0);
	CHECK(enters.size() == 9);
	CHECK(exits.size() == 8);
	manager->set_debug_collision_visible(a, true);
	CHECK(manager->is_debug_collision_visible(a));
	manager->set_debug_collision_visible(a, false);
	CHECK_FALSE(manager->is_debug_collision_visible(a));
	manager->set_texture_atlas(a, solid.get_data(), Rect2(0, 0, 4, 4));
	CHECK(manager->get_sprite(a)->get_anim2d()->get_sprite_frames()->get_frame_texture("default", 0)->get_size() == Vector2(4, 4));
	manager->set_texture_atlas_direct(a, solid.get_data(), Rect2(0, 0, 2, 2));
	auto texture = manager->get_sprite(a)->get_anim2d()->get_sprite_frames()->get_frame_texture("default", 0);
	texture->set_name("cropped");
	CHECK(TestSpx::take_string(manager->get_texture(a)) == "cropped");
	manager->set_texture_direct(a, solid.get_data());
	CHECK(manager->check_collision_with_point(a, Vector2(), true));
}

struct PixelTouchFixture : PixelSensingFixture {
	Ref<ImageTexture> solid;

	PixelTouchFixture() :
			PixelSensingFixture(TestSpx::EngineScene::FULL_RUNTIME) {
		Ref<Image> image = Image::create_empty(8, 8, false, Image::FORMAT_RGBA8);
		image->fill(Color(1, 0, 0));
		solid = SpxImageTexture::create_from_image(image);
	}

	GdObj solid_sprite(Vector2 p_position = Vector2()) {
		const GdObj id = manager->create_bare_sprite(p_position);
		set_texture(id, solid);
		return id;
	}
};

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] Stage clipping leaves trigger and body geometry outside the stage intact") {
	set_stage_limits(-10, 10, -10, 10);
	const GdObj a = solid_sprite(Vector2(30, 0));
	const GdObj b = solid_sprite(Vector2(32, 0));
	for (GdObj id : { a, b }) {
		manager->set_trigger_rect(id, Vector2(), Vector2(8, 8));
		manager->set_collider_rect(id, Vector2(), Vector2(8, 8));
	}
	scene.engine->get_physics()->set_collision_system_type(false);
	CHECK(manager->check_collision_with_sprite(a, b, 0.5, false));
	CHECK(manager->check_collision(a, b, false, false));
	CHECK_FALSE(manager->check_collision_with_sprite(a, b, 0.5, true));
}

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] Pixel event candidates use visuals and directed notification filters") {
	auto *physics = scene.engine->get_physics();
	CHECK(physics->is_collision_by_pixel);
	const GdObj a = solid_sprite();
	// The pivot check needs a single-image costume. Animation frames cancel the render offset.
	TestSpx::TempDirectory files("spx_visual_pixel_events");
	files.write_png("solid.png", Vector2i(8, 8), Color(1, 0, 0));
	const GdObj b = manager->create_bare_sprite(Vector2(2, 0));
	manager->set_texture(b, files.file("solid.png").utf8().get_data());
	manager->set_physics_mode(b, SpxSprite::KINEMATIC);
	// Neither an absent trigger shape nor a tiny, displaced shape encloses
	// these sprites' visible overlap. No Area2D enter is injected by this test.
	manager->get_sprite(a)->get_trigger()->set_shape(Ref<Shape2D>());
	manager->set_trigger_rect(b, Vector2(100, 100), Vector2(0.1, 0.1));
	manager->set_trigger_layer(a, 1);
	manager->set_trigger_layer(b, 2);
	manager->set_trigger_mask(a, 2);
	manager->set_trigger_mask(b, 0);
	CHECK_FALSE(manager->check_collision(a, b, true, true));
	CHECK(manager->check_collision_with_sprite(a, b, 0.007, true));

	static SpxSpriteMgr *callback_manager = nullptr;
	static Vector<GdObj> enters, exits;
	static bool all_enters_touch = true;
	callback_manager = manager;
	enters.clear();
	exits.clear();
	all_enters_touch = true;
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj source, GdObj target) {
		enters.push_back(source);
		all_enters_touch &= callback_manager->check_collision_with_sprite(source, target, 0.007, true);
	};
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj source, GdObj) { exits.push_back(source); };
	auto update = [&]() { manager->on_update(0.016); };
	auto clear_events = [&]() {
		enters.clear();
		exits.clear();
	};
	update();
	REQUIRE(enters.size() == 1);
	CHECK(enters[0] == a);
	update();
	CHECK(enters.size() == 1);
	// Area notifications cannot remove a visual contact in pixel mode.
	manager->on_trigger_exit(a, b);
	update();
	CHECK(exits.is_empty());
	CHECK(enters.size() == 1);

	// Keep the pair overlapping while both sprites leave and reenter the stage.
	clear_events();
	set_stage_limits(-10, 10, -10, 10);
	manager->set_position(a, Vector2(20, 0));
	manager->set_position(b, Vector2(22, 0));
	update();
	update();
	CHECK(exits.size() == 1);
	CHECK(enters.is_empty());
	manager->set_position(a, Vector2());
	manager->set_position(b, Vector2(2, 0));
	update();
	update();
	CHECK(exits.size() == 1);
	CHECK(enters.size() == 1);

	clear_events();
	manager->set_trigger_mask(b, 1);
	update();
	REQUIRE(enters.size() == 1);
	CHECK(enters[0] == b);
	manager->set_trigger_mask(a, 0);
	update();
	REQUIRE(exits.size() == 1);
	CHECK(exits[0] == a);
	CHECK(manager->check_collision_with_sprite(a, b, 0.007, true));
	// No remaining subscribed layer: the fast path must still emit exits.
	manager->set_trigger_layer(a, 0);
	update();
	REQUIRE(exits.size() == 2);
	CHECK(exits[1] == b);
	clear_events();
	manager->set_trigger_layer(a, 1);
	manager->set_trigger_mask(a, 2);
	update();
	CHECK(enters.size() == 2);

	clear_events();
	manager->set_trigger_enabled(b, false);
	update();
	CHECK(exits.size() == 2);
	CHECK(manager->check_collision_with_sprite(a, b, 0.007, true));
	manager->set_trigger_enabled(b, true);
	update();
	CHECK(enters.size() == 2);

	// Render-only transforms refresh candidates on the next update, without
	// waiting for a physics tick or an Area2D overlap notification.
	clear_events();
	manager->set_pivot(b, Vector2(100, 0));
	update();
	CHECK(exits.size() == 2);
	manager->set_pivot(b, Vector2());
	update();
	CHECK(enters.size() == 2);

	clear_events();
	physics->set_collision_system_type(false);
	CHECK(exits.size() == 2);
	update();
	CHECK(enters.is_empty());
	physics->set_collision_system_type(true);
	update();
	CHECK(enters.size() == 2);
	CHECK(all_enters_touch);
	clear_events();
	memdelete(manager->get_sprite(b));
	REQUIRE(exits.size() == 1);
	CHECK(exits[0] == a);
	update();
	CHECK(enters.is_empty());
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) {};
	callback_manager = nullptr;
}

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] A reset during texture readback cancels the current sweep only") {
	class ResetTexture : public SpxImageTexture {
	public:
		Ref<Image> get_image() const override {
			SpxEngine::get_singleton()->get_sprite()->reset_pixel_touches();
			return SpxImageTexture::get_image();
		}
	};
	Ref<ResetTexture> texture;
	texture.instantiate();
	SpxImageTexture::replace_image(texture, solid->get_image());
	const GdObj a = solid_sprite();
	solid_sprite();
	set_texture(a, texture);
	static int enters;
	enters = 0;
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) { ++enters; };
	manager->on_update(0.016);
	CHECK(enters == 0);
	set_texture(a, solid);
	manager->on_update(0.016);
	CHECK(enters == 2);
}

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] Only surviving subscribers receive exits when a sprite disappears") {
	const GdObj a = solid_sprite(), b = solid_sprite();
	static int enters;
	static Vector<GdObj> exits;
	enters = 0;
	exits.clear();
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) { ++enters; };
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj source, GdObj) { exits.push_back(source); };
	SUBCASE("the only subscriber is deleted") {
		manager->set_trigger_mask(b, 0);
		manager->on_update(0.016);
		REQUIRE(enters == 1);
		memdelete(manager->get_sprite(a));
		CHECK(exits.is_empty());
	}
	SUBCASE("one of two subscribers is queued for deletion") {
		manager->on_update(0.016);
		REQUIRE(enters == 2);
		manager->destroy_sprite(a);
		manager->on_update(0.016);
		CHECK(exits.size() == 1);
		if (exits.size() == 1) {
			CHECK(exits[0] == b);
		}
	}
}

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] Pixel callbacks can delete sprites and reenter updates") {
	const GdObj a = solid_sprite(), b = solid_sprite();
	static SpxSpriteMgr *callback_manager = nullptr;
	static Vector<GdObj> enters, exits;
	callback_manager = manager;
	enters.clear();
	exits.clear();
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj source, GdObj target) {
		enters.push_back(source);
		memdelete(callback_manager->get_sprite(target));
		callback_manager->on_update(0.016); // Reentry must not retain invalid pointers.
	};
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj source, GdObj) { exits.push_back(source); };
	manager->on_update(0.016);
	REQUIRE(enters.size() == 1);
	REQUIRE(exits.size() == 1);
	CHECK(enters[0] == a);
	CHECK(exits[0] == a);
	CHECK_FALSE(manager->is_sprite_alive(b));
	manager->on_update(0.016);
	CHECK(enters.size() == 1);

	// Deletion outside an update is also safe when an exit callback starts a
	// new candidate scan. The dying sprite must already be unregistered.
	const GdObj c = solid_sprite(Vector2(100, 0));
	const GdObj d = solid_sprite(Vector2(100, 0));
	enters.clear();
	exits.clear();
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj source, GdObj) { enters.push_back(source); };
	manager->on_update(0.016);
	CHECK(enters.size() == 2);
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj source, GdObj) {
		exits.push_back(source);
		callback_manager->on_update(0.016);
	};
	memdelete(manager->get_sprite(d));
	REQUIRE(exits.size() == 1);
	CHECK(exits[0] == c);
	CHECK(enters.size() == 2);
	CHECK_FALSE(manager->is_sprite_alive(d));

	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) {};
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj, GdObj) {};
	callback_manager = nullptr;
}

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] Pixel candidate sorting preserves directed subscriptions and skips ineligible sprites") {
	TestSpx::TempDirectory files("spx_pixel_candidate_filters");
	files.write("incomplete.tscn", "[gd_scene format=3]\n[node name=\"Incomplete\" type=\"SpxSprite\"]\n[node name=\"Anim2D\" type=\"AnimatedSprite2D\" parent=\".\"]\n");
	const CharString incomplete_path = files.file("incomplete.tscn").utf8();
	// Visual order is opposite to identity order. The mask's source must not
	// change when the sweep normalizes its pair of IDs.
	const GdObj right = solid_sprite(Vector2(2, 0));
	const GdObj left = solid_sprite();
	const GdObj unsubscribed = solid_sprite();
	const GdObj unrelated = solid_sprite();
	const GdObj queued = solid_sprite();
	const GdObj backdrop = manager->create_backdrop("");
	const GdObj empty = manager->create_bare_sprite(Vector2());
	CHECK(manager->get_sprite(empty)->get_anim2d()->get_sprite_frames()->get_frame_count("default") == 0);
	// Invalid authored components report once during startup, not on every scan.
	ERR_PRINT_OFF;
	const GdObj incomplete = manager->create_sprite(incomplete_path.get_data(), Vector2());
	ERR_PRINT_ON;
	CHECK(manager->get_sprite(incomplete)->get_area2d() == nullptr);
	for (GdObj id : { backdrop, incomplete }) {
		set_texture(id, solid);
	}
	manager->set_trigger_layer(right, 1);
	manager->set_trigger_mask(right, 2);
	manager->set_trigger_layer(left, 2);
	manager->set_trigger_mask(left, 0);
	manager->set_trigger_layer(unsubscribed, 0);
	manager->set_trigger_mask(unsubscribed, 0);
	manager->set_trigger_layer(unrelated, 4);
	manager->set_trigger_mask(unrelated, 4);
	manager->destroy_sprite(queued);
	CHECK_FALSE(manager->is_sprite_alive(queued));
	GodotErrorCounter errors;
	manager->clear_collider_shape(incomplete, true);
	manager->clear_collider_shape(incomplete, false);
	CHECK_FALSE(manager->check_collision_with_sprite(empty, right, 0.007, true));
	CHECK_FALSE(manager->check_collision_with_sprite(right, empty, 0.007, true));
	CHECK(manager->check_collision_with_sprite(incomplete, right, 0.007, true));
	CHECK(errors.count == 0);
	auto update = [&]() {
		errors.count = 0;
		manager->on_update(0.016);
		CHECK(errors.count == 0);
	};
	static Vector<GdObj> sources, targets, exits;
	sources.clear();
	targets.clear();
	exits.clear();
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj source, GdObj target) {
		sources.push_back(source);
		targets.push_back(target);
	};
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj source, GdObj) { exits.push_back(source); };
	update();
	REQUIRE(sources.size() == 1);
	CHECK(sources[0] == right);
	CHECK(targets[0] == left);
	manager->set_trigger_mask(right, 0);
	manager->set_trigger_mask(left, 1);
	update();
	REQUIRE(sources.size() == 2);
	REQUIRE(exits.size() == 1);
	CHECK(sources[1] == left);
	CHECK(targets[1] == right);
	CHECK(exits[0] == right);
	update();
	CHECK(sources.size() == 2);
}

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] Pixel reverse notifications recheck changes made by the first handler") {
	const GdObj a = solid_sprite();
	solid_sprite();
	static int change;
	SUBCASE("hide the reverse source") { change = 0; }
	SUBCASE("disable the reverse target") { change = 1; }
	SUBCASE("unsubscribe the reverse source") { change = 2; }
	SUBCASE("turn the reverse source into a backdrop") { change = 3; }
	SUBCASE("remove the reverse source's Area2D") { change = 4; }
	static SpxSpriteMgr *callback_manager;
	static Vector<GdObj> enters, exits;
	callback_manager = manager;
	enters.clear();
	exits.clear();
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj source, GdObj target) {
		enters.push_back(source);
		switch (change) {
			case 0:
				callback_manager->set_visible(target, false);
				break;
			case 1:
				callback_manager->set_trigger_enabled(source, false);
				break;
			case 2:
				callback_manager->set_trigger_mask(target, 0);
				break;
			case 3:
				callback_manager->get_sprite(target)->set_backdrop(true);
				break;
			case 4: {
				auto *sprite = callback_manager->get_sprite(target);
				auto *area = sprite->get_area2d();
				sprite->remove_child(area);
				ERR_PRINT_OFF;
				sprite->on_start();
				ERR_PRINT_ON;
				memdelete(area);
				break;
			}
		}
	};
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj source, GdObj) { exits.push_back(source); };
	GodotErrorCounter errors;
	manager->on_update(0.016);
	CHECK(errors.count == (change == 4 ? 1 : 0)); // Only the explicit startup retry reports missing components.
	REQUIRE(enters.size() == 1);
	CHECK(enters[0] == a);
	CHECK(exits.is_empty()); // No exit is owed for the suppressed reverse enter.
	errors.count = 0;
	manager->on_update(0.016);
	CHECK(errors.count == 0);
	CHECK(enters.size() == 1);
	CHECK(exits.size() == (change == 2 ? 0 : 1));
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) {};
	callback_manager = nullptr;
}

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] Pixel notification batches stop after callbacks change their generation") {
	auto *physics = scene.engine->get_physics();
	const GdObj center = solid_sprite();
	const GdObj b = solid_sprite(), c = solid_sprite();
	for (GdObj id : { center, b, c }) {
		manager->set_trigger_layer(id, id == center ? 1 : 2);
		manager->set_trigger_mask(id, id == center ? 2 : 1);
	}
	// Two bidirectional pairs share the center; b and c are not subscribed to
	// each other. Each batch therefore has a second pair to cancel.
	static int batch;
	SUBCASE("enter batch") { batch = 0; }
	SUBCASE("exit batch") { batch = 1; }
	SUBCASE("clear batch") { batch = 2; }
	SUBCASE("sprite removal batch") { batch = 3; }
	static SpxSpriteMgr *callback_manager;
	static bool interrupt_next;
	static Vector<GdObj> enters, exits;
	callback_manager = manager;
	interrupt_next = batch == 0;
	enters.clear();
	exits.clear();
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj source, GdObj) {
		enters.push_back(source);
		if (batch == 0 && interrupt_next) {
			interrupt_next = false;
			SpxEngine::get_singleton()->get_physics()->set_collision_system_type(false);
		}
	};
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj source, GdObj) {
		exits.push_back(source);
		if (batch != 0 && interrupt_next) {
			interrupt_next = false;
			auto *physics = SpxEngine::get_singleton()->get_physics();
			if (batch != 2) {
				physics->set_collision_system_type(false);
			}
			physics->set_collision_system_type(true);
			callback_manager->on_update(0.016);
		}
	};
	manager->on_update(0.016);
	if (batch == 0) {
		REQUIRE(enters.size() == 1);
		CHECK(enters[0] == center);
		CHECK(exits.size() == 1);
		CHECK_FALSE(physics->is_collision_by_pixel);
		enters.clear();
		physics->set_collision_system_type(true);
	} else {
		REQUIRE(enters.size() == 4);
		enters.clear();
		exits.clear();
		interrupt_next = true;
		if (batch == 1) {
			for (GdObj id : { center, b, c }) {
				manager->set_trigger_mask(id, 0);
			}
			manager->on_update(0.016);
			CHECK(enters.is_empty());
			for (GdObj id : { center, b, c }) {
				manager->set_trigger_mask(id, id == center ? 2 : 1);
			}
		} else if (batch == 2) {
			physics->set_collision_system_type(false);
			CHECK(enters.size() == 4); // Fresh generation, not the canceled batch.
		} else {
			memdelete(manager->get_sprite(center));
			CHECK_FALSE(manager->is_sprite_alive(center));
			CHECK(enters.is_empty());
			REQUIRE(exits.size() == 1);
			CHECK(exits[0] != center);
			const GdObj replacement = solid_sprite();
			manager->set_trigger_layer(replacement, 1);
			manager->set_trigger_mask(replacement, 2);
		}
		CHECK(exits.size() == 1);
		CHECK(physics->is_collision_by_pixel);
	}
	manager->on_update(0.016);
	CHECK(enters.size() == 4);
	manager->on_update(0.016);
	CHECK(enters.size() == 4); // New contacts are retained, not retriggered.
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) {};
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj, GdObj) {};
	callback_manager = nullptr;
}

TEST_CASE_FIXTURE(PixelTouchFixture, "[SceneTree][SPX] Destroying one collision pair preserves unrelated active pairs") {
	const GdObj a = solid_sprite();
	const GdObj b = solid_sprite();
	// A vertical layout exercises the sweep's alternate axis.
	const GdObj c = solid_sprite(Vector2(0, 100));
	const GdObj d = solid_sprite(Vector2(0, 100));
	static Vector<SpritePair> enters, exits;
	enters.clear();
	exits.clear();
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj first, GdObj second) { enters.push_back(SpritePair(first, second)); };
	scene.engine->get_callbacks()->func_on_trigger_exit = [](GdObj first, GdObj second) { exits.push_back(SpritePair(first, second)); };
	manager->on_update(0.016);
	REQUIRE(enters.size() == 4);
	// Pair cleanup happens on the actual PREDELETE notification, not when
	// destroy_sprite merely queues a node for a later SceneTree frame.
	memdelete(manager->get_sprite(b));
	CHECK_FALSE(manager->is_sprite_alive(b));
	CHECK(exits.size() == 1);
	if (exits.size() == 1) {
		CHECK(exits[0] == SpritePair(a, b));
	}
	manager->on_update(0.016);
	CHECK(enters.size() == 4);
	CHECK(exits.size() == 1);
	// The surviving visual pair must still be checked, and its active
	// pixel pair must not have been removed with the destroyed sprite.
	manager->set_visible(d, false);
	manager->on_update(0.016);
	CHECK(exits.size() == 3);
	if (exits.size() == 3) {
		CHECK(exits[1] == SpritePair(c, d));
		CHECK(exits[2] == SpritePair(c, d));
	}
	manager->set_visible(d, true);
	manager->on_update(0.016);
	CHECK(enters.size() == 6);
}

TEST_CASE("[SceneTree][SPX] Sprite scenes validate root type and apply requested positions") {
	TestSpx::TempDirectory files("spx_sprite_scene");
	files.write("sprite.tscn", "[gd_scene format=3]\n[node name=\"Dragon\" type=\"SpxSprite\"]\n[node name=\"RenderRoot\" type=\"Node2D\" parent=\".\"]\n[node name=\"Anim2D\" type=\"AnimatedSprite2D\" parent=\"RenderRoot\"]\n[node name=\"Collider2D\" type=\"CollisionShape2D\" parent=\".\"]\n[node name=\"Area2D\" type=\"Area2D\" parent=\".\"]\n[node name=\"Trigger2D\" type=\"CollisionShape2D\" parent=\"Area2D\"]\n");
	files.write("wrong.tscn", "[gd_scene format=3]\n[node name=\"Wrong\" type=\"Node\"]\n");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_sprite();
	const CharString path = files.file("sprite.tscn").utf8(), wrong = files.file("wrong.tscn").utf8(), missing = files.file("missing.tscn").utf8();
	const GdObj id = manager->create_sprite(path.get_data(), Vector2(5, 10));
	REQUIRE(id != 0);
	if (id == 0) {
		return;
	}
	CHECK(Vector2(manager->get_position(id)) == Vector2(5, 10));
	const GdObj backdrop = manager->create_backdrop(path.get_data());
	REQUIRE(backdrop != 0);
	if (backdrop == 0) {
		return;
	}
	CHECK(manager->get_sprite(backdrop)->is_backdrop_sprite());
	ERR_PRINT_OFF;
	CHECK(manager->create_sprite(wrong.get_data(), Vector2()) == 0);
	CHECK(manager->create_sprite(missing.get_data(), Vector2()) == 0);
	ERR_PRINT_ON;

	// A cached resource may exist before its scene root has been populated.
	Ref<PackedScene> pending;
	pending.instantiate();
	const String pending_path = files.file("pending.tscn");
	pending->set_path(pending_path);
	const CharString encoded_pending_path = pending_path.utf8();
	auto *original_sprite = manager->get_sprite(id);
	REQUIRE(original_sprite != nullptr);
	if (!original_sprite) {
		return;
	}
	Node *sprite_root = original_sprite->get_parent();
	REQUIRE(sprite_root != nullptr);
	if (!sprite_root) {
		return;
	}
	const int children = sprite_root->get_child_count();
	ERR_PRINT_OFF;
	CHECK(manager->create_sprite(encoded_pending_path.get_data(), Vector2()) == 0);
	ERR_PRINT_ON;
	CHECK(sprite_root->get_child_count() == children);
	CHECK(Vector2(manager->get_position(id)) == Vector2(5, 10));
	CHECK(manager->get_sprite(backdrop)->is_backdrop_sprite());

	const Error packed = pending->pack(original_sprite);
	REQUIRE(packed == OK);
	if (packed != OK) {
		return;
	}
	const GdObj recovered = manager->create_sprite(encoded_pending_path.get_data(), Vector2(12, -7));
	REQUIRE(recovered != 0);
	if (recovered == 0) {
		return;
	}
	CHECK(Vector2(manager->get_position(recovered)) == Vector2(12, -7));
	CHECK(sprite_root->get_child_count() == children + 1);
}

TEST_CASE("[SceneTree][SPX] Authored sprite components migrate and forward engine signals once") {
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *manager = scene.engine->get_sprite();
	auto *sprite = memnew(SpxSprite);
	auto *animation = memnew(AnimatedSprite2D);
	animation->set_name("LegacyAnimation");
	sprite->add_child(animation);
	auto *area = memnew(Area2D);
	area->set_name("LegacyArea");
	sprite->add_child(area);
	auto *trigger = memnew(CollisionShape2D);
	area->add_child(trigger);
	sprite->add_child(memnew(CollisionShape2D));
	auto *notifier = memnew(VisibleOnScreenNotifier2D);
	sprite->add_child(notifier);
	sprite->set_spx_type_name("Dragon");
	scene.root->add_child(sprite);
	static GdObj instantiated;
	static String type;
	instantiated = 0;
	type = "";
	scene.engine->get_callbacks()->func_on_scene_sprite_instantiated = [](GdObj id, GdString value) {
		instantiated = id;
		type = SpxStr(value);
	};
	manager->on_start();
	REQUIRE(instantiated != 0);
	CHECK(type == "Dragon");
	CHECK(manager->get_sprite(instantiated) == sprite);
	CHECK(animation->get_parent()->get_name() == StringName("RenderRoot"));
	CHECK(notifier->get_parent() == animation->get_parent());
	CHECK(sprite->get_area2d() == area);
	CHECK(sprite->get_trigger() == trigger);
	GdObj other_id = manager->create_bare_sprite(Vector2());
	auto *other = manager->get_sprite(other_id);
	static int signals, enters, exits;
	signals = 0;
	enters = 0;
	exits = 0;
	auto count = [](GdObj id) {
		CHECK(id == instantiated);
		++signals;
	};
	auto *callbacks = scene.engine->get_callbacks();
	callbacks->func_on_sprite_animation_changed = count;
	callbacks->func_on_sprite_frame_changed = count;
	callbacks->func_on_sprite_animation_looped = count;
	callbacks->func_on_sprite_animation_finished = count;
	callbacks->func_on_sprite_screen_entered = count;
	callbacks->func_on_sprite_screen_exited = count;
	callbacks->func_on_trigger_enter = [](GdObj, GdObj) { ++enters; };
	callbacks->func_on_trigger_exit = [](GdObj, GdObj) { ++exits; };
	for (const char *signal : { "animation_changed", "frame_changed", "animation_looped", "animation_finished" }) {
		animation->emit_signal(signal);
	}
	notifier->emit_signal("screen_entered");
	notifier->emit_signal("screen_exited");
	CHECK(signals == 6);
	scene.engine->get_physics()->set_collision_system_type(false);
	area->emit_signal("area_entered", other->get_area2d());
	area->emit_signal("area_exited", other->get_area2d());
	CHECK(enters == 1);
	CHECK(exits == 1);
	// Physics can report ordinary Godot areas too; they are not SPX sprite
	// contacts. Backdrops also own an Area2D but must not publish contacts.
	auto *foreign_area = memnew(Area2D);
	scene.root->add_child(foreign_area);
	area->emit_signal("area_entered", foreign_area);
	area->emit_signal("area_exited", foreign_area);
	area->emit_signal("area_entered", static_cast<Area2D *>(nullptr));
	area->emit_signal("area_exited", static_cast<Area2D *>(nullptr));
	const GdObj backdrop_id = manager->create_backdrop("");
	auto *backdrop = manager->get_sprite(backdrop_id);
	CHECK(backdrop != nullptr);
	if (backdrop != nullptr) {
		auto *backdrop_area = backdrop->get_area2d();
		CHECK(backdrop_area != nullptr);
		if (backdrop_area != nullptr) {
			backdrop_area->emit_signal("area_entered", other->get_area2d());
			backdrop_area->emit_signal("area_exited", other->get_area2d());
		}
	}
	CHECK(enters == 1);
	CHECK(exits == 1);
	area->emit_signal("area_entered", other->get_area2d());
	area->emit_signal("area_exited", other->get_area2d());
	CHECK(enters == 2);
	CHECK(exits == 2);
	auto &sorter = SpxLayerSorter::instance();
	sorter.set_mode(LayerSortMode::VERTICAL);
	manager->on_update(0.016);
	CHECK(sprite->get_z_index() != other->get_z_index());
	sorter.set_mode(LayerSortMode::NONE);
}

} // namespace TestSpxSpriteMgr

#endif // TEST_SPX_SPRITE_MGR_H
