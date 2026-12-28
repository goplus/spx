/**************************************************************************/
/*  spx_sprite_mgr.cpp                                                    */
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

#include "spx_sprite_mgr.h"

#include "core/math/math_funcs.h"
#include "core/os/thread.h"
#include "core/typedefs.h"
#include "scene/2d/animated_sprite_2d.h"
#include "scene/2d/physics/area_2d.h"
#include "scene/2d/physics/collision_shape_2d.h"
#include "scene/2d/physics/physics_body_2d.h"
#include "scene/main/node.h"
#include "scene/main/window.h"
#include "scene/resources/2d/circle_shape_2d.h"
#include "scene/resources/packed_scene.h"
#include "servers/rendering_server.h"

#include "spx_camera_mgr.h"
#include "spx_coordinate.h"
#include "spx_engine.h"
#include "spx_ext_mgr.h"
#include "spx_layer_sorter.h"
#include "spx_object_access.h"
#include "spx_pen_mgr.h"
#include "spx_physics_mgr.h"
#include "spx_pixel_query.h"
#include "spx_res_mgr.h"
#include "spx_scene_mgr.h"
#include "spx_sprite.h"
#include "spx_task_utils.h"

#include <algorithm>
#include <atomic>
#include <climits>
#include <vector>

// Checked main-thread lookup with each API's existing default return value.
#define SPX_REQUIRE_SPRITE_VOID() \
	SPX_SPRITE_LOOKUP_VOID(obj, __func__)

#define SPX_REQUIRE_SPRITE_RETURN(VALUE) \
	SPX_SPRITE_LOOKUP_RETURN(obj, __func__, VALUE)

#define SPX_REQUIRE_TARGET_SPRITE_VOID(TARGET) \
	SPX_TARGET_SPRITE_LOOKUP_VOID(TARGET, __func__)

#define SPX_REQUIRE_TARGET_SPRITE_RETURN(TARGET, VALUE) \
	SPX_TARGET_SPRITE_LOOKUP_RETURN(TARGET, __func__, VALUE)

namespace {

using SpxPixelQuery::Layer;
using SpxPixelQuery::SamplePointMode;
using SpxPixelQuery::Snapshot;

constexpr int PIXEL_QUERY_TILE_SIZE = 32;
constexpr int PIXEL_QUERY_MIN_PARALLEL_TILES = 4;
// Sensing uses integer world coordinates; keep the phase choice explicit.
constexpr SamplePointMode SENSING_POINT_MODE = SamplePointMode::INTEGER;

// Direction bits always follow SpritePair's normalized ID order.
constexpr uint8_t FIRST_TO_SECOND = 1;
constexpr uint8_t SECOND_TO_FIRST = 2;

static _FORCE_INLINE_ GdFloat color_rgb_distance_squared(const GdColor &p_a, const GdColor &p_b) {
	const GdFloat dr = p_a.r - p_b.r;
	const GdFloat dg = p_a.g - p_b.g;
	const GdFloat db = p_a.b - p_b.b;
	return dr * dr + dg * dg + db * db;
}

bool is_live_sprite(const SpxSprite *p_sprite) {
	return p_sprite && !p_sprite->is_queued_for_deletion();
}

real_t round_touch_coordinate(real_t p_value) {
	// Adding 0.5 first can round the value immediately below 0.5 up to 1.
	const real_t lower = Math::floor(p_value);
	return p_value - lower >= 0.5f ? lower + 1 : lower;
}

bool capture_touch_silhouette(SpxSprite *p_sprite, Snapshot &r_pixels) {
	if (!SpxPixelQuery::capture_silhouette(p_sprite->get_anim2d(), r_pixels)) {
		return false;
	}
	// Scratch rounds the sprite origin in Y-up coordinates, with ties toward
	// positive infinity. Shift only the query so the costume offset stays intact.
	const Vector2 pos = godot_to_spx_vec2(p_sprite->get_global_position());
	const Vector2 snapped(round_touch_coordinate(pos.x), round_touch_coordinate(pos.y));
	const Vector2 delta = spx_to_godot_vec2(snapped - pos);
	r_pixels.bounds.position += delta;
	// Map each world sample back through the opposite translation.
	r_pixels.inverse_transform.translate_local(-delta);
	return true;
}

// Scene targets contribute their visible pixels, including ghost alpha.
// A sensing sprite uses its own silhouette even when hidden or ghosted.
bool capture_scene_target(SpxSprite *p_candidate, SpxSprite *p_self, Snapshot &r_pixels) {
	return p_candidate != p_self && is_live_sprite(p_candidate) &&
			p_candidate->is_visible_in_tree() && SpxPixelQuery::capture(p_candidate->get_anim2d(), true, r_pixels);
}

template <typename Predicate>
bool any_sensing_point(const Rect2i &p_rect, int p_step, const Predicate &p_matches, const String &p_description) {
	// Both callers reject empty grids before loading images. The setter validates the step.
	// Tile in whole sampling steps so serial and parallel scans visit the same grid.
	const int span = (int)MIN(int64_t(PIXEL_QUERY_TILE_SIZE) * p_step, int64_t(INT_MAX));
	const int tiles_x = 1 + (p_rect.size.x - 1) / span;
	const int tiles_y = 1 + (p_rect.size.y - 1) / span;
	const int64_t count = int64_t(tiles_x) * tiles_y;
	auto scan = [&](const Rect2i &rect) {
		return SpxPixelQuery::any_sample_point(rect, SENSING_POINT_MODE, p_step, p_matches);
	};
	if (count < PIXEL_QUERY_MIN_PARALLEL_TILES || count > INT_MAX) {
		return scan(p_rect);
	}

	std::atomic<bool> found = false;
	auto process_tile = [&](uint32_t index) {
		if (found.load(std::memory_order_relaxed)) {
			return;
		}
		const Vector2i offset((int)index / tiles_y * span, (int)index % tiles_y * span);
		const Vector2i remaining = p_rect.size - offset;
		const Vector2i size(MIN(span, remaining.x), MIN(span, remaining.y));
		if (scan(Rect2i(p_rect.position + offset, size))) {
			found.store(true, std::memory_order_relaxed);
		}
	};
	auto serial = [&]() { found.store(scan(p_rect), std::memory_order_relaxed); };
	SpxTaskUtils::execute_group_task((int)count, process_tile, serial, PIXEL_QUERY_MIN_PARALLEL_TILES, p_description);
	return found.load(std::memory_order_relaxed);
}

Rect2i clip_to_stage(const Rect2i &p_samples, int p_step = 1) {
	SpxEngine *engine = SpxEngine::get_singleton();
	SpxCameraMgr *camera = engine ? engine->get_camera() : nullptr;
	const Rect2 stage = camera ? camera->get_stage_limits_rect() : Rect2();
	if (!stage.has_area()) {
		return p_samples;
	}

	// Camera limits are integer world coordinates. Both endpoints are sampled.
	Rect2i clipped = p_samples.intersection(SpxPixelQuery::sample_points(stage, SENSING_POINT_MODE));
	if (p_step > 1 && clipped.has_area()) {
		// Keep the original overlap's sampling phase when clipping its left or top.
		for (int axis = 0; axis < 2; axis++) {
			const int skipped = clipped.position[axis] - p_samples.position[axis];
			const int offset = (p_step - skipped % p_step) % p_step;
			if (offset >= clipped.size[axis]) {
				return Rect2i();
			}
			clipped.position[axis] += offset;
			clipped.size[axis] -= offset;
		}
	}
	return clipped;
}

bool check_pixel_collision(Snapshot &p_a, Snapshot &p_b, GdFloat p_alpha_threshold, int p_step, SpxPixelQuery::ImageCache *p_cache = nullptr) {
	const Rect2i overlap_rect = clip_to_stage(SpxPixelQuery::overlap(p_a.bounds, p_b.bounds, SENSING_POINT_MODE), p_step);
	if (!overlap_rect.has_area() || !SpxPixelQuery::load_image(p_a, p_cache) || !SpxPixelQuery::load_image(p_b, p_cache)) {
		return false;
	}
	auto matches = [&](const Vector2 &sample_pos) {
		return SpxPixelQuery::silhouette_alpha(p_a, sample_pos) > p_alpha_threshold &&
				SpxPixelQuery::silhouette_alpha(p_b, sample_pos) > p_alpha_threshold;
	};
	return any_sensing_point(overlap_rect, p_step, matches, String("SPXAlphaCollision"));
}

bool pixel_touch_enabled(SpxSprite *p_sprite) {
	return is_live_sprite(p_sprite) && !p_sprite->is_backdrop_sprite() &&
			p_sprite->get_area2d() != nullptr && p_sprite->is_trigger_enabled() && p_sprite->is_visible_in_tree();
}

} // namespace

