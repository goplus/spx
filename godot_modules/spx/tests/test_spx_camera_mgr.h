/**************************************************************************/
/*  test_spx_camera_mgr.h                                                 */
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

#ifndef TEST_SPX_CAMERA_MGR_H
#define TEST_SPX_CAMERA_MGR_H

#include "../spx_camera_mgr.h"
#include "../spx_physics_mgr.h"
#include "../spx_scene_mgr.h"
#include "../spx_sprite_mgr.h"
#include "scene/2d/camera_2d.h"
#include "spx_test_fixtures.h"

namespace TestSpxCameraMgr {

TEST_CASE("[SceneTree][SPX] Camera controls convert coordinates and preserve stage limits") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_camera();
	auto *camera = Object::cast_to<Camera2D>(scene.root->get_node(NodePath("SpxCamera2D")));
	REQUIRE(camera != nullptr);
	CHECK(manager->get_camera() == camera);
	manager->set_camera_position(Vector2(30, 40));
	CHECK(camera->get_position() == Vector2(30, -40));
	CHECK(Vector2(manager->get_camera_position()) == Vector2(30, 40));
	manager->set_camera_zoom(Vector2(2, 3));
	CHECK(camera->get_zoom() == Vector2(2, 3));
	CHECK(Vector2(manager->get_camera_zoom()) == Vector2(2, 3));
	manager->set_camera_limit(SIDE_LEFT, -100);
	manager->set_camera_limit(SIDE_TOP, -50);
	manager->set_camera_limit(SIDE_RIGHT, 300);
	manager->set_camera_limit(SIDE_BOTTOM, 200);
	CHECK(Rect2(manager->get_stage_limits_rect()) == Rect2(-100, -50, 400, 250));
	CHECK(camera->get_limit(SIDE_BOTTOM) == 200);
	manager->set_camera_smoothing(true);
	CHECK(camera->is_position_smoothing_enabled());
	manager->set_camera_smoothing(false);
	CHECK_FALSE(camera->is_position_smoothing_enabled());
	CHECK(Rect2(manager->get_viewport_rect()) == camera->get_viewport_rect());
	camera->force_update_scroll();
	const Rect2 world = manager->get_global_camera_rect();
	CHECK(world.size.is_equal_approx(camera->get_viewport_rect().size / Vector2(2, 3)));
	manager->on_reset(0);
	CHECK(Vector2(manager->get_camera_position()) == Vector2());
	CHECK(Vector2(manager->get_camera_zoom()) == Vector2(2, 3));
}

