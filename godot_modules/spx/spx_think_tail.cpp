/**************************************************************************/
/*  spx_think_tail.cpp                                                    */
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

#include "spx_think_tail.h"

SpxThinkTail::SpxThinkTail() {
	set_mouse_filter(Control::MOUSE_FILTER_IGNORE);
}

SpxThinkTail::~SpxThinkTail() {}

void SpxThinkTail::_bind_methods() {
	ClassDB::bind_method(D_METHOD("set_fill_color", "color"),
			&SpxThinkTail::set_fill_color);
	ClassDB::bind_method(D_METHOD("get_fill_color"),
			&SpxThinkTail::get_fill_color);
	ADD_PROPERTY(PropertyInfo(Variant::COLOR, "fill_color"),
			"set_fill_color", "get_fill_color");

	ClassDB::bind_method(D_METHOD("set_outline_color", "color"),
			&SpxThinkTail::set_outline_color);
	ClassDB::bind_method(D_METHOD("get_outline_color"),
			&SpxThinkTail::get_outline_color);
	ADD_PROPERTY(PropertyInfo(Variant::COLOR, "outline_color"),
			"set_outline_color", "get_outline_color");

	ClassDB::bind_method(D_METHOD("set_outline_width", "width"),
			&SpxThinkTail::set_outline_width);
	ClassDB::bind_method(D_METHOD("get_outline_width"),
			&SpxThinkTail::get_outline_width);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "outline_width",
					 PROPERTY_HINT_RANGE,
					 "0,16,0.25,or_greater,suffix:px"),
			"set_outline_width", "get_outline_width");

	ClassDB::bind_method(D_METHOD("set_mirrored", "mirrored"),
			&SpxThinkTail::set_mirrored);
	ClassDB::bind_method(D_METHOD("is_mirrored"),
			&SpxThinkTail::is_mirrored);
	ADD_PROPERTY(PropertyInfo(Variant::BOOL, "mirrored"),
			"set_mirrored", "is_mirrored");
}

void SpxThinkTail::_notification(int p_what) {
	if (p_what != NOTIFICATION_DRAW) {
		return;
	}

	draw_tail_ellipse(get_body_ellipse_center(), get_body_ellipse_radii());
	draw_tail_ellipse(get_sprite_ellipse_center(), get_sprite_ellipse_radii());
}

Size2 SpxThinkTail::get_minimum_size() const {
	return Size2(TAIL_WIDTH, TAIL_HEIGHT);
}

Vector2 SpxThinkTail::mirror_center(const Vector2 &p_center) const {
	return mirrored ? Vector2(TAIL_WIDTH - p_center.x, p_center.y) : p_center;
}

void SpxThinkTail::draw_tail_ellipse(const Vector2 &p_center,
		const Vector2 &p_radii) {
	PackedVector2Array points;
	points.resize(ELLIPSE_SEGMENTS);
	for (int i = 0; i < ELLIPSE_SEGMENTS; ++i) {
		const real_t angle = Math_TAU * i / ELLIPSE_SEGMENTS;
		const Vector2 offset(Math::cos(angle) * p_radii.x,
				Math::sin(angle) * p_radii.y);
		points.set(i, p_center + offset);
	}
	draw_colored_polygon(points, fill_color);

	if (outline_width_pixels <= CMP_EPSILON) {
		return;
	}

	points.push_back(points[0]);
	draw_polyline(points, outline_color, outline_width_pixels, true);
}

void SpxThinkTail::set_fill_color(const Color &p_color) {
	if (fill_color == p_color) {
		return;
	}
	fill_color = p_color;
	queue_redraw();
}

Color SpxThinkTail::get_fill_color() const {
	return fill_color;
}

void SpxThinkTail::set_outline_color(const Color &p_color) {
	if (outline_color == p_color) {
		return;
	}
	outline_color = p_color;
	queue_redraw();
}

Color SpxThinkTail::get_outline_color() const {
	return outline_color;
}

void SpxThinkTail::set_outline_width(real_t p_width) {
	const real_t width = MAX((real_t)0.0, p_width);
	if (Math::is_equal_approx(outline_width_pixels, width)) {
		return;
	}
	outline_width_pixels = width;
	queue_redraw();
}

real_t SpxThinkTail::get_outline_width() const {
	return outline_width_pixels;
}

void SpxThinkTail::set_mirrored(bool p_mirrored) {
	if (mirrored == p_mirrored) {
		return;
	}
	mirrored = p_mirrored;
	queue_redraw();
}

bool SpxThinkTail::is_mirrored() const {
	return mirrored;
}

Vector2 SpxThinkTail::get_body_ellipse_center() const {
	return mirror_center(Vector2(15.0, 13.0));
}

Vector2 SpxThinkTail::get_sprite_ellipse_center() const {
	return mirror_center(Vector2(53.0, 33.0));
}

Vector2 SpxThinkTail::get_body_ellipse_radii() const {
	return Vector2(BODY_ELLIPSE_RADIUS_X, BODY_ELLIPSE_RADIUS_Y);
}

Vector2 SpxThinkTail::get_sprite_ellipse_radii() const {
	return Vector2(SPRITE_ELLIPSE_RADIUS_X, SPRITE_ELLIPSE_RADIUS_Y);
}