StringName SpxSpriteMgr::default_texture_anim;

void SpxSpriteMgr::_apply_transform(SpxSprite *sprite, GdVec2 pos, GdFloat rot, GdVec2 scale, GdBool visible, GdVec2 pivot) {
	sprite->set_position(spx_to_godot_vec2(pos));
	sprite->set_rotation(rot);
	sprite->set_scale(scale);
	sprite->set_visible(visible);
	sprite->on_set_visible(visible);
	sprite->set_render_offset(spx_to_godot_vec2(pivot));
}

GdBool SpxSpriteMgr::_check_scene_color_collision(GdObj obj, const GdColor &p_target_color, GdFloat p_color_threshold, GdFloat p_alpha_threshold, const GdColor *p_sprite_color) {
	SPX_REQUIRE_SPRITE_RETURN(false)

	Snapshot self_query;
	if (!SpxPixelQuery::capture_silhouette(sprite->get_anim2d(), self_query)) {
		return false;
	}

	SpxEngine *engine = SpxEngine::get_singleton();
	auto grid = [](const Rect2 &bounds) { return SpxPixelQuery::sample_points(bounds, SENSING_POINT_MODE); };
	const Rect2i samples = clip_to_stage(grid(self_query.bounds));
	if (!samples.has_area() || !SpxPixelQuery::load_image(self_query)) {
		return false;
	}

	std::vector<Layer> scene_queries;
	scene_queries.reserve((size_t)id_objects.size() + 1);
	for (const auto &item : id_objects) {
		SpxSprite *candidate = item.value;
		Layer query;
		Snapshot &pixels = query.pixel_query;
		if (!capture_scene_target(candidate, sprite, pixels) || !samples.intersects(grid(pixels.bounds)) || !SpxPixelQuery::load_image(pixels)) {
			continue;
		}

		query.z_index = candidate->get_z_index();
		query.order = candidate->is_backdrop_sprite() ? Layer::BACKDROP : Layer::SPRITE;
		query.tree_index = candidate->get_index();
		scene_queries.push_back(std::move(query));
	}
	SpxPenMgr *pen = engine != nullptr ? engine->get_pen() : nullptr;
	Layer pen_layer;
	if (pen != nullptr && pen->capture(self_query.bounds, pen_layer.pixel_query)) {
		pen_layer.order = Layer::PEN;
		scene_queries.push_back(std::move(pen_layer));
	}
	std::sort(scene_queries.begin(), scene_queries.end(), [](const Layer &a, const Layer &b) {
		return a.in_front_of(b);
	});

	const GdFloat threshold_sq = p_color_threshold * p_color_threshold;
	auto matches = [&](const Vector2 &sample_pos) {
		Color self_color;
		if (!SpxPixelQuery::sample_premultiplied(self_query, sample_pos, self_color) || self_color.a <= p_alpha_threshold) {
			return false;
		}
		if (p_sprite_color != nullptr && color_rgb_distance_squared(*p_sprite_color, self_color) >= threshold_sq) {
			return false;
		}
		const Color scene_color = SpxPixelQuery::composite(scene_queries, sample_pos);
		return color_rgb_distance_squared(p_target_color, scene_color) < threshold_sq;
	};
	return any_sensing_point(samples, pixel_collision_sampling_step, matches, String("SPXSceneColorCollision"));
}

