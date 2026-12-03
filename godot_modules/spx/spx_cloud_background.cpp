/**************************************************************************/
/*  spx_cloud_background.cpp                                              */
/**************************************************************************/
/*                         This file is part of:                          */
/*                             GODOT ENGINE                               */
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

#include "spx_cloud_background.h"

namespace {

constexpr int MIN_LOBE_COUNT = 8;
constexpr int MAX_LOBE_COUNT = 32;
constexpr real_t CONTOUR_SAMPLE_SPACING = 2.0;
constexpr real_t LOBE_GROW_THRESHOLD = 1.20;
constexpr real_t LOBE_SHRINK_THRESHOLD = 0.80;

struct PerimeterSample {
	Vector2 position;
	Vector2 outward_normal;
};

struct RoundedRectMetrics {
	Vector2 half_size;
	real_t radius = 1.0;
	real_t horizontal_length = 0.0;
	real_t vertical_length = 0.0;
	real_t arc_length = 0.0;
	real_t perimeter = 0.0;
};

PerimeterSample sample_rounded_rect(real_t p_distance,
		const RoundedRectMetrics &p_metrics) {
	real_t distance = p_distance;
	const real_t half_x = p_metrics.half_size.x;
	const real_t half_y = p_metrics.half_size.y;
	const real_t radius = p_metrics.radius;

	if (distance < p_metrics.horizontal_length) {
		const real_t ratio = distance / MAX(p_metrics.horizontal_length, CMP_EPSILON);
		return {
			Vector2(Math::lerp(-half_x + radius, half_x - radius, ratio),
					-half_y),
			Vector2(0.0, -1.0),
		};
	}
	distance -= p_metrics.horizontal_length;

	if (distance < p_metrics.arc_length) {
		const real_t angle = -Math_PI * 0.5 + distance / radius;
		const Vector2 normal(Math::cos(angle), Math::sin(angle));
		return {
			Vector2(half_x - radius, -half_y + radius) + normal * radius,
			normal,
		};
	}
	distance -= p_metrics.arc_length;

	if (distance < p_metrics.vertical_length) {
		const real_t ratio = distance / MAX(p_metrics.vertical_length, CMP_EPSILON);
		return {
			Vector2(half_x,
					Math::lerp(-half_y + radius, half_y - radius, ratio)),
			Vector2(1.0, 0.0),
		};
	}
	distance -= p_metrics.vertical_length;

	if (distance < p_metrics.arc_length) {
		const real_t angle = distance / radius;
		const Vector2 normal(Math::cos(angle), Math::sin(angle));
		return {
			Vector2(half_x - radius, half_y - radius) + normal * radius,
			normal,
		};
	}
	distance -= p_metrics.arc_length;

	if (distance < p_metrics.horizontal_length) {
		const real_t ratio = distance / MAX(p_metrics.horizontal_length, CMP_EPSILON);
		return {
			Vector2(Math::lerp(half_x - radius, -half_x + radius, ratio),
					half_y),
			Vector2(0.0, 1.0),
		};
	}
	distance -= p_metrics.horizontal_length;

	if (distance < p_metrics.arc_length) {
		const real_t angle = Math_PI * 0.5 + distance / radius;
		const Vector2 normal(Math::cos(angle), Math::sin(angle));
		return {
			Vector2(-half_x + radius, half_y - radius) + normal * radius,
			normal,
		};
	}
	distance -= p_metrics.arc_length;

	if (distance < p_metrics.vertical_length) {
		const real_t ratio = distance / MAX(p_metrics.vertical_length, CMP_EPSILON);
		return {
			Vector2(-half_x,
					Math::lerp(half_y - radius, -half_y + radius, ratio)),
			Vector2(-1.0, 0.0),
		};
	}
	distance -= p_metrics.vertical_length;

	const real_t angle = Math_PI +
			MIN(distance, p_metrics.arc_length) / radius;
	const Vector2 normal(Math::cos(angle), Math::sin(angle));
	return {
		Vector2(-half_x + radius, -half_y + radius) + normal * radius,
		normal,
	};
}

} // namespace

SpxCloudBackground::SpxCloudBackground() {
	set_mouse_filter(Control::MOUSE_FILTER_IGNORE);
}

SpxCloudBackground::~SpxCloudBackground() {}

