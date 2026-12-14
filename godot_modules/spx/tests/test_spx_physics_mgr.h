/**************************************************************************/
/*  test_spx_physics_mgr.h                                                */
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

#ifndef TEST_SPX_PHYSICS_MGR_H
#define TEST_SPX_PHYSICS_MGR_H
#include "../spx_camera_mgr.h"
#include "../spx_image_texture.h"
#include "../spx_physics_mgr.h"
#include "../spx_sprite.h"
#include "../spx_sprite_mgr.h"
#include "scene/2d/physics/static_body_2d.h"
#include "scene/resources/2d/rectangle_shape_2d.h"
#include "scene/resources/world_2d.h"
#include "spx_test_fixtures.h"
namespace TestSpxPhysicsMgr {
TEST_CASE("[SceneTree][SPX] Stage and camera boundaries use transformed trigger shapes") {
	TestSpx::EngineScene scene;
	auto *physics = scene.engine->get_physics();
	auto *camera = scene.engine->get_camera();
	auto *sprites = scene.engine->get_sprite();
	camera->set_camera_limit(SIDE_LEFT, -100);
	camera->set_camera_limit(SIDE_RIGHT, 100);
	camera->set_camera_limit(SIDE_TOP, -50);
	camera->set_camera_limit(SIDE_BOTTOM, 50);
	GdObj id = sprites->create_bare_sprite(Vector2());
	sprites->set_trigger_rect(id, Vector2(), Vector2(10, 10));
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	CHECK(physics->check_nearest_touched_stage_boundary(id) == 0);
	sprites->set_position(id, Vector2(95, 0));
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	CHECK(physics->check_nearest_touched_stage_boundary(id) == BOUND_RIGHT);
	const Vector2 positions[] = { Vector2(-98, 0), Vector2(0, 48), Vector2(98, 0), Vector2(0, -48) };
	const int edges[] = { BOUND_LEFT, BOUND_TOP, BOUND_RIGHT, BOUND_BOTTOM };
	for (int i = 0; i < 4; ++i) {
		sprites->set_position(id, positions[i]);
		CHECK(physics->check_touched_stage_boundaries(id) == edges[i]);
		CHECK(physics->check_touched_stage_boundary(id, edges[i]));
		CHECK(physics->check_nearest_touched_stage_boundary(id) == edges[i]);
	}
	sprites->set_position(id, Vector2(-98, 48));
	CHECK(physics->check_touched_stage_boundaries(id) == (BOUND_LEFT | BOUND_TOP));
	CHECK(physics->check_nearest_touched_stage_boundary(id) == BOUND_LEFT);
	auto *node = Object::cast_to<Camera2D>(scene.root->get_node(NodePath("SpxCamera2D")));
	REQUIRE(node);
	node->force_update_scroll();
	Rect2 rect = camera->get_global_camera_rect();
	sprites->set_position(id, Vector2(rect.position.x, -rect.get_center().y));
	CHECK(physics->check_touched_camera_boundary(id, BOUND_LEFT));
	CHECK((physics->check_touched_camera_boundaries(id) & BOUND_LEFT) != 0);
	CHECK(physics->check_nearest_touched_camera_boundary(id) == BOUND_LEFT);
	// Rotating a circle expands its transformed bounding box, but its radius
	// still reaches exactly five units to the left.
	sprites->set_trigger_circle(id, Vector2(), 5);
	sprites->set_rotation(id, Math_PI / 4);
	sprites->set_position(id, Vector2(-95, 0));
	CHECK_FALSE(physics->check_touched_stage_boundary(id, BOUND_LEFT));
	sprites->set_position(id, Vector2(-95.25, 0));
	CHECK(physics->check_touched_stage_boundaries(id) == BOUND_LEFT);
	// At 45 degrees the ellipse's horizontal radius is sqrt((10^2 + 5^2) / 2).
	sprites->set_scale(id, Vector2(2, 1));
	sprites->set_position(id, Vector2(-92, 0));
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	sprites->set_position(id, Vector2(-93, 0));
	CHECK(physics->check_touched_stage_boundaries(id) == BOUND_LEFT);
	sprites->get_sprite(id)->get_trigger()->set_shape(Ref<Shape2D>());
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	CHECK(physics->check_nearest_touched_stage_boundary(id) == 0);
	ERR_PRINT_OFF;
	CHECK(physics->check_touched_stage_boundaries(0) == 0);
	CHECK(physics->check_nearest_touched_stage_boundary(0) == 0);
	ERR_PRINT_ON;
}

TEST_CASE("[SceneTree][SPX] Rotated automatic edge queries follow the alpha silhouette") {
	TestSpx::EngineScene scene;
	auto *physics = scene.engine->get_physics();
	auto *sprites = scene.engine->get_sprite();
	scene.engine->get_camera()->set_camera_limit(SIDE_TOP, -180);
	const GdObj id = sprites->create_bare_sprite(Vector2(0, 157));
	sprites->set_auto_trigger_rect(id, Vector2(), Vector2(38, 38), 2);
	sprites->set_rotation(id, Math_PI / 4);

	// RGBA8 中 25/255 和 26/255 分别位于 0.1 两侧，只有圆内的像素应参与判定。
	Ref<Image> image = Image::create_empty(40, 40, false, Image::FORMAT_RGBA8);
	image->fill(Color(1, 1, 0, 25.0f / 255));
	for (int y = 0; y < 40; y++) {
		for (int x = 0; x < 40; x++) {
			if (Vector2(x + 0.5, y + 0.5).distance_to(Vector2(20, 20)) <= 20) {
				image->set_pixel(x, y, Color(1, 1, 0, 26.0f / 255));
			}
		}
	}
	Ref<ImageTexture> texture = SpxImageTexture::create_from_image(image);
	Ref<SpriteFrames> frames;
	frames.instantiate();
	frames->add_frame("default", texture);
	sprites->get_sprite(id)->get_anim2d()->set_sprite_frames(frames);

	// 中心离上边缘 23 像素。旋转 45° 后，触发器半高约 26.9，圆形轮廓半高约 20.5。
	// 此时只有低于阈值的边角越界，中心移到距边缘 20 像素处才应检测到圆形越界。
	CHECK(physics->check_nearest_touched_stage_boundary(id) == 0);
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	sprites->set_position(id, Vector2(0, 160));
	CHECK(physics->check_nearest_touched_stage_boundary(id) == BOUND_TOP);
	CHECK(physics->check_touched_stage_boundaries(id) == BOUND_TOP);

	// 原地替换为全透明图像后，同一纹理不能再沿用旧圆形的凸包。
	image->fill(Color(0, 0, 0, 0));
	SpxImageTexture::replace_image(texture, image);
	CHECK(physics->check_nearest_touched_stage_boundary(id) == 0);
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
}

TEST_CASE("[SceneTree][SPX] Automatic trigger padding is excluded from stage and camera edge queries") {
	TestSpx::EngineScene scene;
	auto *physics = scene.engine->get_physics();
	auto *camera = scene.engine->get_camera();
	auto *sprites = scene.engine->get_sprite();
	camera->set_camera_limit(SIDE_LEFT, -240);
	camera->set_camera_limit(SIDE_RIGHT, 240);
	camera->set_camera_limit(SIDE_TOP, -180);
	camera->set_camera_limit(SIDE_BOTTOM, 180);
	const GdObj grape = sprites->create_bare_sprite(Vector2(-200, 0));
	// The costume's left edge is half a pixel inside the stage at spawn.
	sprites->set_auto_trigger_rect(grape, Vector2(-19.5, -16), Vector2(42, 58), 2);
	CHECK(physics->check_touched_stage_boundaries(grape) == 0);
	CHECK(physics->check_nearest_touched_stage_boundary(grape) == 0);
	const GdObj other = sprites->create_bare_sprite(Vector2(-240, -16));
	sprites->set_trigger_rect(other, Vector2(), Vector2(0.5, 1));
	CHECK(sprites->check_collision(grape, other, true, true));

	sprites->set_position(grape, Vector2(-200.5, 0));
	CHECK_FALSE(physics->check_touched_stage_boundary(grape, BOUND_LEFT));
	CHECK(physics->check_nearest_touched_stage_boundary(grape) == BOUND_LEFT);
	sprites->set_position(grape, Vector2(-201, 0));
	CHECK(physics->check_touched_stage_boundaries(grape) == BOUND_LEFT);
	sprites->set_position(grape, Vector2(240, -137));
	CHECK(physics->check_touched_stage_boundaries(grape) == (BOUND_RIGHT | BOUND_BOTTOM));
	sprites->set_position(grape, Vector2(0, 250));
	CHECK(physics->check_touched_stage_boundaries(grape) == BOUND_TOP);

	auto *node = Object::cast_to<Camera2D>(scene.root->get_node(NodePath("SpxCamera2D")));
	REQUIRE(node);
	node->force_update_scroll();
	const Rect2 view = camera->get_global_camera_rect();
	sprites->set_position(grape, Vector2(view.position.x + 40, -view.get_center().y));
	CHECK_FALSE(physics->check_touched_camera_boundary(grape, BOUND_LEFT));
	sprites->set_position(grape, Vector2(view.position.x + 39, -view.get_center().y));
	CHECK((physics->check_touched_camera_boundaries(grape) & BOUND_LEFT) != 0);

	// At double size and 45 degrees the unpadded half-width is 14 / sqrt(2).
	sprites->set_auto_trigger_rect(grape, Vector2(), Vector2(24, 12), 4);
	sprites->set_rotation(grape, Math_PI / 4);
	sprites->set_position(grape, Vector2(-230, 0));
	CHECK(physics->check_touched_stage_boundaries(grape) == 0);

	// A fully transparent costume contributes only padding.
	sprites->set_auto_trigger_rect(grape, Vector2(), Vector2(2, 2), 2);
	sprites->set_position(grape, Vector2(-241, 0));
	CHECK(physics->check_touched_stage_boundaries(grape) == 0);

	// An explicit rectangle on the same trigger uses its full size.
	sprites->set_trigger_rect(grape, Vector2(), Vector2(2, 2));
	sprites->set_rotation(grape, 0);
	sprites->set_position(grape, Vector2(-239.5, 0));
	CHECK(physics->check_touched_stage_boundaries(grape) == BOUND_LEFT);
}

TEST_CASE("[SceneTree][SPX] Physics queries respect masks, exclusions and SPX coordinates") {
	TestSpx::EngineScene scene;
	auto *physics = scene.engine->get_physics();
	auto *sprites = scene.engine->get_sprite();
	GdObj id = sprites->create_bare_sprite(Vector2(20, 30));
	sprites->set_collider_rect(id, Vector2(), Vector2(10, 10));
	sprites->set_physics_mode(id, SpxSprite::STATIC);
	sprites->set_collision_layer(id, 4);
	sprites->set_trigger_layer(id, 0);
	// Authored Godot geometry participates in queries without an SPX sprite handle.
	auto *wall = memnew(StaticBody2D);
	wall->set_position(Vector2(20, -60));
	wall->set_collision_layer(4);
	auto *shape = memnew(CollisionShape2D);
	Ref<RectangleShape2D> rectangle;
	rectangle.instantiate();
	rectangle->set_size(Vector2(10, 10));
	shape->set_shape(rectangle);
	wall->add_child(shape);
	scene.root->add_child(wall);
	SceneTree::get_singleton()->flush_transform_notifications();
	PhysicsServer2D *server = PhysicsServer2D::get_singleton();
	server->sync();
	server->end_sync();
	server->step(1.0 / 60);
	server->sync();
	// Keep the server synchronized even if an assertion aborts this scope.
	struct SyncGuard {
		~SyncGuard() { PhysicsServer2D::get_singleton()->end_sync(); }
	} guard;
	CHECK(physics->raycast(Vector2(0, 30), Vector2(40, 30), 4) == id);
	CHECK(physics->raycast(Vector2(0, 30), Vector2(40, 30), 2) == 0);
	auto wall_hit = TestSpx::take_array(physics->raycast_with_details(Vector2(0, 60), Vector2(40, 60), nullptr, 4, false, true));
	REQUIRE(wall_hit);
	if (!wall_hit) {
		return;
	}
	REQUIRE(wall_hit->size == 6);
	if (wall_hit->size != 6) {
		return;
	}
	const auto *wall_values = SpxAbi::get_array<GdInt>(wall_hit.get(), 0);
	REQUIRE(wall_values);
	if (!wall_values) {
		return;
	}
	CHECK(wall_values[0] == 1);
	CHECK(wall_values[1] == 0);
	CHECK(wall_values[2] == 150000);
	CHECK(wall_values[3] == 600000);
	CHECK(physics->check_collision(Vector2(0, 60), Vector2(40, 60), 4, false, true));
	CHECK(physics->check_collision(Vector2(0, 30), Vector2(40, 30), 4, false, true));
	auto hit = TestSpx::take_array(physics->raycast_with_details(Vector2(0, 30), Vector2(40, 30), nullptr, 4, false, true));
	REQUIRE(hit->size == 6);
	const auto *values = SpxAbi::get_array<GdInt>(hit.get(), 0);
	REQUIRE(values);
	CHECK(values[0] == 1);
	CHECK(values[1] == id);
	CHECK(values[2] == 150000);
	CHECK(values[3] == 300000);
	CHECK(values[4] == -10000);
	CHECK(values[5] == 0);
	auto ignore = TestSpx::take_array(SpxAbi::create_array(GD_ARRAY_TYPE_GDOBJ, 1));
	SpxAbi::set_array(ignore.get(), 0, id);
	auto miss = TestSpx::take_array(physics->raycast_with_details(Vector2(0, 30), Vector2(40, 30), ignore.get(), 4, true, true));
	CHECK(SpxAbi::get_array<GdInt>(miss.get(), 0)[0] == 0);
	// An invalid handle is ignored, unlike a malformed exclusion buffer.
	SpxAbi::set_array(ignore.get(), 0, GdObj(0));
	ERR_PRINT_OFF;
	auto stale = TestSpx::take_array(physics->raycast_with_details(Vector2(0, 30), Vector2(40, 30), ignore.get(), 4, false, true));
	ERR_PRINT_ON;
	REQUIRE(stale);
	if (!stale) {
		return;
	}
	REQUIRE(stale->size == 6);
	if (stale->size != 6) {
		return;
	}
	const auto *stale_values = SpxAbi::get_array<GdInt>(stale.get(), 0);
	REQUIRE(stale_values);
	if (!stale_values) {
		return;
	}
	CHECK(stale_values[0] == 1);
	CHECK(stale_values[1] == id);
	// A malformed exclusion buffer must not silently become an unfiltered query.
	auto malformed = TestSpx::take_array(SpxAbi::create_array(GD_ARRAY_TYPE_FLOAT, 1));
	ERR_PRINT_OFF;
	auto rejected = TestSpx::take_array(physics->raycast_with_details(Vector2(0, 30), Vector2(40, 30), malformed.get(), 4, false, true));
	ERR_PRINT_ON;
	REQUIRE(rejected != nullptr);
	const auto *rejected_values = SpxAbi::get_array<GdInt>(rejected.get(), 0);
	REQUIRE(rejected_values);
	if (!rejected_values) {
		return;
	}
	CHECK(rejected_values[0] == 0);
	CHECK(physics->raycast(Vector2(0, 30), Vector2(40, 30), 4) == id);
	for (bool circle : { false, true }) {
		auto hits = TestSpx::take_array(circle ? physics->check_collision_circle(Vector2(20, 30), 2, 4) : physics->check_collision_rect(Vector2(20, 30), Vector2(4, 4), 4));
		REQUIRE(hits->size == 1);
		CHECK(SpxAbi::get_array<GdObj>(hits.get(), 0)[0] == id);
	}
	auto empty = TestSpx::take_array(physics->check_collision_circle(Vector2(200, 300), 2, 4));
	CHECK(empty->size == 0);
}

TEST_CASE("[SceneTree][SPX] Clearing collider geometry preserves pixel sensing without intercepting rays") {
	TestSpx::TempDirectory files("spx_clear_collider");
	files.write_png("solid.png", Vector2i(8, 8), Color(1, 0, 0, 1));
	const CharString texture = files.file("solid.png").utf8();
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *physics = scene.engine->get_physics();
	auto *sprites = scene.engine->get_sprite();
	const GdObj front = sprites->create_bare_sprite(Vector2(20, 0));
	const GdObj behind = sprites->create_bare_sprite(Vector2(60, 0));
	for (GdObj id : { front, behind }) {
		sprites->set_physics_mode(id, SpxSprite::STATIC);
		sprites->set_collision_layer(id, 4);
		sprites->set_trigger_layer(id, id == front ? 4 : 0);
		sprites->set_texture(id, texture.get_data());
	}
	auto ray_hit = [&]() -> GdObj {
		SceneTree::get_singleton()->flush_transform_notifications();
		PhysicsServer2D *server = PhysicsServer2D::get_singleton();
		server->sync();
		server->end_sync();
		server->step(1.0 / 60);
		server->sync();
		struct SyncGuard {
			~SyncGuard() { PhysicsServer2D::get_singleton()->end_sync(); }
		} guard;
		// Game.raycast includes areas. A residual trigger can hide the real body.
		auto hit = TestSpx::take_array(physics->raycast_with_details(Vector2(), Vector2(100, 0), nullptr, 4, true, true));
		REQUIRE(hit);
		if (!hit) {
			return 0;
		}
		REQUIRE(hit->size == 6);
		if (hit->size != 6) {
			return 0;
		}
		const GdInt *values = SpxAbi::get_array<GdInt>(hit.get(), 0);
		REQUIRE(values);
		if (!values) {
			return 0;
		}
		CHECK(values[0] == 1);
		return values[1];
	};

	bool trigger = false;
	SUBCASE("body") {}
	SUBCASE("trigger") { trigger = true; }
	sprites->clear_collider_shape(front, !trigger);
	for (bool authored : { false, true }) {
		if (authored) {
			if (trigger) {
				sprites->set_trigger_rect(front, Vector2(), Vector2(8, 8));
			} else {
				sprites->set_collider_rect(front, Vector2(), Vector2(8, 8));
			}
		}
		if (trigger) {
			sprites->set_trigger_enabled(front, false);
		} else {
			sprites->set_collision_enabled(front, false);
		}
		CHECK(ray_hit() == behind);
		if (trigger) {
			sprites->set_trigger_enabled(front, true);
		} else {
			sprites->set_collision_enabled(front, true);
		}
		CHECK(ray_hit() == (trigger ? 0 : front));
		sprites->clear_collider_shape(front, trigger);
		sprites->clear_collider_shape(front, trigger); // Idempotent, including default geometry.
		CHECK(sprites->get_sprite(front)->get_collider(trigger)->get_shape().is_null());
		CHECK(sprites->is_collision_enabled(front));
		CHECK(sprites->is_trigger_enabled(front));
		CHECK(ray_hit() == behind);
	}

	// Pixel notifications and queries do not depend on either physical shape.
	sprites->set_position(behind, Vector2(20, 0));
	sprites->set_trigger_layer(behind, 4);
	for (GdObj id : { front, behind }) {
		sprites->clear_collider_shape(id, true);
		sprites->clear_collider_shape(id, false);
		sprites->set_trigger_mask(id, 4);
	}
	static int enters = 0;
	enters = 0;
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) { ++enters; };
	sprites->on_update(0.016);
	CHECK(enters == 2);
	CHECK(sprites->check_collision_with_sprite(front, behind, 0.007, true));
	CHECK_FALSE(sprites->check_collision_with_sprite(front, behind, 0.007, false));
	sprites->set_trigger_enabled(front, false);
	sprites->on_update(0.016);
	CHECK(enters == 2);
	CHECK(sprites->check_collision_with_sprite(front, behind, 0.007, true));
	scene.engine->get_callbacks()->func_on_trigger_enter = [](GdObj, GdObj) {};
}