void SpxSpriteMgr::_remove_pixel_touches(GdObj obj) {
	std::vector<PixelTouchChange> exits;
	for (auto it = active_pixel_touches.begin(); it != active_pixel_touches.end();) {
		const SpritePair &pair = it->first;
		if (pair.id1 != obj && pair.id2 != obj) {
			++it;
			continue;
		}
		// Only the surviving sprite can receive an exit.
		const uint8_t direction = pair.id1 == obj ? SECOND_TO_FIRST : FIRST_TO_SECOND;
		if (it->second & direction) {
			exits.push_back({ pair, direction, TouchPhase::EXIT });
		}
		it = active_pixel_touches.erase(it);
	}
	_dispatch_pixel_touches(exits);
}

void SpxSpriteMgr::_update_pixel_touches() {
	if (!physicsMgr->is_collision_by_pixel || updating_pixel_touches) {
		return;
	}
	updating_pixel_touches = true;
	struct UpdateGuard {
		bool &updating;
		~UpdateGuard() { updating = false; }
	} guard{ updating_pixel_touches };
	const uint64_t generation = pixel_touch_generation;

	PixelTouchPairs pending = _detect_pixel_touches();
	if (generation != pixel_touch_generation) {
		return;
	}

	// Keep continuous directions active and leave only new directions pending.
	// Callbacks may delete sprites, so finish the diff before dispatching anything.
	std::vector<PixelTouchChange> changes;
	for (auto it = active_pixel_touches.begin(); it != active_pixel_touches.end();) {
		uint8_t kept = 0;
		if (auto next = pending.find(it->first); next != pending.end()) {
			kept = it->second & next->second;
			next->second &= ~kept;
		}
		const uint8_t removed = it->second & ~kept;
		if (removed != 0) {
			changes.push_back({ it->first, removed, TouchPhase::EXIT });
		}
		if (kept == 0) {
			it = active_pixel_touches.erase(it);
		} else {
			it->second = kept;
			++it;
		}
	}
	for (const auto &[pair, added] : pending) {
		if (added != 0) {
			changes.push_back({ pair, added, TouchPhase::ENTER });
		}
	}

	// Exits precede enters, each in stable sprite ID order.
	std::sort(changes.begin(), changes.end(), [](const PixelTouchChange &a, const PixelTouchChange &b) {
		return a.phase != b.phase ? a.phase < b.phase : a.pair < b.pair;
	});
	_dispatch_pixel_touches(changes);
}

SpxSpriteMgr::PixelTouchPairs SpxSpriteMgr::_detect_pixel_touches() {
	struct Candidate {
		GdObj id;
		Snapshot pixels;
		GdInt layer;
		GdInt mask;
	};
	std::vector<Candidate> candidates;
	candidates.reserve(id_objects.size());
	Rect2 sweep_bounds;
	GdInt layers = 0, masks = 0;
	for (const auto &item : id_objects) {
		SpxSprite *sprite = item.value;
		if (!pixel_touch_enabled(sprite)) {
			continue;
		}
		Candidate candidate;
		candidate.id = item.key;
		candidate.layer = sprite->get_trigger_layer();
		candidate.mask = sprite->get_trigger_mask();
		if ((candidate.layer == 0 && candidate.mask == 0) ||
				!capture_touch_silhouette(sprite, candidate.pixels)) {
			continue;
		}
		layers |= candidate.layer;
		masks |= candidate.mask;
		sweep_bounds = candidates.empty() ? candidate.pixels.bounds : sweep_bounds.merge(candidate.pixels.bounds);
		candidates.push_back(std::move(candidate));
	}
	PixelTouchPairs pairs;
	// No matching subscriptions means no notifications.
	if ((layers & masks) == 0) {
		return pairs;
	}

	SpxPixelQuery::ImageCache image_cache;
	const int axis = sweep_bounds.size.y > sweep_bounds.size.x ? 1 : 0;
	std::sort(candidates.begin(), candidates.end(), [axis](const Candidate &a, const Candidate &b) {
		if (a.pixels.bounds.position[axis] == b.pixels.bounds.position[axis]) {
			return a.id < b.id;
		}
		return a.pixels.bounds.position[axis] < b.pixels.bounds.position[axis];
	});

	// Sweep the wider visual axis; dense scenes can still be quadratic.
	for (size_t i = 0; i < candidates.size(); ++i) {
		Candidate &a = candidates[i];
		const real_t end = a.pixels.bounds.position[axis] + a.pixels.bounds.size[axis];
		for (size_t j = i + 1; j < candidates.size(); ++j) {
			Candidate &b = candidates[j];
			if (b.pixels.bounds.position[axis] > end) {
				break;
			}
			const SpritePair pair(a.id, b.id);
			const Candidate &first = a.id == pair.id1 ? a : b;
			const Candidate &second = a.id == pair.id1 ? b : a;
			const uint8_t directions = ((first.mask & second.layer) != 0 ? FIRST_TO_SECOND : 0) |
					((second.mask & first.layer) != 0 ? SECOND_TO_FIRST : 0);
			if (directions == 0 || !check_pixel_collision(a.pixels, b.pixels, SpxPixelQuery::DEFAULT_COLLISION_ALPHA_THRESHOLD, pixel_collision_sampling_step, &image_cache)) {
				continue;
			}
			pairs.emplace(pair, directions);
		}
	}
	return pairs;
}

