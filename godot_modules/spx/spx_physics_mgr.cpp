/**************************************************************************/
/*  spx_physics_mgr.cpp                                                   */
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

#include "spx_physics_mgr.h"

#include "scene/2d/camera_2d.h"
#include "scene/2d/physics/area_2d.h"
#include "scene/main/window.h"
#include "scene/resources/2d/circle_shape_2d.h"
#include "scene/resources/2d/rectangle_shape_2d.h"
#include "scene/resources/world_2d.h"
#include "servers/physics_server_2d.h"

#include "gdextension_spx_ext.h"
#include "spx_abi.h"
#include "spx_camera_mgr.h"
#include "spx_coordinate.h"
#include "spx_engine.h"
#include "spx_pixel_query.h"
#include "spx_sprite.h"
#include "spx_sprite_mgr.h"

void SpxPhysicsDefine::set_global_gravity(GdFloat gravity) {
	SpxPhysicsDefine::global_gravity = gravity;
}

GdFloat SpxPhysicsDefine::get_global_gravity() {
	return SpxPhysicsDefine::global_gravity;
}

void SpxPhysicsDefine::set_global_friction(GdFloat friction) {
	SpxPhysicsDefine::global_friction = friction;
}

GdFloat SpxPhysicsDefine::get_global_friction() {
	return SpxPhysicsDefine::global_friction;
}

void SpxPhysicsDefine::set_global_air_drag(GdFloat air_drag) {
	SpxPhysicsDefine::global_air_drag = air_drag;
}

GdFloat SpxPhysicsDefine::get_global_air_drag() {
	return SpxPhysicsDefine::global_air_drag;
}

// Ray-query arrays encode coordinates and normals as fixed-point integers.
static GdInt pack_query_float(GdFloat value) {
	return (GdInt)(value * 10000);
}

GdArray SpxPhysicsMgr::RayHit::to_array() const {
	GdArray result_array = SpxAbi::create_array(GD_ARRAY_TYPE_INT64, 6);
	SpxAbi::set_array(result_array, 0, (GdInt)collide);
	SpxAbi::set_array(result_array, 1, (GdInt)sprite_id);
	SpxAbi::set_array(result_array, 2, pack_query_float(position.x));
	SpxAbi::set_array(result_array, 3, pack_query_float(position.y));
	SpxAbi::set_array(result_array, 4, pack_query_float(normal.x));
	SpxAbi::set_array(result_array, 5, pack_query_float(normal.y));
	return result_array;
}

PhysicsDirectSpaceState2D *SpxPhysicsMgr::_get_space_state() {
	Window *viewport = get_root();
	return viewport != nullptr ? viewport->get_world_2d()->get_direct_space_state() : nullptr;
}

GdArray SpxPhysicsMgr::_query_shape(RID shape, GdVec2 pos, GdInt collision_mask) {
	PhysicsDirectSpaceState2D *space_state = _get_space_state();
	if (!space_state) {
		return SpxAbi::create_array(GD_ARRAY_TYPE_GDOBJ, 0);
	}

	PhysicsDirectSpaceState2D::ShapeParameters params;
	params.shape_rid = shape;
	params.transform = Transform2D(0, spx_to_godot_vec2(pos));
	params.collision_mask = static_cast<uint32_t>(collision_mask);
	params.collide_with_areas = true;
	params.collide_with_bodies = true;

	constexpr int MAX_QUERY_HITS = 32;
	PhysicsDirectSpaceState2D::ShapeResult results[MAX_QUERY_HITS];
	const int result_count = space_state->intersect_shape(params, results, MAX_QUERY_HITS);
	GdObj ids[MAX_QUERY_HITS];
	int count = 0;
	for (int i = 0; i < result_count; i++) {
		SpxSprite *sprite = Object::cast_to<SpxSprite>(results[i].collider);
		if (sprite != nullptr) {
			ids[count++] = sprite->get_gid();
		}
	}
	GdArray result_array = SpxAbi::create_array(GD_ARRAY_TYPE_GDOBJ, count);
	for (int i = 0; i < count; i++) {
		SpxAbi::set_array(result_array, i, ids[i]);
	}
	return result_array;
}

