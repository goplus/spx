/**************************************************************************/
/*  test_spx_think_tail.h                                                 */
/**************************************************************************/
/*                         This file is part of:                          */
/*                             GODOT ENGINE                               */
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

#ifndef TEST_SPX_THINK_TAIL_H
#define TEST_SPX_THINK_TAIL_H

#include "../spx_think_tail.h"
#include "scene/main/scene_tree.h"
#include "tests/test_macros.h"

namespace TestSpxThinkTail {

TEST_CASE("[SceneTree][SPX] Think tail keeps ellipse aspect ratios while mirroring") {
	SpxThinkTail *tail = memnew(SpxThinkTail);
	SceneTree::get_singleton()->get_root()->add_child(tail);
	tail->set_size(Size2(200, 100));
	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}

	CHECK(tail->get_mouse_filter() == Control::MOUSE_FILTER_IGNORE);
	CHECK(tail->get_minimum_size() == Size2(67, 43));
	CHECK(tail->get_fill_color() == spx_bubble_style::default_fill_color());
	CHECK(tail->get_outline_color() == spx_bubble_style::default_outline_color());
	CHECK(tail->get_outline_width() == spx_bubble_style::DEFAULT_OUTLINE_WIDTH);
	CHECK_FALSE(tail->is_mirrored());
	CHECK(tail->get_body_ellipse_center() == Vector2(15, 13));
	CHECK(tail->get_sprite_ellipse_center() == Vector2(53, 33));
	CHECK(tail->get_body_ellipse_radii() == Vector2(15, 11));
	CHECK(tail->get_sprite_ellipse_radii() == Vector2(11, 8));

	tail->set_fill_color(tail->get_fill_color());
	tail->set_outline_color(tail->get_outline_color());
	tail->set_outline_width(tail->get_outline_width());
	tail->set_mirrored(false);

	const Color fill(0.8, 0.9, 1.0, 1.0);
	const Color outline(0.1, 0.2, 0.3, 1.0);
	tail->set_fill_color(fill);
	tail->set_outline_color(outline);
	tail->set_outline_width(-2.0);
	tail->set_mirrored(true);
	CHECK(tail->get_fill_color() == fill);
	CHECK(tail->get_outline_color() == outline);
	CHECK(tail->get_outline_width() == 0.0);
	CHECK(tail->is_mirrored());
	CHECK(tail->get_body_ellipse_center() == Vector2(52, 13));
	CHECK(tail->get_sprite_ellipse_center() == Vector2(14, 33));
	CHECK(tail->get_body_ellipse_radii() == Vector2(15, 11));
	CHECK(tail->get_sprite_ellipse_radii() == Vector2(11, 8));

	for (int i = 0; i < 2; ++i) {
		SceneTree::get_singleton()->process(0);
	}
	memdelete(tail);
}

} // namespace TestSpxThinkTail

#endif // TEST_SPX_THINK_TAIL_H