void SpxSpriteMgr::_dispatch_pixel_touches(const std::vector<PixelTouchChange> &p_changes) {
	const uint64_t generation = pixel_touch_generation;
	for (const auto &[pair, directions, phase] : p_changes) {
		for (uint8_t bit : { FIRST_TO_SECOND, SECOND_TO_FIRST }) {
			if (generation != pixel_touch_generation) {
				return; // A callback reset the scene or changed the collision mode.
			}
			if ((directions & bit) == 0) {
				continue;
			}
			const GdObj source = bit == FIRST_TO_SECOND ? pair.id1 : pair.id2;
			const GdObj target = bit == FIRST_TO_SECOND ? pair.id2 : pair.id1;
			SpxSprite *src = get_sprite(source);
			if (phase == TouchPhase::EXIT) {
				if (src != nullptr) {
					SPX_CALLBACK->func_on_trigger_exit(source, target);
				}
				continue;
			}

			// A callback for the other direction may have changed either subscription.
			SpxSprite *dst = get_sprite(target);
			if (!pixel_touch_enabled(src) || !pixel_touch_enabled(dst) ||
					(src->get_trigger_mask() & dst->get_trigger_layer()) == 0) {
				continue;
			}
			// The diff emits each new direction once. Record it before a handler can delete either sprite.
			active_pixel_touches[pair] |= bit;
			SPX_CALLBACK->func_on_trigger_enter(source, target);
		}
	}
}

void SpxSpriteMgr::_register_sprite(SpxSprite *p_sprite) {
	ERR_FAIL_COND_MSG(!Thread::is_main_thread(), "SPX sprites may only be registered on the engine main thread.");
	ERR_FAIL_NULL(p_sprite);
	id_objects[p_sprite->get_gid()] = p_sprite;
}

void SpxSpriteMgr::on_awake() {
	default_texture_anim = "default";

	dont_destroy_root = memnew(Node2D);
	dont_destroy_root->set_name("dont_destroy_root");
	get_spx_root()->add_child(dont_destroy_root);

	sprite_root = memnew(Node2D);
	sprite_root->set_name("sprite_root");
	get_spx_root()->add_child(sprite_root);
}

void SpxSpriteMgr::on_start() {
	auto nodes = get_root()->find_children("*", "SpxSprite", true, false);
	for (int i = 0; i < nodes.size(); i++) {
		auto sprite = Object::cast_to<SpxSprite>(nodes[i]);
		if (sprite == nullptr) {
			continue;
		}
		Node *node = sprite;

		while (node != nullptr) {
			if (node->is_queued_for_deletion()) {
				break;
			}

			node = node->get_parent();
		}

		if (node != nullptr) {
			continue;
		}

		sprite->set_gid(get_unique_id());
		sprite->on_start();
		_register_sprite(sprite);
		auto value = sprite->get_spx_type_name();
		CharString data = value.utf8();
		SPX_CALLBACK->func_on_scene_sprite_instantiated(sprite->get_gid(), data.get_data());
	}
}

void SpxSpriteMgr::_clear_sprite_registry() {
	id_objects.clear();
	active_pixel_touches.clear();
	++pixel_touch_generation;
}

void SpxSpriteMgr::on_destroy() {
	_clear_sprite_registry();
	sprite_root = nullptr;
	dont_destroy_root = nullptr;
}

void SpxSpriteMgr::on_update(float delta) {
	_update_pixel_touches();
	auto &sorter = SpxLayerSorter::instance();
	if (!sorter.is_enabled()) {
		return;
	}

	Vector<ISortableSprite *> sortables;
	collect_sortable_sprites(sortables);
	sceneMgr->collect_sortable_sprites(sortables);
	sorter.update(sortables);
}
void SpxSpriteMgr::on_reset(int reset_code) {
	default_texture_anim = "default";
	dont_destroy_root->queue_free();
	dont_destroy_root = memnew(Node2D);
	dont_destroy_root->set_name("dont_destroy_root");
	get_spx_root()->add_child(dont_destroy_root);

	destroy_all_sprites();
}

SpxSprite *SpxSpriteMgr::get_sprite(GdObj obj) {
	ERR_FAIL_COND_V_MSG(!Thread::is_main_thread(), nullptr, "SPX sprites may only be accessed on the engine main thread.");

	auto element = id_objects.find(obj);
	SpxSprite *sprite = element ? element->value() : nullptr;
	return is_live_sprite(sprite) ? sprite : nullptr;
}

void SpxSpriteMgr::on_sprite_destroy(SpxSprite *sprite) {
	const GdObj id = sprite->get_gid();
	const bool registered = id_objects.erase(id);
	// Exit callbacks may run another update. Remove the dying sprite from
	// candidate discovery before allowing user code to run.
	_remove_pixel_touches(id);
	if (registered) {
		SPX_CALLBACK->func_on_sprite_destroyed(id);
	}
}

void SpxSpriteMgr::on_trigger_enter(GdInt self_id, GdInt other_id) {
	// Area2D drives shape events; pixel events use the visual sweep.
	if (!physicsMgr->is_collision_by_pixel) {
		SPX_CALLBACK->func_on_trigger_enter(self_id, other_id);
	}
}

void SpxSpriteMgr::on_trigger_exit(GdInt self_id, GdInt other_id) {
	if (!physicsMgr->is_collision_by_pixel) {
		SPX_CALLBACK->func_on_trigger_exit(self_id, other_id);
	}
}

void SpxSpriteMgr::reset_pixel_touches() {
	std::vector<PixelTouchChange> exits;
	exits.reserve(active_pixel_touches.size());
	for (const auto &[pair, directions] : active_pixel_touches) {
		exits.push_back({ pair, directions, TouchPhase::EXIT });
	}
	active_pixel_touches.clear();
	++pixel_touch_generation;
	_dispatch_pixel_touches(exits);
}