SpxPhysicsMgr::RayHit SpxPhysicsMgr::_query_ray(GdVec2 from, GdVec2 to, GdArray ignore_sprites, GdInt collision_mask, GdBool collide_with_areas, GdBool collide_with_bodies) {
	PhysicsDirectSpaceState2D *space_state = _get_space_state();
	if (!space_state) {
		return {};
	}

	PhysicsDirectSpaceState2D::RayParameters params;
	params.from = spx_to_godot_vec2(from);
	params.to = spx_to_godot_vec2(to);
	params.collision_mask = static_cast<uint32_t>(collision_mask);
	params.collide_with_areas = collide_with_areas;
	params.collide_with_bodies = collide_with_bodies;
	if (ignore_sprites && ignore_sprites->size > 0) {
		const GdObj *ids = SpxAbi::get_array<GdObj>(ignore_sprites, 0);
		if (!ids) {
			return {};
		}
		for (int i = 0; i < ignore_sprites->size; ++i) {
			SpxSprite *sprite = spriteMgr->get_sprite(ids[i]);
			if (!sprite) {
				continue;
			}
			params.exclude.insert(sprite->get_rid());
			if (Area2D *trigger = sprite->get_area2d()) {
				params.exclude.insert(trigger->get_rid());
			}
		}
	}

	PhysicsDirectSpaceState2D::RayResult result;
	if (!space_state->intersect_ray(params, result)) {
		return {};
	}
	SpxSprite *sprite = Object::cast_to<SpxSprite>(result.collider);
	return { true, sprite ? sprite->get_gid() : 0, godot_to_spx_vec2(result.position), godot_to_spx_vec2(result.normal) };
}

// Sensing reports all crossed edges. Bouncing includes exact contact and
// resolves simultaneous contacts in Scratch order (left, top, right, bottom).
static GdInt crossed_boundaries(const Rect2 &bounds, const Rect2 &limits) {
	return (bounds.position.x < limits.position.x ? BOUND_LEFT : 0) |
			(bounds.position.y < limits.position.y ? BOUND_TOP : 0) |
			(bounds.get_end().x > limits.get_end().x ? BOUND_RIGHT : 0) |
			(bounds.get_end().y > limits.get_end().y ? BOUND_BOTTOM : 0);
}

static GdInt bounce_boundary(const Rect2 &bounds, const Rect2 &limits) {
	if (bounds.position.x <= limits.position.x) {
		return BOUND_LEFT;
	}
	if (bounds.position.y <= limits.position.y) {
		return BOUND_TOP;
	}
	if (bounds.get_end().x >= limits.get_end().x) {
		return BOUND_RIGHT;
	}
	return bounds.get_end().y >= limits.get_end().y ? BOUND_BOTTOM : 0;
}

GdInt SpxPhysicsMgr::_query_boundaries(GdObj obj, BoundaryArea area, BoundaryQuery query) {
	SpxSprite *sprite = spriteMgr->get_sprite(obj);
	ERR_FAIL_NULL_V_MSG(sprite, 0, "try to get property of a null sprite gid=" + itos(obj));
	// Empty camera bounds during handoff must not trigger edge collisions.
	if (!cameraMgr->is_camera_available()) {
		return 0;
	}
	const Rect2 limits = area == BoundaryArea::STAGE ? cameraMgr->get_stage_limits_rect() : cameraMgr->get_global_camera_rect();

	if (is_collision_by_pixel) {
		// Only fetch pixels when the full frame can reach an edge. A custom
		// trigger may be smaller than the costume, offset, or absent.
		const auto check_bounds = query == BoundaryQuery::BOUNCE ? bounce_boundary : crossed_boundaries;
		AnimatedSprite2D *animation = sprite->get_anim2d();
		SpxPixelQuery::Snapshot pixels;
		if (!SpxPixelQuery::capture_silhouette(animation, pixels) || !check_bounds(pixels.bounds, limits)) {
			return 0;
		}
		const auto bounds = SpxPixelQuery::silhouette_bounds(pixels, animation->get_global_transform());
		return bounds ? check_bounds(*bounds, limits) : 0;
	}

	Transform2D transform;
	const Ref<Shape2D> shape = sprite->get_collision_shape(true, transform);
	if (shape.is_null()) {
		return 0;
	}

	// Bounce uses the full trigger. Only sensing excludes auto-trigger padding.
	if (query == BoundaryQuery::BOUNCE) {
		return bounce_boundary(transform.xform(shape->get_rect()), limits);
	}
	if (shape->has_meta(SpxSprite::costume_bounds_meta())) {
		const Rect2 local = shape->get_meta(SpxSprite::costume_bounds_meta());
		return local.has_area() ? crossed_boundaries(transform.xform(local), limits) : 0;
	}

	auto crossed_edge = [&](BoundaryType edge, const Vector2 &inward_normal, const Vector2 &point_on_edge) {
		// In shape-local coordinates the edge satisfies local_normal.dot(x) == plane_offset.
		const Vector2 local_normal = transform.basis_xform_inv(inward_normal);
		const real_t plane_offset = inward_normal.dot(point_on_edge - transform.get_origin());
		const real_t normal_length_squared = local_normal.length_squared();
		if (normal_length_squared == 0) {
			return plane_offset > 0 ? edge : 0;
		}
		const Vector2 local_point = local_normal * (plane_offset / normal_length_squared);
		const Transform2D plane_transform(local_normal, -local_normal.orthogonal(), local_point);
		return shape->collide(Transform2D(), boundary_plane, plane_transform) ? edge : 0;
	};
	return crossed_edge(BOUND_LEFT, Vector2(1, 0), limits.position) |
			crossed_edge(BOUND_TOP, Vector2(0, 1), limits.position) |
			crossed_edge(BOUND_RIGHT, Vector2(-1, 0), limits.get_end()) |
			crossed_edge(BOUND_BOTTOM, Vector2(0, -1), limits.get_end());
}

