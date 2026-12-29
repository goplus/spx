/**************************************************************************/
/*  spx_platform_mgr.cpp                                                  */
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

#include "spx_platform_mgr.h"

#include "core/config/engine.h"
#include "core/os/thread.h"
#include "scene/main/window.h"

#include "spx.h"
#include "spx_camera_mgr.h"
#include "spx_engine.h"

#ifdef WEB_ENABLED
#include "web/spx_web_bridge.h"
#endif

#ifdef MACOS_ENABLED
static Size2i _spx_scale_window_size_for_macos(const Size2i &p_size) {
	const float scale = DisplayServer::get_singleton()->screen_get_max_scale();
	return Size2i((Vector2(p_size) * scale).round());
}

static Size2i _spx_unscale_window_size_for_macos(const Size2i &p_size) {
	const float scale = DisplayServer::get_singleton()->screen_get_max_scale();
	return Size2i((Vector2(p_size) / scale).round());
}
#endif

void SpxPlatformMgr::on_awake() {
	persistent_data_dir = ::OS::get_singleton()->get_user_data_dir();
}

void SpxPlatformMgr::on_reset(int reset_code) {
	window_size_uses_content_scale = false;
	set_stage_metrics(Vector2(480, 360), 1);
	set_stretch(false, 0, 0);
}

void SpxPlatformMgr::_set_persistent_data_dir(String path) {
	persistent_data_dir = path;
}

String SpxPlatformMgr::_get_persistent_data_dir() {
	return persistent_data_dir;
}

void SpxPlatformMgr::set_stage_metrics(GdVec2 logical_size, GdFloat window_scale) {
	logical_stage_size = logical_size;
	stage_window_scale = window_scale > 0 ? window_scale : 1;
}

void SpxPlatformMgr::set_stretch(GdBool enabled, GdInt content_width, GdInt content_height) {
	auto root = get_root();
	if (root == nullptr) {
		return;
	}

	auto target_mode = enabled ? Window::CONTENT_SCALE_MODE_CANVAS_ITEMS : Window::CONTENT_SCALE_MODE_DISABLED;
	if (root->get_content_scale_mode() != target_mode) {
		root->set_content_scale_mode(target_mode);
	}

#ifdef WEB_ENABLED
	if (enabled) {
		// The caller has already applied window and device scaling.
		root->set_content_scale_size(Size2i(content_width, content_height));
	}
#endif
	auto target_aspect = enabled ? Window::CONTENT_SCALE_ASPECT_KEEP : Window::CONTENT_SCALE_ASPECT_IGNORE;
	if (root->get_content_scale_aspect() != target_aspect) {
		root->set_content_scale_aspect(target_aspect);
	}
}

void SpxPlatformMgr::set_window_position(GdVec2 pos) {
	DisplayServer::get_singleton()->window_set_position(Size2i(pos.x, pos.y));
}
GdVec2 SpxPlatformMgr::get_window_position() {
	auto pos = DisplayServer::get_singleton()->window_get_position();
	return GdVec2(pos.x, pos.y);
}
void SpxPlatformMgr::set_window_size(GdInt width, GdInt height, GdBool with_content_scale) {
	if (with_content_scale) {
		get_root()->set_content_scale_size(Size2i(width, height));
	}

	window_size_uses_content_scale = with_content_scale;

	Size2i window_size(width, height);
#ifdef MACOS_ENABLED
	if (window_size_uses_content_scale) {
		// Godot's macOS backend normalizes window sizes by the global max display
		// scale. SPX callers pass logical window dimensions, so convert explicitly
		// to keep the visible window size stable on HiDPI displays.
		window_size = _spx_scale_window_size_for_macos(window_size);
	}
#endif

	get_root()->set_size(window_size);
}

GdVec2 SpxPlatformMgr::get_window_size() {
#ifdef WEB_ENABLED
	auto size = spx_web_get_window_size();
#else
	auto size = DisplayServer::get_singleton()->window_get_size();
#endif
#ifdef MACOS_ENABLED
	if (window_size_uses_content_scale) {
		size = _spx_unscale_window_size_for_macos(size);
	}
#endif
	return GdVec2(size.x, size.y);
}

void SpxPlatformMgr::set_window_title(GdString title) {
	DisplayServer::get_singleton()->window_set_title(SpxStr(title));
}

GdString SpxPlatformMgr::get_window_title() {
	String title = "";
	return SpxReturnStr(title);
}

void SpxPlatformMgr::set_window_fullscreen(GdBool enable) {
	auto mode = enable ? DisplayServer::WINDOW_MODE_FULLSCREEN : DisplayServer::WINDOW_MODE_WINDOWED;
	DisplayServer::get_singleton()->window_set_mode(mode);
}

GdBool SpxPlatformMgr::is_window_fullscreen() {
	return get_root()->get_mode() == Window::MODE_FULLSCREEN;
}

void SpxPlatformMgr::set_debug_mode(GdBool enable) {
	Spx::set_debug_mode(enable);
}

GdBool SpxPlatformMgr::is_debug_mode() {
	return Spx::is_debug_mode();
}

GdBool SpxPlatformMgr::is_main_thread() {
	return Thread::is_main_thread();
}

GdFloat SpxPlatformMgr::get_time_scale() {
	return Engine::get_singleton()->get_time_scale();
}

void SpxPlatformMgr::set_time_scale(GdFloat time_scale) {
	Engine::get_singleton()->set_time_scale(time_scale);
}

GdInt SpxPlatformMgr::get_max_fps() {
	return Engine::get_singleton()->get_max_fps();
}

void SpxPlatformMgr::set_max_fps(GdInt fps) {
	Engine::get_singleton()->set_max_fps(fps);
}

GdString SpxPlatformMgr::get_persistent_data_dir() {
	auto value = _get_persistent_data_dir();
	return SpxReturnStr(value);
}

void SpxPlatformMgr::set_persistent_data_dir(GdString path) {
	auto path_str = SpxStr(path);
	_set_persistent_data_dir(path_str);
}

GdBool SpxPlatformMgr::is_in_persistent_data_dir(GdString path) {
	auto path_str = SpxStr(path);
	return path_str.begins_with(persistent_data_dir);
}