TEST_CASE("[SceneTree][SPX] Camera teardown releases its limits and tolerates reset") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_camera();
	manager->on_destroy();
	CHECK(manager->get_camera() == nullptr);
	CHECK(Rect2(manager->get_stage_limits_rect()) == Rect2());
	manager->on_reset(0);
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] CAM-01 self-owned camera survives scene switch reload and unload") {
	TestSpx::TempDirectory files("spx_camera_scene_switch");
	files.write("level.tscn", "[gd_scene format=3]\n[node name=\"Level\" type=\"Node2D\"]\n");
	TestSpx::EngineScene scene;
	auto *tree = SceneTree::get_singleton();
	auto *manager = scene.engine->get_camera();
	auto *camera = manager->get_camera();
	REQUIRE(camera != nullptr);
	const ObjectID camera_id = camera->get_instance_id();
	const CharString path = files.file("level.tscn").utf8();
	auto *scene_manager = scene.engine->get_scene();
	scene_manager->change_scene_to_file(path.get_data());
	CHECK(manager->get_camera() == nullptr);
	tree->process(0.0);
	scene.engine->on_update(0.0);
	CHECK(tree->get_current_scene() != nullptr);
	CHECK(ObjectDB::get_instance(camera_id) == camera);
	CHECK(manager->get_camera() == camera);
	REQUIRE(scene_manager->reload_current_scene() == OK);
	CHECK(manager->get_camera() == nullptr);
	tree->process(0.0);
	scene.engine->on_update(0.0);
	CHECK(ObjectDB::get_instance(camera_id) == camera);
	CHECK(manager->get_camera() == camera);
	scene_manager->unload_current_scene();
	CHECK(manager->get_camera() == camera);
	tree->process(0.0);
	CHECK(tree->get_current_scene() == nullptr);
	CHECK(ObjectDB::get_instance(camera_id) == camera);
	CHECK(manager->get_camera() == camera);
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] CAM-03 detached camera has no viewport") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_camera();
	auto *camera = manager->get_camera();
	REQUIRE(camera != nullptr);
	scene.root->remove_child(camera);
	CHECK(camera->get_viewport() == nullptr);
	CHECK(manager->get_global_mouse_position() == Vector2());
	// Godot's default limits are returned even though the camera has no viewport.
	CHECK(Rect2(manager->get_stage_limits_rect()) == Rect2(-10000000, -10000000, 20000000, 20000000));
	CHECK(manager->get_camera() == camera);
	CHECK(Rect2(manager->get_viewport_rect()) == Rect2());
	CHECK(Rect2(manager->get_global_camera_rect()) == Rect2());
	scene.root->add_child(camera);
	CHECK(camera->get_viewport() != nullptr);
	CHECK(manager->get_global_mouse_position() == camera->get_global_mouse_position());
	CHECK(manager->get_camera() == camera);
	CHECK(Rect2(manager->get_viewport_rect()) == camera->get_viewport_rect());
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] CAM-04 reset and destroy are idempotent") {
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_camera();
	manager->on_reset(0);
	manager->on_destroy();
	CHECK(manager->get_camera() == nullptr);
	manager->on_reset(0);
	manager->on_destroy();
	CHECK(manager->get_camera() == nullptr);
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] scene change keeps self-owned camera when new scene has no camera") {
	TestSpx::TempDirectory files("spx_camera_switch_keep");
	files.write("level.tscn", "[gd_scene format=3]\n[node name=\"Level\" type=\"Node2D\"]\n");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_camera();
	Camera2D *original = manager->get_camera();
	REQUIRE(original != nullptr);
	const CharString path = files.file("level.tscn").utf8();
	scene.engine->get_scene()->change_scene_to_file(path.get_data());
	SceneTree::get_singleton()->process(0.0);
	CHECK(manager->get_camera() == nullptr);
	scene.engine->on_update(0.0);
	CHECK(manager->get_camera() == original);
	CHECK(original->get_parent() == scene.root);
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] scene change replaces external camera with self-owned camera when new scene has no camera") {
	TestSpx::TempDirectory files("spx_camera_switch_external_none");
	files.write("level.tscn", "[gd_scene format=3]\n[node name=\"Level\" type=\"Node2D\"]\n");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_camera();
	manager->on_destroy();
	SceneTree::get_singleton()->process(0.0);
	Camera2D *external = memnew(Camera2D);
	scene.root->add_child(external);
	manager->on_scene_changed(scene.root);
	REQUIRE(manager->get_camera() == external);
	scene.engine->get_scene()->change_scene_to_file(files.file("level.tscn").utf8().get_data());
	SceneTree::get_singleton()->process(0.0);
	CHECK(manager->get_camera() == nullptr);
	scene.engine->on_update(0.0);
	CHECK(manager->get_camera() != external);
	CHECK(manager->get_camera()->get_name() == StringName("SpxCamera2D"));
	CHECK(manager->get_camera()->get_parent() == scene.root);
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] scene change replaces self-owned camera with new scene camera") {
	TestSpx::TempDirectory files("spx_camera_switch_owned_camera");
	files.write("level.tscn", "[gd_scene format=3]\n[node name=\"Level\" type=\"Node2D\"]\n[node name=\"Camera\" type=\"Camera2D\" parent=\".\"]\n");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_camera();
	Camera2D *original = manager->get_camera();
	scene.engine->get_scene()->change_scene_to_file(files.file("level.tscn").utf8().get_data());
	SceneTree::get_singleton()->process(0.0);
	Camera2D *next = Object::cast_to<Camera2D>(SceneTree::get_singleton()->get_current_scene()->get_node(NodePath("Camera")));
	CHECK(manager->get_camera() == nullptr);
	scene.engine->on_update(0.0);
	CHECK(manager->get_camera() == next);
	CHECK(manager->get_camera() != original);
	CHECK(next->get_parent() == SceneTree::get_singleton()->get_current_scene());
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] scene change replaces external camera with new scene camera") {
	TestSpx::TempDirectory files("spx_camera_switch_external_camera");
	files.write("level.tscn", "[gd_scene format=3]\n[node name=\"Level\" type=\"Node2D\"]\n[node name=\"Camera\" type=\"Camera2D\" parent=\".\"]\n");
	TestSpx::EngineScene scene;
	auto *manager = scene.engine->get_camera();
	manager->on_destroy();
	SceneTree::get_singleton()->process(0.0);
	Camera2D *external = memnew(Camera2D);
	scene.root->add_child(external);
	manager->on_scene_changed(scene.root);
	REQUIRE(manager->get_camera() == external);
	scene.engine->get_scene()->change_scene_to_file(files.file("level.tscn").utf8().get_data());
	SceneTree::get_singleton()->process(0.0);
	Camera2D *next = Object::cast_to<Camera2D>(SceneTree::get_singleton()->get_current_scene()->get_node(NodePath("Camera")));
	CHECK(manager->get_camera() == nullptr);
	scene.engine->on_update(0.0);
	CHECK(manager->get_camera() == next);
	CHECK(next->get_parent() == SceneTree::get_singleton()->get_current_scene());
	CHECK_FALSE(external->is_queued_for_deletion());
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] Failed and overlapping scene requests preserve camera availability") {
	TestSpx::TempDirectory files("spx_camera_pending");
	files.write("level.tscn", "[gd_scene format=3]\n[node name=\"Level\" type=\"Node2D\"]\n");
	const auto missing = files.file("missing.tscn").utf8();
	const auto path = files.file("level.tscn").utf8();
	TestSpx::EngineScene scene;
	auto *scenes = scene.engine->get_scene();
	auto *manager = scene.engine->get_camera();
	auto *original = manager->get_camera();
	REQUIRE(original);
	manager->set_camera_position(Vector2(7, 9));
	manager->set_camera_zoom(Vector2(2, 3));
	manager->set_camera_limit(SIDE_LEFT, -100);
	manager->set_camera_smoothing(true);
	ERR_PRINT_OFF;
	scenes->change_scene_to_file(missing.get_data());
	const auto reload_error = scenes->reload_current_scene();
	ERR_PRINT_ON;
	CHECK(reload_error == ERR_UNCONFIGURED);
	CHECK(manager->get_camera() == original);

	auto *sprites = scene.engine->get_sprite();
	auto *physics = scene.engine->get_physics();
	physics->set_collision_system_type(false);
	const GdObj id = sprites->create_bare_sprite(Vector2());
	sprites->set_trigger_rect(id, Vector2(), Vector2(10, 10));
	scenes->change_scene_to_file(path.get_data());
	CHECK(manager->get_camera() == nullptr);
	ERR_PRINT_OFF;
	scenes->change_scene_to_file(missing.get_data());
	ERR_PRINT_ON;
	scenes->unload_current_scene();
	scene.engine->on_update(0.0);
	CHECK(manager->get_camera() == nullptr);
	CHECK(manager->get_global_mouse_position() == Vector2());
	CHECK(Rect2(manager->get_viewport_rect()) == Rect2());
	manager->set_camera_position(Vector2(12, 13));
	manager->set_camera_zoom(Vector2(4, 5));
	manager->set_camera_limit(SIDE_LEFT, -200);
	manager->set_camera_smoothing(false);
	manager->on_reset(0);
	CHECK(Vector2(manager->get_camera_position()) == Vector2());
	CHECK(Vector2(manager->get_camera_zoom()) == Vector2(1, 1));
	CHECK(Rect2(manager->get_global_camera_rect()) == Rect2());
	CHECK(physics->check_touched_stage_boundaries(id) == 0);
	CHECK(physics->check_nearest_touched_camera_boundary(id) == 0);

	scenes->change_scene_to_file(path.get_data());
	SceneTree::get_singleton()->process(0.0);
	scene.engine->on_update(0.0);
	CHECK(Vector2(manager->get_camera_position()) == Vector2(7, 9));
	CHECK(Vector2(manager->get_camera_zoom()) == Vector2(2, 3));
	REQUIRE(manager->get_camera() == original);
	CHECK(original->get_limit(SIDE_LEFT) == -100);
	CHECK(original->is_position_smoothing_enabled());
}