void SpxPhysicsMgr::on_awake() {
	is_collision_by_pixel = true;
	boundary_plane.instantiate();
	boundary_plane->set_normal(Vector2(1, 0));
}

GdObj SpxPhysicsMgr::raycast(GdVec2 from, GdVec2 to, GdInt collision_mask) {
	return _query_ray(from, to, nullptr, collision_mask, false, true).sprite_id;
}

GdBool SpxPhysicsMgr::check_collision(GdVec2 from, GdVec2 to, GdInt collision_mask, GdBool collide_with_areas, GdBool collide_with_bodies) {
	return _query_ray(from, to, nullptr, collision_mask, collide_with_areas, collide_with_bodies).collide;
}

GdInt SpxPhysicsMgr::check_touched_camera_boundaries(GdObj obj) {
	return _query_boundaries(obj, BoundaryArea::CAMERA, BoundaryQuery::TOUCH);
}

GdBool SpxPhysicsMgr::check_touched_camera_boundary(GdObj obj, GdInt edge_mask) {
	return (check_touched_camera_boundaries(obj) & edge_mask) != 0;
}

GdInt SpxPhysicsMgr::check_nearest_touched_camera_boundary(GdObj obj) {
	return _query_boundaries(obj, BoundaryArea::CAMERA, BoundaryQuery::BOUNCE);
}

GdInt SpxPhysicsMgr::check_touched_stage_boundaries(GdObj obj) {
	return _query_boundaries(obj, BoundaryArea::STAGE, BoundaryQuery::TOUCH);
}

GdBool SpxPhysicsMgr::check_touched_stage_boundary(GdObj obj, GdInt edge_mask) {
	return (check_touched_stage_boundaries(obj) & edge_mask) != 0;
}

GdInt SpxPhysicsMgr::check_nearest_touched_stage_boundary(GdObj obj) {
	return _query_boundaries(obj, BoundaryArea::STAGE, BoundaryQuery::BOUNCE);
}

void SpxPhysicsMgr::set_collision_system_type(GdBool is_collision_by_alpha) {
	if (is_collision_by_pixel == bool(is_collision_by_alpha)) {
		return;
	}
	is_collision_by_pixel = is_collision_by_alpha;
	spriteMgr->reset_pixel_touches();
}

void SpxPhysicsMgr::set_global_gravity(GdFloat gravity) {
	SpxPhysicsDefine::set_global_gravity(gravity);
}

GdFloat SpxPhysicsMgr::get_global_gravity() {
	return SpxPhysicsDefine::get_global_gravity();
}

void SpxPhysicsMgr::set_global_friction(GdFloat friction) {
	SpxPhysicsDefine::set_global_friction(friction);
}

GdFloat SpxPhysicsMgr::get_global_friction() {
	return SpxPhysicsDefine::get_global_friction();
}

void SpxPhysicsMgr::set_global_air_drag(GdFloat air_drag) {
	SpxPhysicsDefine::set_global_air_drag(air_drag);
}

GdFloat SpxPhysicsMgr::get_global_air_drag() {
	return SpxPhysicsDefine::get_global_air_drag();
}

GdArray SpxPhysicsMgr::check_collision_rect(GdVec2 pos, GdVec2 size, GdInt collision_mask) {
	Ref<RectangleShape2D> rect_shape;
	rect_shape.instantiate();
	rect_shape->set_size(size);
	return _query_shape(rect_shape->get_rid(), pos, collision_mask);
}

GdArray SpxPhysicsMgr::check_collision_circle(GdVec2 pos, GdFloat radius, GdInt collision_mask) {
	Ref<CircleShape2D> circle_shape;
	circle_shape.instantiate();
	circle_shape->set_radius(radius);
	return _query_shape(circle_shape->get_rid(), pos, collision_mask);
}

GdArray SpxPhysicsMgr::raycast_with_details(GdVec2 from, GdVec2 to, GdArray ignore_sprites, GdInt collision_mask, GdBool collide_with_areas, GdBool collide_with_bodies) {
	return _query_ray(from, to, ignore_sprites, collision_mask, collide_with_areas, collide_with_bodies).to_array();
}
