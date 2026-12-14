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

#include "core/templates/hash_set.h"
#include "scene/2d/camera_2d.h"
#include "scene/2d/physics/area_2d.h"
#include "scene/2d/physics/collision_shape_2d.h"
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
#include "spx_image_texture.h"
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

	Transform2D query_transform(0, spx_to_godot_vec2(pos));

	PhysicsDirectSpaceState2D::ShapeParameters params;
	params.shape_rid = shape;
	params.transform = query_transform;
	params.collision_mask = (uint32_t)collision_mask;
	params.collide_with_areas = true;
	params.collide_with_bodies = true;
	params.motion = Vector2(0, 0);
	params.margin = 0.0;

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
	RayHit info;

	GdVec2 current_from = spx_to_godot_vec2(from);
	GdVec2 target_to = spx_to_godot_vec2(to);

	HashSet<RID> ignore_set;
	if (ignore_sprites && ignore_sprites->size > 0) {
		const GdObj *sprite_data = SpxAbi::get_array<GdObj>(ignore_sprites, 0);
		if (sprite_data == nullptr) {
			return info;
		}
		for (int i = 0; i < ignore_sprites->size; i++) {
			auto obj = sprite_data[i];
			auto sprite = spriteMgr->get_sprite(obj);
			if (sprite != nullptr) {
				ignore_set.insert(sprite->get_rid());
				auto trigger = sprite->get_area2d();
				if (trigger != nullptr) {
					ignore_set.insert(trigger->get_rid());
				}
			}
		}
	}
	PhysicsDirectSpaceState2D::RayResult result;
	PhysicsDirectSpaceState2D::RayParameters params;
	params.from = current_from;
	params.to = target_to;
	params.collision_mask = (uint32_t)collision_mask;
	params.collide_with_areas = collide_with_areas;
	params.collide_with_bodies = collide_with_bodies;
	params.exclude = ignore_set;

	PhysicsDirectSpaceState2D *space_state = _get_space_state();
	if (!space_state) {
		return info;
	}

	bool hit = space_state->intersect_ray(params, result);
	if (!hit) {
		return info;
	}
	SpxSprite *collider = Object::cast_to<SpxSprite>(result.collider);
	GdObj current_gid = collider ? collider->get_gid() : 0;
	info.collide = true;
	info.position = godot_to_spx_vec2(result.position);
	info.normal = godot_to_spx_vec2(result.normal);
	info.sprite_id = current_gid;
	return info;
}

// 圆形造型旋转时，外接矩形的透明角会伸出轮廓，导致斜向运动时提前反弹。
// 先变换造型凸包，再取世界坐标的极值。精灵互碰所用的触发器余量不参与计算。
static Rect2 costume_edge_bounds(SpxSprite *sprite, CollisionShape2D *trigger) {
	AnimatedSprite2D *animation = sprite->get_anim2d();
	Ref<Texture2D> frame = SpxPixelQuery::frame_texture(animation);
	const SpxImageTexture *texture = dynamic_cast<const SpxImageTexture *>(frame.ptr());
	if (!texture) {
		// 没有当前帧或纹理类型不支持凸包时，退回到已扣除触发器余量的矩形。
		const Rect2 rect = trigger->get_shape()->get_meta(SpxSprite::costume_bounds_meta());
		return trigger->get_global_transform().xform(rect);
	}
	const Vector<Vector2> &hull = texture->get_alpha_hull();
	if (hull.is_empty()) {
		return Rect2();
	}
	// 将归一化坐标映射到造型局部矩形。翻转时从另一端开始，沿反方向取点。
	Rect2 local = SpxPixelQuery::local_rect(animation, frame->get_size());
	if (animation->is_flipped_h()) {
		local.position.x += local.size.x;
		local.size.x = -local.size.x;
	}
	if (animation->is_flipped_v()) {
		local.position.y += local.size.y;
		local.size.y = -local.size.y;
	}
	const Transform2D transform = animation->get_global_transform();
	Rect2 bounds(transform.xform(local.position + hull[0] * local.size), Vector2());
	for (const Vector2 &point : hull) {
		bounds.expand_to(transform.xform(local.position + point * local.size));
	}
	return bounds;
}