// sprite
GdInt SpxSpriteMgr::_create_sprite(GdString path, GdVec2 pos, GdBool is_backdrop) {
	ERR_FAIL_COND_V_MSG(!Thread::is_main_thread(), NULL_OBJECT_ID, "SPX sprites may only be created on the engine main thread.");

	const String path_str = SpxStr(path);
	SpxSprite *sprite = nullptr;
	if (path_str == "") {
		sprite = memnew(SpxSprite);
		Node2D *render_root = memnew(Node2D);
		render_root->set_name("RenderRoot");
		sprite->add_child(render_root);
		AnimatedSprite2D *animated_sprite = memnew(AnimatedSprite2D);
		animated_sprite->set_name("Anim2D");
		render_root->add_child(animated_sprite);
		Area2D *area = memnew(Area2D);
		area->set_name("Area2D");
		sprite->add_child(area);
		CollisionShape2D *area_collision_shape = memnew(CollisionShape2D);
		area_collision_shape->set_name("Trigger2D");
		const Ref<CircleShape2D> area_shape = memnew(CircleShape2D);
		area_shape->set_radius(10.0f);
		area_collision_shape->set_shape(area_shape);
		area->add_child(area_collision_shape);
		CollisionShape2D *body_collision_shape = memnew(CollisionShape2D);
		body_collision_shape->set_name("Collider2D");
		const Ref<CircleShape2D> body_shape = memnew(CircleShape2D);
		body_shape->set_radius(10.0f);
		body_collision_shape->set_shape(body_shape);
		sprite->add_child(body_collision_shape);
	} else {
		// load from path
		Ref<PackedScene> scene = ResourceLoader::load(path_str);
		if (scene.is_null()) {
			print_error("Failed to load sprite scene " + path_str);
			return NULL_OBJECT_ID;
		} else {
			Node *node = scene->instantiate();
			if (node == nullptr) {
				print_error("Failed to instantiate sprite scene " + path_str);
				return NULL_OBJECT_ID;
			}
			sprite = dynamic_cast<SpxSprite *>(node);
			if (sprite == nullptr) {
				print_error("Failed to load sprite scene, type invalid " + path_str);
				memdelete(node);
				return NULL_OBJECT_ID;
			}
		}
	}

	sprite->set_position(spx_to_godot_vec2(pos));
	sprite->set_backdrop(is_backdrop);
	sprite->set_gid(get_unique_id());
	sprite_root->add_child(sprite);
	sprite->on_start();
	_register_sprite(sprite);
	SPX_CALLBACK->func_on_sprite_ready(sprite->get_gid());
	return sprite->get_gid();
}

void SpxSpriteMgr::destroy_all_sprites() {
	ERR_FAIL_COND_MSG(!Thread::is_main_thread(), "SPX sprites may only be destroyed on the engine main thread.");

	sprite_root->queue_free();
	sprite_root = memnew(Node2D);
	sprite_root->set_name("sprite_root");
	get_spx_root()->add_child(sprite_root);

	_clear_sprite_registry();
}

void SpxSpriteMgr::collect_sortable_sprites(Vector<ISortableSprite *> &out) {
	for (auto &pair : id_objects) {
		if (is_live_sprite(pair.value)) {
			out.push_back(pair.value);
		}
	}
}

void SpxSpriteMgr::set_dont_destroy_on_load(GdObj obj) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->get_parent()->remove_child(sprite);
	dont_destroy_root->add_child(sprite);
}

void SpxSpriteMgr::set_process(GdObj obj, GdBool is_on) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_process(is_on);
}

void SpxSpriteMgr::set_physic_process(GdObj obj, GdBool is_on) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_physics_process(is_on);
}

void SpxSpriteMgr::set_type_name(GdObj obj, GdString type_name) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_type_name(type_name);
}

void SpxSpriteMgr::set_pivot(GdObj obj, GdVec2 pivot) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_render_offset(spx_to_godot_vec2(pivot));
}

GdVec2 SpxSpriteMgr::get_pivot(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return godot_to_spx_vec2(sprite->get_render_offset());
}

void SpxSpriteMgr::set_child_position(GdObj obj, GdString path, GdVec2 pos) {
	SPX_REQUIRE_SPRITE_VOID()
	auto *child = Object::cast_to<Node2D>(sprite->get_node_or_null(SpxStr(path)));
	if (child != nullptr) {
		child->set_position(spx_to_godot_vec2(pos));
	}
}

GdVec2 SpxSpriteMgr::get_child_position(GdObj obj, GdString path) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	auto *child = Object::cast_to<Node2D>(sprite->get_node_or_null(SpxStr(path)));
	if (child != nullptr) {
		auto pos = child->get_position();
		return godot_to_spx_vec2(pos);
	}
	return GdVec2();
}

void SpxSpriteMgr::set_child_rotation(GdObj obj, GdString path, GdFloat rot) {
	SPX_REQUIRE_SPRITE_VOID()
	auto *child = Object::cast_to<Node2D>(sprite->get_node_or_null(SpxStr(path)));
	if (child != nullptr) {
		child->set_rotation(rot);
	}
}

GdFloat SpxSpriteMgr::get_child_rotation(GdObj obj, GdString path) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	auto *child = Object::cast_to<Node2D>(sprite->get_node_or_null(SpxStr(path)));
	if (child != nullptr) {
		return child->get_rotation();
	}
	return 0;
}

void SpxSpriteMgr::set_child_scale(GdObj obj, GdString path, GdVec2 scale) {
	SPX_REQUIRE_SPRITE_VOID()
	auto *child = Object::cast_to<Node2D>(sprite->get_node_or_null(SpxStr(path)));
	if (child != nullptr) {
		child->set_scale(scale);
	}
}

GdVec2 SpxSpriteMgr::get_child_scale(GdObj obj, GdString path) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	auto *child = Object::cast_to<Node2D>(sprite->get_node_or_null(SpxStr(path)));
	if (child != nullptr) {
		return child->get_scale();
	}
	return GdVec2();
}

GdBool SpxSpriteMgr::check_collision(GdObj obj, GdObj target, GdBool is_src_trigger, GdBool is_dst_trigger) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	SPX_REQUIRE_TARGET_SPRITE_RETURN(target, false)
	return sprite->check_collision(sprite_target, is_src_trigger, is_dst_trigger);
}