void SpxCloudBackground::_bind_methods() {
	ClassDB::bind_method(D_METHOD("set_fill_color", "color"),
			&SpxCloudBackground::set_fill_color);
	ClassDB::bind_method(D_METHOD("get_fill_color"),
			&SpxCloudBackground::get_fill_color);
	ADD_PROPERTY(PropertyInfo(Variant::COLOR, "fill_color"),
			"set_fill_color", "get_fill_color");

	ClassDB::bind_method(D_METHOD("set_outline_color", "color"),
			&SpxCloudBackground::set_outline_color);
	ClassDB::bind_method(D_METHOD("get_outline_color"),
			&SpxCloudBackground::get_outline_color);
	ADD_PROPERTY(PropertyInfo(Variant::COLOR, "outline_color"),
			"set_outline_color", "get_outline_color");

	ClassDB::bind_method(D_METHOD("set_outline_width", "width"),
			&SpxCloudBackground::set_outline_width);
	ClassDB::bind_method(D_METHOD("get_outline_width"),
			&SpxCloudBackground::get_outline_width);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "outline_width",
						 PROPERTY_HINT_RANGE,
						 "0,16,0.25,or_greater,suffix:px"),
			"set_outline_width", "get_outline_width");

	ClassDB::bind_method(D_METHOD("set_corner_radius", "radius"),
			&SpxCloudBackground::set_corner_radius);
	ClassDB::bind_method(D_METHOD("get_corner_radius"),
			&SpxCloudBackground::get_corner_radius);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "corner_radius",
						 PROPERTY_HINT_RANGE,
						 "1,96,1,or_greater,suffix:px"),
			"set_corner_radius", "get_corner_radius");

	ClassDB::bind_method(D_METHOD("set_bump_height", "height"),
			&SpxCloudBackground::set_bump_height);
	ClassDB::bind_method(D_METHOD("get_bump_height"),
			&SpxCloudBackground::get_bump_height);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "bump_height",
						 PROPERTY_HINT_RANGE,
						 "0,32,0.5,or_greater,suffix:px"),
			"set_bump_height", "get_bump_height");

	ClassDB::bind_method(D_METHOD("set_bump_spacing", "spacing"),
			&SpxCloudBackground::set_bump_spacing);
	ClassDB::bind_method(D_METHOD("get_bump_spacing"),
			&SpxCloudBackground::get_bump_spacing);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "bump_spacing",
						 PROPERTY_HINT_RANGE,
						 "12,120,1,or_greater,suffix:px"),
			"set_bump_spacing", "get_bump_spacing");

	ClassDB::bind_method(D_METHOD("set_hand_drawn_strength", "strength"),
			&SpxCloudBackground::set_hand_drawn_strength);
	ClassDB::bind_method(D_METHOD("get_hand_drawn_strength"),
			&SpxCloudBackground::get_hand_drawn_strength);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "hand_drawn_strength",
						 PROPERTY_HINT_RANGE, "0,0.6,0.01"),
			"set_hand_drawn_strength", "get_hand_drawn_strength");
}

void SpxCloudBackground::_notification(int p_what) {
	switch (p_what) {
		case NOTIFICATION_READY:
		case NOTIFICATION_RESIZED:
			rebuild_contour();
			break;
		case NOTIFICATION_DRAW:
			if (contour.size() < 3) {
				break;
			}

			draw_colored_polygon(contour, fill_color);
			if (outline_width_pixels > CMP_EPSILON) {
				Vector<Point2> closed_contour = contour;
				closed_contour.push_back(contour[0]);
				draw_polyline(closed_contour, outline_color,
						outline_width_pixels, true);
			}
			break;
		default:
			break;
	}
}

void SpxCloudBackground::rebuild_contour() {
	contour.clear();

	const Size2 control_size = get_size();
	if (control_size.x <= CMP_EPSILON || control_size.y <= CMP_EPSILON) {
		queue_redraw();
		return;
	}

	const real_t maximum_bump = MIN(
			bump_height_pixels,
			MAX((real_t)0.0, MIN(control_size.x, control_size.y) * 0.2));
	const real_t maximum_displacement =
			maximum_bump * (1.0 + hand_drawn_strength);
	const real_t edge_inset = maximum_displacement +
			outline_width_pixels * 0.5 + 1.0;
	const Vector2 half_size = Vector2(
			MAX((real_t)1.0, control_size.x * 0.5 - edge_inset),
			MAX((real_t)1.0, control_size.y * 0.5 - edge_inset));
	const real_t radius = CLAMP(
			corner_radius_pixels, (real_t)1.0, MIN(half_size.x, half_size.y));

	RoundedRectMetrics metrics;
	metrics.half_size = half_size;
	metrics.radius = radius;
	metrics.horizontal_length =
			MAX((real_t)0.0, (half_size.x - radius) * 2.0);
	metrics.vertical_length =
			MAX((real_t)0.0, (half_size.y - radius) * 2.0);
	metrics.arc_length = Math_PI * radius * 0.5;
	metrics.perimeter = metrics.horizontal_length * 2.0 +
			metrics.vertical_length * 2.0 +
			metrics.arc_length * 4.0;

	if (metrics.perimeter <= CMP_EPSILON) {
		queue_redraw();
		return;
	}

	update_lobe_count(metrics.perimeter);
	const int sample_count = CLAMP(
			static_cast<int>(Math::ceil(metrics.perimeter /
					CONTOUR_SAMPLE_SPACING)),
			64, 512);
	contour.resize(sample_count);

	const Vector2 center = control_size * 0.5;
	for (int index = 0; index < sample_count; ++index) {
		const real_t phase = static_cast<real_t>(index) /
				static_cast<real_t>(sample_count);
		const real_t perimeter_distance = metrics.perimeter * phase;
		const PerimeterSample sample =
				sample_rounded_rect(perimeter_distance, metrics);

		// sin² 让每个凸起在谷底处一阶连续；两组固定谐波只改变高度，
		// 不使用随机数，因此相同尺寸始终生成相同轮廓。
		const real_t lobe_wave = 0.5 - 0.5 * Math::cos(Math_TAU * static_cast<real_t>(lobe_count) * phase);
		const real_t variation = 1.0 + hand_drawn_strength * (0.62 * Math::sin(Math_TAU * 3.0 * phase + 0.7) + 0.38 * Math::sin(Math_TAU * 5.0 * phase + 1.9));
		const real_t displacement = maximum_bump *
				(0.12 + 0.88 * lobe_wave) * variation;

		contour.write[index] = center + sample.position +
				sample.outward_normal * displacement;
	}

	queue_redraw();
}

