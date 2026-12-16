/**************************************************************************/
/*  spx_sprite_collision.cpp                                              */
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
/* MERCHANTABILITY AND NONINFRINGEMENT. IN NO EVENT SHALL THE AUTHORS OR  */
/* COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY, */
/* WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM, OUT */
/* OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN  */
/* THE SOFTWARE.                                                          */
/**************************************************************************/

#include "spx_sprite.h"

#include "scene/2d/physics/area_2d.h"
#include "scene/2d/physics/collision_shape_2d.h"
#include "scene/resources/2d/capsule_shape_2d.h"
#include "scene/resources/2d/circle_shape_2d.h"
#include "scene/resources/2d/convex_polygon_shape_2d.h"
#include "scene/resources/2d/rectangle_shape_2d.h"

#include "spx_abi.h"
#include "spx_coordinate.h"

#include <cstdint>

namespace {

void apply_shape(CollisionShape2D *p_collision_shape, const Ref<Shape2D> &p_shape, GdVec2 p_center) {
	if (p_collision_shape == nullptr) {
		return;
	}

	p_collision_shape->set_shape(p_shape);
	p_collision_shape->set_position(spx_to_godot_vec2(p_center));
}

void set_rect_shape(CollisionShape2D *p_collision_shape, GdVec2 p_center, GdVec2 p_size, const Rect2 *p_costume_bounds = nullptr) {
	Ref<RectangleShape2D> shape = memnew(RectangleShape2D);
	shape->set_size(p_size);
	if (p_costume_bounds != nullptr) {
		shape->set_meta(SpxSprite::costume_bounds_meta(), *p_costume_bounds);
	}
	apply_shape(p_collision_shape, shape, p_center);
}

void set_circle_shape(CollisionShape2D *p_collision_shape, GdVec2 p_center, GdFloat p_radius) {
	Ref<CircleShape2D> shape = memnew(CircleShape2D);
	shape->set_radius(p_radius);
	apply_shape(p_collision_shape, shape, p_center);
}

void set_capsule_shape(CollisionShape2D *p_collision_shape, GdVec2 p_center, GdVec2 p_size) {
	Ref<CapsuleShape2D> shape = memnew(CapsuleShape2D);
	shape->set_radius(p_size.x / 2);
	shape->set_height(p_size.y);
	apply_shape(p_collision_shape, shape, p_center);
}

void set_polygon_shape(CollisionShape2D *p_collision_shape, GdVec2 p_center, GdArray p_points, const char *p_operation) {
	const float *data = p_points && p_points->size >= 6 ? SpxAbi::get_array<float>(p_points, 0) : nullptr;
	if (data == nullptr) {
		print_error(String(p_operation) + ": need at least 3 points");
		return;
	}

	Vector<Vector2> points;
	const int point_count = p_points->size / 2;
	points.resize(point_count);
	Vector2 *vertices = points.ptrw();
	for (int i = 0; i < point_count; ++i) {
		vertices[i] = spx_to_godot_vec2(Vector2(data[i * 2], data[i * 2 + 1]));
	}

	Ref<ConvexPolygonShape2D> shape = memnew(ConvexPolygonShape2D);
	shape->set_points(points);
	apply_shape(p_collision_shape, shape, p_center);
}

bool is_valid_collision_bits(GdInt p_value) {
	return p_value >= 0 && static_cast<uint64_t>(p_value) <= UINT32_MAX;
}

} // namespace

void SpxSprite::on_set_visible(GdBool p_visible) {
	(void)p_visible;
	_update_collider_disabled_state();
	_update_trigger_disabled_state();
}

void SpxSprite::set_trigger_layer(GdInt p_layer) {
	ERR_FAIL_NULL_MSG(area2d, "SpxSprite: Area2D component is missing.");
	ERR_FAIL_COND_MSG(!is_valid_collision_bits(p_layer), "SpxSprite: trigger layer must fit in 32 bits.");
	area2d->set_collision_layer(static_cast<uint32_t>(p_layer));
}

GdInt SpxSprite::get_trigger_layer() {
	ERR_FAIL_NULL_V_MSG(area2d, 0, "SpxSprite: Area2D component is missing.");
	return static_cast<GdInt>(area2d->get_collision_layer());
}

void SpxSprite::set_trigger_mask(GdInt p_mask) {
	ERR_FAIL_NULL_MSG(area2d, "SpxSprite: Area2D component is missing.");
	ERR_FAIL_COND_MSG(!is_valid_collision_bits(p_mask), "SpxSprite: trigger mask must fit in 32 bits.");
	area2d->set_collision_mask(static_cast<uint32_t>(p_mask));
}

