/**************************************************************************/
/*  spx_camera_mgr.cpp                                                    */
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

#include "spx_camera_mgr.h"

#include "scene/2d/camera_2d.h"
#include "scene/main/scene_tree.h"
#include "scene/main/window.h"

#include "spx_coordinate.h"

void SpxCameraMgr::on_awake() {
	camera_available = true;
	camera = nullptr;
	owns_camera = false;
	Node *current_scene = get_tree()->get_current_scene();
	TypedArray<Node> nodes;
	if (current_scene != nullptr) {
		nodes = current_scene->find_children("*", "Camera2D", true, false);
	}
	for (int i = 0; i < nodes.size(); i++) {
		Camera2D *found_camera = Object::cast_to<Camera2D>(nodes[i]);
		if (found_camera != nullptr) {
			camera = found_camera;
			break;
		}
	}

	if (camera == nullptr) {
		camera = memnew(Camera2D);
		owns_camera = true;
		camera->set_name("SpxCamera2D");
		get_spx_root()->add_child(camera);
	}
}

void SpxCameraMgr::on_scene_changed(Node *scene) {
	Camera2D *next_camera = nullptr;
	if (scene != nullptr) {
		auto nodes = scene->find_children("*", "Camera2D", true, false);
		for (int i = 0; i < nodes.size(); i++) {
			next_camera = Object::cast_to<Camera2D>(nodes[i]);
			if (next_camera != nullptr) {
				break;
			}
		}
	}

	if (next_camera) {
		if (owns_camera && camera != next_camera) {
			camera->queue_free();
		}
		camera = next_camera;
		owns_camera = false;
	} else if (!owns_camera) {
		camera = memnew(Camera2D);
		camera->set_name("SpxCamera2D");
		owns_camera = true;
		get_spx_root()->add_child(camera);
	}
	camera_available = true;
}

void SpxCameraMgr::on_destroy() {
	if (owns_camera && camera != nullptr) {
		camera->queue_free();
	}
	camera = nullptr;
	owns_camera = false;
}

void SpxCameraMgr::on_reset(int reset_code) {
	if (Camera2D *resolved = get_camera()) {
		resolved->set_position(Point2(0.0, 0.0));
	}
}

Camera2D *SpxCameraMgr::get_camera() {
	return camera_available ? camera : nullptr;
}

Vector2 SpxCameraMgr::get_global_mouse_position() {
	Camera2D *resolved = get_camera();
	return resolved && resolved->is_inside_tree() ? resolved->get_global_mouse_position() : Vector2();
}

GdVec2 SpxCameraMgr::get_camera_position() {
	Camera2D *resolved = get_camera();
	return resolved != nullptr ? godot_to_spx_vec2(resolved->get_position()) : GdVec2();
}

void SpxCameraMgr::set_camera_position(GdVec2 position) {
	if (Camera2D *resolved = get_camera()) {
		resolved->set_position(spx_to_godot_vec2(position));
	}
}

GdVec2 SpxCameraMgr::get_camera_zoom() {
	Camera2D *resolved = get_camera();
	return resolved != nullptr ? resolved->get_zoom() : GdVec2(1.0, 1.0);
}

void SpxCameraMgr::set_camera_zoom(GdVec2 size) {
	if (Camera2D *resolved = get_camera()) {
		resolved->set_zoom(size);
	}
}

GdRect2 SpxCameraMgr::get_viewport_rect() {
	Camera2D *resolved = get_camera();
	return resolved && resolved->is_inside_tree() ? resolved->get_viewport_rect() : GdRect2();
}

GdRect2 SpxCameraMgr::get_global_camera_rect() {
	Camera2D *resolved = get_camera();
	if (!resolved || !resolved->is_inside_tree()) {
		return GdRect2();
	}
	Viewport *vp = resolved->get_viewport();
	Transform2D screen_to_world = vp->get_canvas_transform().affine_inverse();

	Vector2 vp_size = vp->get_visible_rect().size;
	Vector2 tl = screen_to_world.xform(Vector2(0, 0));
	Vector2 br = screen_to_world.xform(vp_size);

	return Rect2(tl, br - tl);
}

GdRect2 SpxCameraMgr::get_stage_limits_rect() {
	Camera2D *resolved = get_camera();
	if (resolved == nullptr) {
		return Rect2();
	}

	real_t left = resolved->get_limit(SIDE_LEFT);
	real_t top = resolved->get_limit(SIDE_TOP);
	real_t right = resolved->get_limit(SIDE_RIGHT);
	real_t bottom = resolved->get_limit(SIDE_BOTTOM);

	return Rect2(left, top, right - left, bottom - top);
}

void SpxCameraMgr::set_camera_limit(GdInt side, GdInt limit) {
	if (Camera2D *resolved = get_camera()) {
		resolved->set_limit((Side)side, limit);
	}
}

void SpxCameraMgr::set_camera_smoothing(GdBool enabled) {
	if (Camera2D *resolved = get_camera()) {
		resolved->set_position_smoothing_enabled(enabled);
	}
}