GdBool SpxSpriteMgr::check_collision_with_point(GdObj obj, GdVec2 point, GdBool is_click_query) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	point = spx_to_godot_vec2(point);

	if (is_click_query && !sprite->is_visible_in_tree()) {
		return false;
	}

	Snapshot query;
	// Scratch keeps point sensing and click picking distinct:
	// - click queries respect visibility and ghost alpha
	// - sensing queries ignore both and use the sprite silhouette directly
	if (SpxPixelQuery::capture(sprite->get_anim2d(), is_click_query, query) && SpxPixelQuery::load_image(query)) {
		Color color;
		return SpxPixelQuery::sample(query, point, color) && color.a > 0.0f;
	}

	// Keep point-query fallbacks aligned with the trigger footprint used by SPX's
	// mouse/tap detection, even when the pixel path is unavailable.
	return sprite->check_collision_with_point(point, true);
}

void SpxSpriteMgr::set_debug_collision_visible(GdObj obj, GdBool visible) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_debug_collision_visible(visible);
}

GdBool SpxSpriteMgr::is_debug_collision_visible(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_debug_collision_visible();
}

GdInt SpxSpriteMgr::create_backdrop(GdString path) {
	return _create_sprite(path, GdVec2(), true);
}

GdInt SpxSpriteMgr::create_sprite(GdString path, GdVec2 pos) {
	return _create_sprite(path, pos, false);
}

GdObj SpxSpriteMgr::create_bare_sprite(GdVec2 pos) {
	return _create_sprite("", pos, false);
}

GdInt SpxSpriteMgr::clone_sprite(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(NULL_OBJECT_ID)
	SpxSprite *cloned = dynamic_cast<SpxSprite *>(sprite->duplicate());
	if (unlikely(!cloned)) {
		ERR_PRINT("Failed to clone sprite with GID: " + itos(obj));
		return NULL_OBJECT_ID;
	}
	cloned->set_gid(get_unique_id());
	sprite_root->add_child(cloned);
	_register_sprite(cloned);
	cloned->on_start();
	SPX_CALLBACK->func_on_sprite_ready(cloned->get_gid());
	return cloned->get_gid();
}

GdBool SpxSpriteMgr::destroy_sprite(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	sprite->set_block_signals(true);
	sprite->queue_free();
	return true;
}
GdBool SpxSpriteMgr::is_sprite_alive(GdObj obj) {
	return get_sprite(obj) != nullptr;
}

void SpxSpriteMgr::set_position(GdObj obj, GdVec2 pos) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_position(spx_to_godot_vec2(pos));
}

void SpxSpriteMgr::set_transform(GdObj obj, GdVec2 pos, GdFloat rot, GdVec2 scale, GdBool visible, GdVec2 pivot) {
	SPX_REQUIRE_SPRITE_VOID()
	_apply_transform(sprite, pos, rot, scale, visible, pivot);
}

GdVec2 SpxSpriteMgr::get_position(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	auto pos = sprite->get_position();
	return godot_to_spx_vec2(pos);
}

void SpxSpriteMgr::set_rotation(GdObj obj, GdFloat rot) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_rotation(rot);
}

GdFloat SpxSpriteMgr::get_rotation(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_rotation();
}

void SpxSpriteMgr::set_scale(GdObj obj, GdVec2 scale) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_scale(scale);
}

GdVec2 SpxSpriteMgr::get_scale(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return sprite->get_scale();
}

void SpxSpriteMgr::set_render_scale(GdObj obj, GdVec2 scale) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_render_scale(scale);
}

GdVec2 SpxSpriteMgr::get_render_scale(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return sprite->get_render_scale();
}

void SpxSpriteMgr::set_color(GdObj obj, GdColor color) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_color(color);
}

GdColor SpxSpriteMgr::get_color(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdColor())
	return sprite->get_color();
}

void SpxSpriteMgr::set_material_shader(GdObj obj, GdString path) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_material_shader(path);
}

GdString SpxSpriteMgr::get_material_shader(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdString())
	return sprite->get_material_shader();
}

void SpxSpriteMgr::set_material_params(GdObj obj, GdString effect, GdFloat amount) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_material_params(effect, amount);
}

GdFloat SpxSpriteMgr::get_material_params(GdObj obj, GdString effect) {
	SPX_REQUIRE_SPRITE_RETURN(GdFloat())
	return sprite->get_material_params(effect);
}

void SpxSpriteMgr::set_material_params_vec(GdObj obj, GdString effect, GdFloat x, GdFloat y, GdFloat z, GdFloat w) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_material_params_vec4(effect, GdVec4(x, y, z, w));
}

void SpxSpriteMgr::set_material_params_vec4(GdObj obj, GdString effect, GdVec4 vec4) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_material_params_vec4(effect, vec4);
}

GdVec4 SpxSpriteMgr::get_material_params_vec4(GdObj obj, GdString effect) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec4())
	return sprite->get_material_params_vec4(effect);
}

void SpxSpriteMgr::set_material_params_color(GdObj obj, GdString effect, GdColor color) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_material_params_color(effect, color);
}

GdColor SpxSpriteMgr::get_material_params_color(GdObj obj, GdString effect) {
	SPX_REQUIRE_SPRITE_RETURN(GdColor())
	return sprite->get_material_params_color(effect);
}

void SpxSpriteMgr::set_texture_atlas(GdObj obj, GdString path, GdRect2 rect2) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_texture_atlas(path, rect2);
}

void SpxSpriteMgr::set_texture(GdObj obj, GdString path) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_texture(path);
}

void SpxSpriteMgr::set_texture_atlas_direct(GdObj obj, GdString path, GdRect2 rect2) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_texture_atlas_direct(path, rect2, true);
}

void SpxSpriteMgr::set_texture_direct(GdObj obj, GdString path) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_texture_direct(path, true);
}

GdString SpxSpriteMgr::get_texture(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdString())
	return sprite->get_texture();
}