static Rect2 get_boundary_limits(bool use_stage_limits) {
	return use_stage_limits ? cameraMgr->get_stage_limits_rect() : cameraMgr->get_global_camera_rect();
}

GdInt SpxPhysicsMgr::_check_touched_boundaries(GdObj obj, GdBool use_stage_limits) {
	SpxSprite *sprite = spriteMgr->get_sprite(obj);
	ERR_FAIL_NULL_V_MSG(sprite, 0, "try to get property of a null sprite gid=" + itos(obj));
	CollisionShape2D *trigger = sprite->get_trigger();
	const Ref<Shape2D> shape = trigger ? trigger->get_shape() : Ref<Shape2D>();
	if (shape.is_null()) {
		return 0;
	}
	const Transform2D transform = trigger->get_global_transform();
	const Rect2 limits = get_boundary_limits(use_stage_limits);

	// 只有自动触发器带造型标记，自定义形状仍按原有物理形状检测。
	if (shape->has_meta(SpxSprite::costume_bounds_meta())) {
		const Rect2 bounds = costume_edge_bounds(sprite, trigger);
		if (!bounds.has_area()) {
			return 0;
		}
		return (bounds.position.x < limits.position.x ? BOUND_LEFT : 0) |
				(bounds.position.y < limits.position.y ? BOUND_TOP : 0) |
				(bounds.get_end().x > limits.get_end().x ? BOUND_RIGHT : 0) |
				(bounds.get_end().y > limits.get_end().y ? BOUND_BOTTOM : 0);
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

GdInt SpxPhysicsMgr::_first_touched_boundary(GdObj obj, GdBool use_stage_limits) {
	SpxSprite *sprite = spriteMgr->get_sprite(obj);
	ERR_FAIL_NULL_V_MSG(sprite, 0, "try to get property of a null sprite gid=" + itos(obj));
	CollisionShape2D *trigger = sprite->get_trigger();
	if (!trigger || trigger->get_shape().is_null()) {
		return 0;
	}

	// 沿用原有判定规则，反弹在恰好接触时触发，碰边查询则要求越过边界。
	Rect2 bounds;
	if (trigger->get_shape()->has_meta(SpxSprite::costume_bounds_meta())) {
		bounds = costume_edge_bounds(sprite, trigger);
		if (!bounds.has_area()) {
			return 0;
		}
	} else {
		bounds = trigger->get_global_transform().xform(trigger->get_shape()->get_rect());
	}
	const Rect2 limits = get_boundary_limits(use_stage_limits);
	if (bounds.position.x <= limits.position.x) {
		return BOUND_LEFT;
	}
	if (bounds.position.y <= limits.position.y) {
		return BOUND_TOP;
	}
	if (bounds.get_end().x >= limits.get_end().x) {
		return BOUND_RIGHT;
	}
	if (bounds.get_end().y >= limits.get_end().y) {
		return BOUND_BOTTOM;
	}
	return 0;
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
	return _check_touched_boundaries(obj, false);
}

GdBool SpxPhysicsMgr::check_touched_camera_boundary(GdObj obj, GdInt edge_mask) {
	return (check_touched_camera_boundaries(obj) & edge_mask) != 0;
}

GdInt SpxPhysicsMgr::check_nearest_touched_camera_boundary(GdObj obj) {
	return _first_touched_boundary(obj, false);
}

GdInt SpxPhysicsMgr::check_touched_stage_boundaries(GdObj obj) {
	return _check_touched_boundaries(obj, true);
}

GdBool SpxPhysicsMgr::check_touched_stage_boundary(GdObj obj, GdInt edge_mask) {
	return (check_touched_stage_boundaries(obj) & edge_mask) != 0;
}

GdInt SpxPhysicsMgr::check_nearest_touched_stage_boundary(GdObj obj) {
	return _first_touched_boundary(obj, true);
}

//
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