GdInt SpxSprite::get_trigger_mask() {
	ERR_FAIL_NULL_V_MSG(area2d, 0, "SpxSprite: Area2D component is missing.");
	return static_cast<GdInt>(area2d->get_collision_mask());
}

void SpxSprite::clear_collider_shape(GdBool p_is_trigger) {
	if (CollisionShape2D *shape = get_collider(p_is_trigger)) {
		shape->set_shape(Ref<Shape2D>());
	}
}

void SpxSprite::set_collider_rect(GdVec2 p_center, GdVec2 p_size) {
	set_rect_shape(collider2d, p_center, p_size);
}

void SpxSprite::set_collider_circle(GdVec2 p_center, GdFloat p_radius) {
	set_circle_shape(collider2d, p_center, p_radius);
}

void SpxSprite::set_collider_capsule(GdVec2 p_center, GdVec2 p_size) {
	set_capsule_shape(collider2d, p_center, p_size);
}

void SpxSprite::set_collider_polygon(GdVec2 p_center, GdArray p_points) {
	set_polygon_shape(collider2d, p_center, p_points, __func__);
}

void SpxSprite::set_collision_enabled(GdBool p_enabled) {
	_is_collision_enabled = p_enabled;
	_update_collider_disabled_state();
}

GdBool SpxSprite::is_collision_enabled() {
	return _is_collision_enabled;
}

void SpxSprite::set_trigger_rect(GdVec2 p_center, GdVec2 p_size, const Rect2 *p_costume_bounds) {
	set_rect_shape(trigger2d, p_center, p_size, p_costume_bounds);
}

void SpxSprite::set_trigger_circle(GdVec2 p_center, GdFloat p_radius) {
	set_circle_shape(trigger2d, p_center, p_radius);
}

void SpxSprite::set_trigger_capsule(GdVec2 p_center, GdVec2 p_size) {
	set_capsule_shape(trigger2d, p_center, p_size);
}

void SpxSprite::set_trigger_polygon(GdVec2 p_center, GdArray p_points) {
	set_polygon_shape(trigger2d, p_center, p_points, __func__);
}

void SpxSprite::set_trigger_enabled(GdBool p_enabled) {
	_is_trigger_enabled = p_enabled;
	_update_trigger_disabled_state();
}

GdBool SpxSprite::is_trigger_enabled() {
	return _is_trigger_enabled;
}

Ref<Shape2D> SpxSprite::get_collision_shape(bool p_is_trigger, Transform2D &r_transform) const {
	// Explicit queries still use the shape when notifications are disabled.
	CollisionShape2D *node = get_collider(p_is_trigger);
	if (!node) {
		return {};
	}
	Ref<Shape2D> shape = node->get_shape();
	if (shape.is_valid()) {
		r_transform = node->get_global_transform();
	}
	return shape;
}

GdBool SpxSprite::check_collision(SpxSprite *p_other, GdBool p_is_src_trigger, GdBool p_is_dst_trigger) {
	Transform2D src_transform, dst_transform;
	const Ref<Shape2D> src = get_collision_shape(p_is_src_trigger, src_transform);
	if (!p_other || src.is_null()) {
		return false;
	}
	const Ref<Shape2D> dst = p_other->get_collision_shape(p_is_dst_trigger, dst_transform);
	return dst.is_valid() && src->collide(src_transform, dst, dst_transform);
}

GdBool SpxSprite::check_collision_with_point(GdVec2 p_point, GdBool p_is_trigger) {
	Transform2D transform;
	const Ref<Shape2D> shape = get_collision_shape(p_is_trigger, transform);
	if (shape.is_null()) {
		return false;
	}

	Ref<CircleShape2D> point_shape;
	point_shape.instantiate();
	point_shape->set_radius(3);

	return shape->collide(transform, point_shape, Transform2D(0, p_point));
}

void SpxSprite::set_debug_collision_visible(GdBool p_enabled) {
	debug_collision_visible = p_enabled;
	_update_collision_debug_overlays();
}

GdBool SpxSprite::is_debug_collision_visible() const {
	return debug_collision_visible;
}

void SpxSprite::_update_collider_disabled_state() {
	if (collider2d != nullptr) {
		collider2d->set_disabled(physics_mode == NO_PHYSICS || !_is_collision_enabled || !is_visible());
	}
}

void SpxSprite::_update_trigger_disabled_state() {
	if (trigger2d != nullptr) {
		trigger2d->set_disabled(!_is_trigger_enabled || !is_visible());
	}
}