void SpxSpriteMgr::set_visible(GdObj obj, GdBool visible) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_visible(visible);
	sprite->on_set_visible(visible);
}

GdBool SpxSpriteMgr::get_visible(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_visible();
}

GdInt SpxSpriteMgr::get_z_index(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_z_index();
}

void SpxSpriteMgr::set_z_index(GdObj obj, GdInt z) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_z_index(z);
}

void SpxSpriteMgr::play_anim(GdObj obj, GdString p_name, GdFloat p_speed, GdBool isLoop, GdBool p_revert) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->play_anim(p_name, p_speed, isLoop, p_revert);
}

void SpxSpriteMgr::play_backwards_anim(GdObj obj, GdString p_name) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->play_backwards_anim(p_name);
}

void SpxSpriteMgr::pause_anim(GdObj obj) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->pause_anim();
}

void SpxSpriteMgr::stop_anim(GdObj obj) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->stop_anim();
}

GdBool SpxSpriteMgr::is_playing_anim(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_playing_anim();
}

void SpxSpriteMgr::set_anim(GdObj obj, GdString p_name) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_anim(p_name);
}

GdString SpxSpriteMgr::get_anim(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdString())
	return sprite->get_anim();
}

void SpxSpriteMgr::set_anim_frame(GdObj obj, GdInt p_frame) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_anim_frame(p_frame);
}

GdInt SpxSpriteMgr::get_anim_frame(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_anim_frame();
}

void SpxSpriteMgr::set_anim_speed_scale(GdObj obj, GdFloat p_speed_scale) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_anim_speed_scale(p_speed_scale);
}

GdFloat SpxSpriteMgr::get_anim_speed_scale(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(1.0)
	return sprite->get_anim_speed_scale();
}
GdFloat SpxSpriteMgr::get_anim_playing_speed(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(1.0)
	return sprite->get_anim_playing_speed();
}

void SpxSpriteMgr::set_anim_centered(GdObj obj, GdBool p_center) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_anim_centered(p_center);
}

GdBool SpxSpriteMgr::is_anim_centered(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_anim_centered();
}

void SpxSpriteMgr::set_anim_offset(GdObj obj, GdVec2 p_offset) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_anim_offset(spx_to_godot_vec2(p_offset));
}

GdVec2 SpxSpriteMgr::get_anim_offset(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return godot_to_spx_vec2(sprite->get_anim_offset());
}

void SpxSpriteMgr::set_anim_flip_h(GdObj obj, GdBool p_flip) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_anim_flip_h(p_flip);
}

GdBool SpxSpriteMgr::is_anim_flipped_h(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_anim_flipped_h();
}

void SpxSpriteMgr::set_anim_flip_v(GdObj obj, GdBool p_flip) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_anim_flip_v(p_flip);
}

GdBool SpxSpriteMgr::is_anim_flipped_v(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_anim_flipped_v();
}

GdString SpxSpriteMgr::get_current_anim_name(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdString())
	return sprite->get_current_anim_name();
}

void SpxSpriteMgr::set_velocity(GdObj obj, GdVec2 velocity) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_velocity(spx_to_godot_vec2(velocity));
}

GdVec2 SpxSpriteMgr::get_velocity(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	auto val = sprite->get_velocity();
	return godot_to_spx_vec2(val);
}

GdBool SpxSpriteMgr::is_on_floor(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_on_floor();
}

GdBool SpxSpriteMgr::is_on_floor_only(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_on_floor_only();
}

GdBool SpxSpriteMgr::is_on_wall(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_on_wall();
}

GdBool SpxSpriteMgr::is_on_wall_only(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_on_wall_only();
}

GdBool SpxSpriteMgr::is_on_ceiling(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_on_ceiling();
}

GdBool SpxSpriteMgr::is_on_ceiling_only(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_on_ceiling_only();
}

GdVec2 SpxSpriteMgr::get_last_motion(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return godot_to_spx_vec2(sprite->get_last_motion());
}

GdVec2 SpxSpriteMgr::get_position_delta(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return godot_to_spx_vec2(sprite->get_position_delta());
}

GdVec2 SpxSpriteMgr::get_floor_normal(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return godot_to_spx_vec2(sprite->get_floor_normal());
}

GdVec2 SpxSpriteMgr::get_wall_normal(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return godot_to_spx_vec2(sprite->get_wall_normal());
}

GdVec2 SpxSpriteMgr::get_real_velocity(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(GdVec2())
	return godot_to_spx_vec2(sprite->get_real_velocity());
}

void SpxSpriteMgr::move_and_slide(GdObj obj) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->move_and_slide();
}

void SpxSpriteMgr::set_gravity(GdObj obj, GdFloat gravity) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_gravity(gravity);
}

GdFloat SpxSpriteMgr::get_gravity(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_gravity();
}

void SpxSpriteMgr::set_mass(GdObj obj, GdFloat mass) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_mass(mass);
}

GdFloat SpxSpriteMgr::get_mass(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_mass();
}

void SpxSpriteMgr::add_force(GdObj obj, GdVec2 force) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->add_force(spx_to_godot_vec2(force));
}

void SpxSpriteMgr::add_impulse(GdObj obj, GdVec2 impulse) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->add_impulse(spx_to_godot_vec2(impulse));
}

void SpxSpriteMgr::set_physics_mode(GdObj obj, GdInt mode) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_physics_mode(mode);
}

GdInt SpxSpriteMgr::get_physics_mode(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_physics_mode();
}

void SpxSpriteMgr::set_use_gravity(GdObj obj, GdBool enabled) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_use_gravity(enabled);
}

GdBool SpxSpriteMgr::is_use_gravity(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_use_gravity();
}

void SpxSpriteMgr::set_gravity_scale(GdObj obj, GdFloat scale) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_gravity_scale(scale);
}

GdFloat SpxSpriteMgr::get_gravity_scale(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(1.0f)
	return sprite->get_gravity_scale();
}