TEST_CASE("[SceneTree][SPX] Ground contact applies friction and consumes impulses once") {
	TestSpx::EngineScene scene;
	// Default pixel sensing does not disable solid-body response.
	CHECK(scene.engine->get_physics()->is_collision_by_pixel);
	auto *sprites = scene.engine->get_sprite();
	const GdObj floor = sprites->create_bare_sprite(Vector2(0, -20));
	sprites->set_collider_rect(floor, Vector2(), Vector2(256, 10));
	sprites->set_physics_mode(floor, SpxSprite::STATIC);
	const GdObj actor = sprites->create_bare_sprite(Vector2(0, -9.5));
	sprites->set_collider_rect(actor, Vector2(), Vector2(10, 10));
	auto *body = sprites->get_sprite(actor);
	REQUIRE(body);
	if (!body) {
		return;
	}
	// Trigger geometry is unnecessary for the floor's blocking contact.
	sprites->get_sprite(floor)->get_trigger()->set_shape(Ref<Shape2D>());
	body->get_trigger()->set_shape(Ref<Shape2D>());
	body->set_physics_mode(SpxSprite::DYNAMIC);
	body->set_mass(2);
	body->set_drag(0);
	body->set_friction(5);
	body->set_use_gravity(true);
	body->set_floor_snap_length(2);
	struct RestoreFriction {
		GdFloat value = SpxPhysicsDefine::get_global_friction();
		~RestoreFriction() { SpxPhysicsDefine::set_global_friction(value); }
	} restore;
	SpxPhysicsDefine::set_global_friction(1);
	auto *tree = SceneTree::get_singleton();
	auto *server = PhysicsServer2D::get_singleton();
	constexpr double delta = 0.1;
	auto synchronize = [&]() {
		tree->flush_transform_notifications();
		server->sync();
		server->end_sync();
		server->step(delta);
		server->sync();
	};
	synchronize();
	body->apply_floor_snap(); // Real collision query, not an injected floor flag.
	server->end_sync();
	REQUIRE(body->is_on_floor());
	if (!body->is_on_floor()) {
		return;
	}
	auto tick = [&]() {
		tree->process(delta); // move_and_slide also supports calls outside Main's physics loop.
		synchronize();
		tree->physics_process(delta);
		server->end_sync();
	};
	body->set_velocity(Vector2(10, 0));
	body->add_impulse(Vector2(4, 0));
	tick();
	CHECK(body->is_on_floor());
	CHECK(body->get_velocity().is_equal_approx(Vector2(11.5, 0)));
	tick();
	CHECK(body->get_velocity().is_equal_approx(Vector2(11, 0)));
	body->set_velocity(Vector2(0.25, 0));
	tick();
	CHECK(body->get_velocity() == Vector2()); // Friction cannot reverse motion.
	body->add_force(Vector2(20, 0));
	body->add_impulse(Vector2(4, 0));
	body->set_physics_mode(SpxSprite::STATIC);
	tick();
	body->set_physics_mode(SpxSprite::DYNAMIC);
	tick();
	CHECK(body->get_velocity() == Vector2());
}

TEST_CASE("[SceneTree][SPX] Global physics settings are shared by sprite physics") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_physics();
	const auto gravity = manager->get_global_gravity(), friction = manager->get_global_friction(), drag = manager->get_global_air_drag();
	manager->set_global_gravity(2.5);
	manager->set_global_friction(0.25);
	manager->set_global_air_drag(0.75);
	CHECK(SpxPhysicsDefine::get_global_gravity() == 2.5);
	CHECK(SpxPhysicsDefine::get_global_friction() == 0.25);
	CHECK(SpxPhysicsDefine::get_global_air_drag() == 0.75);
	manager->set_global_gravity(gravity);
	manager->set_global_friction(friction);
	manager->set_global_air_drag(drag);
	manager->set_collision_system_type(false);
	CHECK_FALSE(manager->is_collision_by_pixel);
	manager->set_collision_system_type(true);
	CHECK(manager->is_collision_by_pixel);
}
} // namespace TestSpxPhysicsMgr
#endif