TEST_CASE("[SceneTree][SPX][CameraBaseline] Authored camera stays hidden through reload and is replaced immediately on unload") {
	TestSpx::TempDirectory files("spx_camera_reload");
	files.write("level.tscn", "[gd_scene format=3]\n[node name=\"Level\" type=\"Node2D\"]\n[node name=\"Camera\" type=\"Camera2D\" parent=\".\"]\n");
	TestSpx::EngineScene scene;
	auto *tree = SceneTree::get_singleton();
	auto *manager = scene.engine->get_camera();
	auto *scenes = scene.engine->get_scene();
	scenes->change_scene_to_file(files.file("level.tscn").utf8().get_data());
	tree->process(0.0);
	scene.engine->on_update(0.0);
	REQUIRE(tree->get_current_scene());
	REQUIRE(manager->get_camera() == tree->get_current_scene()->get_node(NodePath("Camera")));
	REQUIRE(scenes->reload_current_scene() == OK);
	scene.engine->on_update(0.0);
	CHECK(manager->get_camera() == nullptr);
	tree->process(0.0);
	CHECK(manager->get_camera() == nullptr);
	manager->on_reset(0);
	CHECK(Rect2(manager->get_stage_limits_rect()) == Rect2());
	scene.engine->on_update(0.0);
	REQUIRE(tree->get_current_scene());
	REQUIRE(manager->get_camera() == tree->get_current_scene()->get_node(NodePath("Camera")));
	scenes->unload_current_scene();
	REQUIRE(manager->get_camera());
	auto *owned = manager->get_camera();
	CHECK(owned->get_parent() == scene.root);
	scene.engine->on_update(0.0);
	CHECK(manager->get_camera() == owned);
}

} // namespace TestSpxCameraMgr

#endif // TEST_SPX_CAMERA_MGR_H
