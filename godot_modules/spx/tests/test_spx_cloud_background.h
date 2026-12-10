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

#ifndef TEST_SPX_CLOUD_BACKGROUND_H
#define TEST_SPX_CLOUD_BACKGROUND_H

#include "../spx_cloud_background.h"
#include "scene/main/scene_tree.h"
#include "tests/test_macros.h"

namespace TestSpxCloudBackground {

static bool contour_contains(const Vector<Point2> &p_contour,
		const Point2 &p_point) {
	for (const Point2 &point : p_contour) {
		if (point.is_equal_approx(p_point)) {
			return true;
		}
	}
	return false;
}

TEST_CASE("[SceneTree][SPX] Cloud background tiles edges and preserves corners") {
	SpxCloudBackground *empty_cloud = memnew(SpxCloudBackground);
	SceneTree::get_singleton()->get_root()->add_child(empty_cloud);
	empty_cloud->queue_redraw();
	SceneTree::get_singleton()->process(0);

	SpxCloudBackground *cloud = memnew(SpxCloudBackground);
	SceneTree::get_singleton()->get_root()->add_child(cloud);
	cloud->set_size(Size2(144, 104));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}

	CHECK(cloud->get_mouse_filter() == Control::MOUSE_FILTER_IGNORE);
	CHECK(cloud->get_fill_color() == spx_bubble_style::default_fill_color());
	CHECK(cloud->get_outline_color() == spx_bubble_style::default_outline_color());
	CHECK(cloud->get_outline_width() == spx_bubble_style::DEFAULT_OUTLINE_WIDTH);
	CHECK(cloud->get_horizontal_edge_tile_count() == 1);
	CHECK(cloud->get_vertical_edge_tile_count() == 1);
	CHECK(contour_contains(cloud->get_contour(), Point2(32, 11)));
	CHECK(contour_contains(cloud->get_contour(), Point2(11, 30)));
	CHECK(contour_contains(cloud->get_contour(), Point2(11, 74)));
	CHECK(contour_contains(cloud->get_contour(), Point2(32, 93)));

	cloud->set_size(Size2(193, 104));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 2);
	cloud->set_size(Size2(191, 104));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 2);
	cloud->set_size(Size2(175, 104));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 1);

	cloud->set_fill_color(cloud->get_fill_color());
	cloud->set_outline_color(cloud->get_outline_color());
	cloud->set_outline_width(cloud->get_outline_width());

	const Color fill(0.8, 0.9, 1.0, 1.0);
	const Color outline(0.1, 0.2, 0.3, 1.0);
	cloud->set_fill_color(fill);
	cloud->set_outline_color(outline);
	CHECK(cloud->get_fill_color() == fill);
	CHECK(cloud->get_outline_color() == outline);

	cloud->set_outline_width(-2.0);
	CHECK(cloud->get_outline_width() == 0.0);

	cloud->set_size(Size2(304, 104));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 3);
	CHECK(cloud->get_vertical_edge_tile_count() == 1);
	CHECK(contour_contains(cloud->get_contour(), Point2(32, 11)));
	CHECK(contour_contains(cloud->get_contour(), Point2(11, 30)));

	cloud->set_size(Size2(304, 236));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 3);
	CHECK(cloud->get_vertical_edge_tile_count() == 4);
	CHECK(contour_contains(cloud->get_contour(), Point2(32, 11)));
	CHECK(contour_contains(cloud->get_contour(), Point2(11, 30)));

	cloud->set_size(Size2(144, 104));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 1);
	CHECK(cloud->get_vertical_edge_tile_count() == 1);

	cloud->set_size(Size2(100, 40));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 1);
	CHECK(cloud->get_vertical_edge_tile_count() == 1);

	cloud->set_size(Size2(3000, 104));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 32);
	cloud->set_size(Size2(3100, 104));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_horizontal_edge_tile_count() == 32);

	cloud->set_size(Size2(10, 0));
	cloud->set_size(Size2(40, 30));
	cloud->set_size(Size2(1, 1));
	for (int i = 0; i < 3; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(cloud->get_contour().size() >= 3);

	memdelete(empty_cloud);
	memdelete(cloud);
}

} // namespace TestSpxCloudBackground

#endif // TEST_SPX_CLOUD_BACKGROUND_H