void SpxCloudBackground::update_lobe_count(real_t p_perimeter) {
	const real_t target_spacing = MAX((real_t)8.0, bump_spacing_pixels);
	if (lobe_count <= 0) {
		lobe_count = CLAMP(
				static_cast<int>(Math::round(p_perimeter / target_spacing)),
				MIN_LOBE_COUNT, MAX_LOBE_COUNT);
		return;
	}

	while (lobe_count < MAX_LOBE_COUNT &&
			p_perimeter / lobe_count >
					target_spacing * LOBE_GROW_THRESHOLD) {
		++lobe_count;
	}
	while (lobe_count > MIN_LOBE_COUNT &&
			p_perimeter / lobe_count <
					target_spacing * LOBE_SHRINK_THRESHOLD) {
		--lobe_count;
	}
}

void SpxCloudBackground::set_fill_color(const Color &p_color) {
	if (fill_color == p_color) {
		return;
	}
	fill_color = p_color;
	queue_redraw();
}

Color SpxCloudBackground::get_fill_color() const {
	return fill_color;
}

void SpxCloudBackground::set_outline_color(const Color &p_color) {
	if (outline_color == p_color) {
		return;
	}
	outline_color = p_color;
	queue_redraw();
}

Color SpxCloudBackground::get_outline_color() const {
	return outline_color;
}

void SpxCloudBackground::set_outline_width(real_t p_width) {
	const real_t width = MAX((real_t)0.0, p_width);
	if (Math::is_equal_approx(outline_width_pixels, width)) {
		return;
	}
	outline_width_pixels = width;
	rebuild_contour();
}

real_t SpxCloudBackground::get_outline_width() const {
	return outline_width_pixels;
}

void SpxCloudBackground::set_corner_radius(real_t p_radius) {
	const real_t radius = MAX((real_t)1.0, p_radius);
	if (Math::is_equal_approx(corner_radius_pixels, radius)) {
		return;
	}
	corner_radius_pixels = radius;
	rebuild_contour();
}

real_t SpxCloudBackground::get_corner_radius() const {
	return corner_radius_pixels;
}

void SpxCloudBackground::set_bump_height(real_t p_height) {
	const real_t height = MAX((real_t)0.0, p_height);
	if (Math::is_equal_approx(bump_height_pixels, height)) {
		return;
	}
	bump_height_pixels = height;
	rebuild_contour();
}

real_t SpxCloudBackground::get_bump_height() const {
	return bump_height_pixels;
}

void SpxCloudBackground::set_bump_spacing(real_t p_spacing) {
	const real_t spacing = MAX((real_t)8.0, p_spacing);
	if (Math::is_equal_approx(bump_spacing_pixels, spacing)) {
		return;
	}
	bump_spacing_pixels = spacing;
	lobe_count = 0;
	rebuild_contour();
}

real_t SpxCloudBackground::get_bump_spacing() const {
	return bump_spacing_pixels;
}

void SpxCloudBackground::set_hand_drawn_strength(real_t p_strength) {
	const real_t strength = CLAMP(p_strength, (real_t)0.0, (real_t)0.6);
	if (Math::is_equal_approx(hand_drawn_strength, strength)) {
		return;
	}
	hand_drawn_strength = strength;
	rebuild_contour();
}

real_t SpxCloudBackground::get_hand_drawn_strength() const {
	return hand_drawn_strength;
}
