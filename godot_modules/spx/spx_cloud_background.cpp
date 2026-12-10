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

#include "spx_cloud_background.h"

namespace {

constexpr real_t TEMPLATE_WIDTH = 144.0;
constexpr real_t TEMPLATE_HEIGHT = 104.0;
constexpr real_t CORNER_WIDTH = 32.0;
constexpr real_t CORNER_HEIGHT = 30.0;
constexpr real_t HORIZONTAL_EDGE_LENGTH = 80.0;
constexpr real_t VERTICAL_EDGE_LENGTH = 44.0;
constexpr real_t CURVE_SAMPLE_SPACING = 2.0;
constexpr real_t TILE_GROW_HYSTERESIS = 0.60;
constexpr real_t TILE_SHRINK_HYSTERESIS = 0.60;
constexpr int MAX_EDGE_TILE_COUNT = 32;

struct TemplatePoint {
	real_t x;
	real_t y;
};

struct CubicSegment {
	TemplatePoint control_1;
	TemplatePoint control_2;
	TemplatePoint end;
};

struct PointTransform {
	Vector2 scale = Vector2(1.0, 1.0);
	Vector2 offset;

	Vector2 apply(const TemplatePoint &p_point) const {
		return Vector2(p_point.x * scale.x, p_point.y * scale.y) + offset;
	}
};

// These paths reproduce the delivered 144 x 104 cloud design.
constexpr CubicSegment TOP_LEFT[] = {
	{ { 31.8450, 11.2783 }, { 30.1859, 11.1216 }, { 29.8378, 11.1151 } },
	{ { 28.7328, 11.0923 }, { 27.6222, 11.1813 }, { 26.5253, 11.3799 } },
	{ { 21.0705, 12.3872 }, { 16.7753, 14.5215 }, { 13.3022, 19.1306 } },
	{ { 11.7198, 21.2306 }, { 10.5869, 24.2081 }, { 10.6012, 26.7942 } },
	{ { 10.6044, 27.5358 }, { 10.8837, 29.2018 }, { 11.0000, 30.0000 } },
};

constexpr CubicSegment LEFT_EDGE[] = {
	{ { 10.3893, 30.9010 }, { 9.3100, 31.7378 }, { 8.6109, 32.6865 } },
	{ { 5.1561, 37.3732 }, { 4.0073, 40.7079 }, { 2.8485, 47.7077 } },
	{ { 2.5801, 49.4192 }, { 2.5272, 51.0554 }, { 2.6327, 52.8198 } },
	{ { 3.2149, 61.8884 }, { 6.2550, 69.7759 }, { 11.0000, 74.0000 } },
};

constexpr CubicSegment BOTTOM_LEFT[] = {
	{ { 10.9824, 74.1238 }, { 10.6799, 76.3424 }, { 11.0965, 80.1054 } },
	{ { 12.1511, 84.1203 }, { 15.0573, 87.5099 }, { 18.5907, 89.7409 } },
	{ { 21.8151, 91.7877 }, { 25.4877, 92.9490 }, { 29.2057, 93.0974 } },
	{ { 29.2635, 93.1011 }, { 31.0865, 93.1881 }, { 32.0000, 93.0000 } },
};

constexpr CubicSegment BOTTOM_EDGE[] = {
	{ { 33.5750, 93.6801 }, { 34.9472, 94.6515 }, { 36.5061, 95.3835 } },
	{ { 54.1112, 103.6498 }, { 90.8921, 103.6879 }, { 107.8840, 95.0659 } },
	{ { 109.1132, 94.4423 }, { 110.5722, 93.5099 }, { 112.0000, 93.0000 } },
};

constexpr CubicSegment BOTTOM_RIGHT[] = {
	{ { 113.3464, 93.1853 }, { 114.4025, 93.2539 }, { 115.4362, 93.1907 } },
	{ { 122.5890, 92.7478 }, { 130.1984, 88.3383 }, { 132.6805, 81.2462 } },
	{ { 133.4904, 78.9319 }, { 133.6159, 76.2862 }, { 133.0000, 74.0000 } },
};

constexpr CubicSegment RIGHT_EDGE[] = {
	{ { 135.6443, 71.2187 }, { 137.6744, 68.9704 }, { 139.3953, 64.2114 } },
	{ { 141.1885, 59.2654 }, { 141.8128, 53.2589 }, { 141.1307, 47.4995 } },
	{ { 140.3383, 41.0251 }, { 137.7257, 35.3146 }, { 134.6340, 31.7731 } },
	{ { 134.0975, 31.1587 }, { 133.5385, 30.6146 }, { 133.0000, 30.0000 } },
};

constexpr CubicSegment TOP_RIGHT[] = {
	{ { 133.1171, 29.0138 }, { 133.3942, 28.0325 }, { 133.4805, 26.9894 } },
	{ { 133.7460, 23.6120 }, { 132.3871, 20.2089 }, { 130.1848, 17.6044 } },
	{ { 126.7234, 13.5114 }, { 121.6391, 11.3335 }, { 116.4219, 10.8867 } },
	{ { 114.9455, 10.7603 }, { 113.4675, 11.0499 }, { 112.0000, 11.0000 } },
};

constexpr CubicSegment TOP_EDGE[] = {
	{ { 111.0543, 11.0347 }, { 108.2429, 9.2415 }, { 107.4499, 8.9262 } },
	{ { 98.4938, 4.8216 }, { 85.7387, 2.6498 }, { 73.1363, 2.4573 } },
	{ { 61.0088, 2.2961 }, { 48.5995, 3.9217 }, { 39.2140, 7.4891 } },
	{ { 36.4623, 8.5268 }, { 34.3922, 9.8172 }, { 32.0000, 11.0000 } },
};

template <size_t N>
void append_path(Vector<Point2> &r_contour, Vector2 &r_current,
		const CubicSegment (&p_segments)[N], const PointTransform &p_transform) {
	for (size_t segment_index = 0; segment_index < N; ++segment_index) {
		const CubicSegment &segment = p_segments[segment_index];
		const Vector2 control_1 = p_transform.apply(segment.control_1);
		const Vector2 control_2 = p_transform.apply(segment.control_2);
		const Vector2 end = p_transform.apply(segment.end);
		const real_t control_length = r_current.distance_to(control_1) +
				control_1.distance_to(control_2) + control_2.distance_to(end);
		const int sample_count = CLAMP(
				static_cast<int>(Math::ceil(control_length /
						CURVE_SAMPLE_SPACING)),
				2, 32);
		for (int sample_index = 1; sample_index <= sample_count; ++sample_index) {
			const real_t t = static_cast<real_t>(sample_index) / sample_count;
			const real_t one_minus_t = 1.0 - t;
			const Vector2 point =
					r_current * (one_minus_t * one_minus_t * one_minus_t) +
					control_1 * (3.0 * one_minus_t * one_minus_t * t) +
					control_2 * (3.0 * one_minus_t * t * t) +
					end * (t * t * t);
			r_contour.push_back(point);
		}
		r_current = end;
	}
}

int update_tile_count(real_t p_length, real_t p_template_length,
		int p_current_count) {
	int count = p_current_count;
	if (count <= 0) {
		return CLAMP(
				static_cast<int>(Math::round(p_length / p_template_length)),
				1, MAX_EDGE_TILE_COUNT);
	}
	while (count < MAX_EDGE_TILE_COUNT &&
			p_length >
					(count + TILE_GROW_HYSTERESIS) * p_template_length) {
		++count;
	}
	while (count > 1 &&
			p_length <
					(count - TILE_SHRINK_HYSTERESIS) * p_template_length) {
		--count;
	}
	return count;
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

void SpxCloudBackground::append_scaled_template(const Size2 &p_size) {
	const PointTransform transform = {
		Vector2(p_size.x / TEMPLATE_WIDTH, p_size.y / TEMPLATE_HEIGHT),
		Vector2(),
	};
	Vector2 current = transform.apply({ CORNER_WIDTH, 11.0 });
	contour.push_back(current);
	append_path(contour, current, TOP_LEFT, transform);
	append_path(contour, current, LEFT_EDGE, transform);
	append_path(contour, current, BOTTOM_LEFT, transform);
	append_path(contour, current, BOTTOM_EDGE, transform);
	append_path(contour, current, BOTTOM_RIGHT, transform);
	append_path(contour, current, RIGHT_EDGE, transform);
	append_path(contour, current, TOP_RIGHT, transform);
	append_path(contour, current, TOP_EDGE, transform);
}

void SpxCloudBackground::rebuild_contour() {
	contour.clear();
	const Size2 size = get_size();
	if (size.x <= CMP_EPSILON || size.y <= CMP_EPSILON) {
		queue_redraw();
		return;
	}

	if (size.x < CORNER_WIDTH * 2.0 || size.y < CORNER_HEIGHT * 2.0) {
		horizontal_edge_tile_count = 1;
		vertical_edge_tile_count = 1;
		append_scaled_template(size);
		queue_redraw();
		return;
	}

	const real_t horizontal_length = size.x - CORNER_WIDTH * 2.0;
	const real_t vertical_length = size.y - CORNER_HEIGHT * 2.0;
	horizontal_edge_tile_count = update_tile_count(horizontal_length,
			HORIZONTAL_EDGE_LENGTH, horizontal_edge_tile_count);
	vertical_edge_tile_count = update_tile_count(vertical_length,
			VERTICAL_EDGE_LENGTH, vertical_edge_tile_count);
	const real_t horizontal_tile_width =
			horizontal_length / horizontal_edge_tile_count;
	const real_t vertical_tile_height =
			vertical_length / vertical_edge_tile_count;

	Vector2 current(CORNER_WIDTH, 11.0);
	contour.push_back(current);
	append_path(contour, current, TOP_LEFT, PointTransform());

	for (int tile = 0; tile < vertical_edge_tile_count; ++tile) {
		const real_t scale = vertical_tile_height / VERTICAL_EDGE_LENGTH;
		const PointTransform transform = {
			Vector2(1.0, scale),
			Vector2(0.0,
					CORNER_HEIGHT + tile * vertical_tile_height -
							CORNER_HEIGHT * scale),
		};
		append_path(contour, current, LEFT_EDGE, transform);
	}

	const PointTransform bottom_left_transform = {
		Vector2(1.0, 1.0),
		Vector2(0.0, size.y - TEMPLATE_HEIGHT),
	};
	append_path(contour, current, BOTTOM_LEFT, bottom_left_transform);

	for (int tile = 0; tile < horizontal_edge_tile_count; ++tile) {
		const real_t scale = horizontal_tile_width / HORIZONTAL_EDGE_LENGTH;
		const PointTransform transform = {
			Vector2(scale, 1.0),
			Vector2(CORNER_WIDTH + tile * horizontal_tile_width -
						CORNER_WIDTH * scale,
					size.y - TEMPLATE_HEIGHT),
		};
		append_path(contour, current, BOTTOM_EDGE, transform);
	}

	const PointTransform bottom_right_transform = {
		Vector2(1.0, 1.0),
		Vector2(size.x - TEMPLATE_WIDTH, size.y - TEMPLATE_HEIGHT),
	};
	append_path(contour, current, BOTTOM_RIGHT, bottom_right_transform);

	for (int tile = 0; tile < vertical_edge_tile_count; ++tile) {
		const real_t scale = vertical_tile_height / VERTICAL_EDGE_LENGTH;
		const real_t tile_start =
				size.y - CORNER_HEIGHT - tile * vertical_tile_height;
		const PointTransform transform = {
			Vector2(1.0, scale),
			Vector2(size.x - TEMPLATE_WIDTH,
					tile_start - (TEMPLATE_HEIGHT - CORNER_HEIGHT) * scale),
		};
		append_path(contour, current, RIGHT_EDGE, transform);
	}

	const PointTransform top_right_transform = {
		Vector2(1.0, 1.0),
		Vector2(size.x - TEMPLATE_WIDTH, 0.0),
	};
	append_path(contour, current, TOP_RIGHT, top_right_transform);

	for (int tile = 0; tile < horizontal_edge_tile_count; ++tile) {
		const real_t scale = horizontal_tile_width / HORIZONTAL_EDGE_LENGTH;
		const real_t tile_start =
				size.x - CORNER_WIDTH - tile * horizontal_tile_width;
		const PointTransform transform = {
			Vector2(scale, 1.0),
			Vector2(tile_start - (TEMPLATE_WIDTH - CORNER_WIDTH) * scale,
					0.0),
		};
		append_path(contour, current, TOP_EDGE, transform);
	}

	if (contour.size() > 1 && // GCOVR_EXCL_BR_LINE
			contour[contour.size() - 1].is_equal_approx(contour[0])) {
		contour.resize(contour.size() - 1);
	}
	queue_redraw();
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
	queue_redraw();
}

real_t SpxCloudBackground::get_outline_width() const {
	return outline_width_pixels;
}

int SpxCloudBackground::get_horizontal_edge_tile_count() const {
	return horizontal_edge_tile_count;
}

int SpxCloudBackground::get_vertical_edge_tile_count() const {
	return vertical_edge_tile_count;
}

const Vector<Point2> &SpxCloudBackground::get_contour() const {
	return contour;
}
