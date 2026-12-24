/**************************************************************************/
/*  spx_camera_mgr.h                                                      */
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

#ifndef SPX_CAMERA_MGR_H
#define SPX_CAMERA_MGR_H

#include "gdextension_spx_ext.h"
#include "spx_manager.h"

class Camera2D;
class Node;

class SpxCameraMgr : public SpxManager {
private:
	Camera2D *camera = nullptr;
	bool owns_camera = false;
	bool camera_available = true;

public:
	void on_awake() override;
	void on_destroy() override;
	void on_reset(int reset_code) override;
	void on_scene_changed(Node *scene);
	bool is_camera_available() const { return camera_available; }
	void set_camera_available(bool available) { camera_available = available; }
	Camera2D *get_camera();
	Vector2 get_global_mouse_position();

public:
	SPX_BIND GdVec2 get_camera_position();
	SPX_BIND void set_camera_position(GdVec2 position);
	SPX_BIND GdVec2 get_camera_zoom();
	SPX_BIND void set_camera_zoom(GdVec2 size);
	SPX_BIND GdRect2 get_viewport_rect();
	SPX_BIND GdRect2 get_global_camera_rect();
	SPX_BIND GdRect2 get_stage_limits_rect();
	SPX_BIND void set_camera_limit(GdInt side, GdInt limit);
	SPX_BIND void set_camera_smoothing(GdBool enabled);
};

#endif // SPX_CAMERA_MGR_H
