/**************************************************************************/
/*  test_spx_cloud_background.h                                           */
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
/* "Software"), to deal in the Software without restriction, including   */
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

#ifndef TEST_SPX_CLOUD_BACKGROUND_H
#define TEST_SPX_CLOUD_BACKGROUND_H

#include "../spx_cloud_background.h"
#include "scene/main/scene_tree.h"
#include "tests/test_macros.h"

namespace TestSpxCloudBackground {

TEST_CASE("[SceneTree][SPX] Cloud background exposes bounded contour settings") {
	SpxCloudBackground *cloud = memnew(SpxCloudBackground);
	SceneTree::get_singleton()->get_root()->add_child(cloud);
	cloud->set_size(Size2(240, 100));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}

	CHECK(cloud->get_mouse_filter() == Control::MOUSE_FILTER_IGNORE);
	CHECK(cloud->get_fill_color() == Color(1.0, 1.0, 1.0, 1.0));
	CHECK(cloud->get_outline_color() == Color(0.32, 0.34, 0.35, 1.0));
	CHECK(cloud->get_outline_width() == 1.0);
	CHECK(cloud->get_corner_radius() == 24.0);
	CHECK(cloud->get_bump_height() == 7.0);
	CHECK(cloud->get_bump_spacing() == 46.0);
	CHECK(cloud->get_hand_drawn_strength() == doctest::Approx(0.16));
	cloud->set_fill_color(cloud->get_fill_color());
	cloud->set_outline_color(cloud->get_outline_color());
	cloud->set_outline_width(cloud->get_outline_width());
	cloud->set_corner_radius(cloud->get_corner_radius());
	cloud->set_bump_height(cloud->get_bump_height());
	cloud->set_bump_spacing(cloud->get_bump_spacing());
	cloud->set_hand_drawn_strength(cloud->get_hand_drawn_strength());

	const Color fill(0.8, 0.9, 1.0, 1.0);
	const Color outline(0.1, 0.2, 0.3, 1.0);
	cloud->set_fill_color(fill);
	cloud->set_outline_color(outline);
	CHECK(cloud->get_fill_color() == fill);
	CHECK(cloud->get_outline_color() == outline);

	cloud->set_outline_width(-2.0);
	cloud->set_corner_radius(0.0);
	cloud->set_bump_height(-3.0);
	cloud->set_bump_spacing(2.0);
	cloud->set_hand_drawn_strength(2.0);
	CHECK(cloud->get_outline_width() == 0.0);
	CHECK(cloud->get_corner_radius() == 1.0);
	CHECK(cloud->get_bump_height() == 0.0);
	CHECK(cloud->get_bump_spacing() == 8.0);
	CHECK(cloud->get_hand_drawn_strength() == doctest::Approx(0.6));

	cloud->set_size(Size2(10, 0));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	cloud->set_size(Size2(1200, 300));
	cloud->set_size(Size2(240, 100));
	cloud->set_size(Size2(40, 30));
	cloud->set_size(Size2(1, 1));
	for (int i = 0; i < 3; ++i) {
		SceneTree::get_singleton()->process(0);
	}

	memdelete(cloud);
}

} // namespace TestSpxCloudBackground

#endif // TEST_SPX_CLOUD_BACKGROUND_H