void SpxSpriteMgr::set_drag(GdObj obj, GdFloat drag) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_drag(drag);
}

GdFloat SpxSpriteMgr::get_drag(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0.0f)
	return sprite->get_drag();
}

void SpxSpriteMgr::set_friction(GdObj obj, GdFloat friction) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_friction(friction);
}

GdFloat SpxSpriteMgr::get_friction(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0.0f)
	return sprite->get_friction();
}

void SpxSpriteMgr::set_collision_layer(GdObj obj, GdInt layer) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_collision_layer((uint32_t)layer);
}

GdInt SpxSpriteMgr::get_collision_layer(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_collision_layer();
}

void SpxSpriteMgr::set_collision_mask(GdObj obj, GdInt mask) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_collision_mask((uint32_t)mask);
}

GdInt SpxSpriteMgr::get_collision_mask(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_collision_mask();
}

void SpxSpriteMgr::set_trigger_layer(GdObj obj, GdInt layer) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_trigger_layer(layer);
}

GdInt SpxSpriteMgr::get_trigger_layer(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_trigger_layer();
}

void SpxSpriteMgr::set_trigger_mask(GdObj obj, GdInt mask) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_trigger_mask(mask);
}

GdInt SpxSpriteMgr::get_trigger_mask(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(0)
	return sprite->get_trigger_mask();
}

void SpxSpriteMgr::clear_collider_shape(GdObj obj, GdBool is_trigger) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->clear_collider_shape(is_trigger);
}

void SpxSpriteMgr::set_collider_rect(GdObj obj, GdVec2 center, GdVec2 size) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_collider_rect(center, size);
}

void SpxSpriteMgr::set_collider_circle(GdObj obj, GdVec2 center, GdFloat radius) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_collider_circle(center, radius);
}
void SpxSpriteMgr::set_collider_capsule(GdObj obj, GdVec2 center, GdVec2 size) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_collider_capsule(center, size);
}

void SpxSpriteMgr::set_collider_polygon(GdObj obj, GdVec2 center, GdArray points) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_collider_polygon(center, points);
}

void SpxSpriteMgr::set_collision_enabled(GdObj obj, GdBool enabled) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_collision_enabled(enabled);
}

GdBool SpxSpriteMgr::is_collision_enabled(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_collision_enabled();
}

void SpxSpriteMgr::set_trigger_rect(GdObj obj, GdVec2 center, GdVec2 size) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_trigger_rect(center, size);
}

void SpxSpriteMgr::set_auto_trigger_rect(GdObj obj, GdVec2 center, GdVec2 padded_size, GdFloat padding) {
	SPX_REQUIRE_SPRITE_VOID()
	// The physics trigger includes the onTouchStart margin. Edge queries use the costume bounds.
	const Vector2 costume_size = padded_size - Vector2(padding, padding);
	const Rect2 costume_bounds(-costume_size * 0.5, costume_size);
	sprite->set_trigger_rect(center, padded_size, &costume_bounds);
}

void SpxSpriteMgr::set_trigger_circle(GdObj obj, GdVec2 center, GdFloat radius) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_trigger_circle(center, radius);
}

void SpxSpriteMgr::set_trigger_capsule(GdObj obj, GdVec2 center, GdVec2 size) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_trigger_capsule(center, size);
}

void SpxSpriteMgr::set_trigger_polygon(GdObj obj, GdVec2 center, GdArray points) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_trigger_polygon(center, points);
}

void SpxSpriteMgr::set_trigger_enabled(GdObj obj, GdBool trigger) {
	SPX_REQUIRE_SPRITE_VOID()
	sprite->set_trigger_enabled(trigger);
}

GdBool SpxSpriteMgr::is_trigger_enabled(GdObj obj) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	return sprite->is_trigger_enabled();
}

GdBool SpxSpriteMgr::check_collision_by_color(GdObj obj, GdColor color, GdFloat color_threshold, GdFloat alpha_threshold) {
	return _check_scene_color_collision(obj, color, color_threshold, alpha_threshold);
}

GdBool SpxSpriteMgr::check_collision_by_colors(GdObj obj, GdColor sprite_color, GdColor target_color, GdFloat color_threshold, GdFloat alpha_threshold) {
	return _check_scene_color_collision(obj, target_color, color_threshold, alpha_threshold, &sprite_color);
}

GdBool SpxSpriteMgr::check_collision_by_alpha(GdObj obj, GdFloat alpha_threshold) {
	SPX_REQUIRE_SPRITE_RETURN(false)

	Snapshot self_query;
	if (!SpxPixelQuery::capture_silhouette(sprite->get_anim2d(), self_query) || !SpxPixelQuery::load_image(self_query)) {
		return false;
	}

	for (const auto &item : id_objects) {
		SpxSprite *candidate = item.value;
		Snapshot target_query;
		if (capture_scene_target(candidate, sprite, target_query) &&
				check_pixel_collision(self_query, target_query, alpha_threshold, pixel_collision_sampling_step)) {
			return true;
		}
	}
	return false;
}

GdBool SpxSpriteMgr::check_collision_with_sprite(GdObj obj, GdObj obj_b, GdFloat alpha_threshold, GdBool use_pixels) {
	SPX_REQUIRE_SPRITE_RETURN(false)
	SPX_REQUIRE_TARGET_SPRITE_RETURN(obj_b, false)
	if (!sprite->is_visible_in_tree() || !sprite_target->is_visible_in_tree()) {
		return false;
	}

	// Touch sensing uses the same trigger shapes as on_trigger_enter. Body
	// colliders may be smaller or absent for sprites with physics disabled.
	if (!use_pixels) {
		return sprite->check_collision(sprite_target, true, true);
	}

	Snapshot self_query;
	Snapshot target_query;
	return capture_touch_silhouette(sprite, self_query) &&
			capture_touch_silhouette(sprite_target, target_query) &&
			check_pixel_collision(self_query, target_query, alpha_threshold, pixel_collision_sampling_step);
}
