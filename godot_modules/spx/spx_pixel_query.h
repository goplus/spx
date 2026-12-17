/**************************************************************************/
/*  spx_pixel_query.h                                                     */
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

#ifndef SPX_PIXEL_QUERY_H
#define SPX_PIXEL_QUERY_H

#include "scene/2d/animated_sprite_2d.h"

#include <array>
#include <cstdint>
#include <optional>
#include <unordered_map>
#include <vector>

namespace SpxPixelQuery {

constexpr real_t DEFAULT_COLLISION_ALPHA_THRESHOLD = 0.007;

enum class SamplePointMode {
	INTEGER,
	PIXEL_CENTER,
};

enum class ImageFilterMode {
	NEAREST,
	LINEAR,
};

// Effect type only; execution order is explicit in the shader and query pipeline.
enum class ShapeEffectType : uint8_t {
	NONE,
	MOSAIC,
	PIXELATE,
	WHIRL,
	FISHEYE,
	COUNT,
};

// Per-query values and strong resource references, with no manager or sprite
// ownership. Images are fetched lazily, only after the world bounds overlap.
struct Snapshot {
	Ref<Texture2D> texture;
	Ref<Image> image;
	Rect2 bounds;
	Rect2 local_rect;
	Transform2D inverse_transform;
	Vector2i image_size;
	// Preserve atlas mapping and source size for shader-equivalent transforms on cropped frames.
	Vector4 atlas_uv_rect = Vector4(0, 0, 1, 1);
	Vector2 shape_effect_texture_size;
	Vector4 repeat_scale = Vector4(1, 1, 0, 0);
	CanvasItem::TextureRepeat texture_repeat = CanvasItem::TEXTURE_REPEAT_DISABLED;
	bool atlas_texture = false;
	real_t collision_alpha_scale = 1.0f;
	// Indexed by effect type. Shader execution order is independent of this storage.
	std::array<real_t, static_cast<size_t>(ShapeEffectType::COUNT)> shape_effects{};
	// Preserve the resolved render filter so bitmap and SVG silhouettes are sampled consistently.
	ImageFilterMode image_filter = ImageFilterMode::NEAREST;
	bool flip_h = false;
	bool flip_v = false;
	// Transparent render targets store premultiplied RGB, unlike costume images.
	bool image_premultiplied = false;

	std::optional<real_t> get_shape_effect(ShapeEffectType p_type) const {
		const size_t index = static_cast<size_t>(p_type);
		if (index >= shape_effects.size() || shape_effects[index] == 0.0f) {
			return std::nullopt;
		}
		return shape_effects[index];
	}
	void set_shape_effect(ShapeEffectType p_type, real_t p_amount) {
		const size_t index = static_cast<size_t>(p_type);
		if (p_type != ShapeEffectType::NONE && index < shape_effects.size()) {
			shape_effects[index] = p_amount;
		}
	}
	bool has_repeat_transform() const {
		return repeat_scale != Vector4(1, 1, 0, 0);
	}
};

struct ImageEntry {
	// Keeps pointer keys alive for this pass.
	Ref<Texture2D> texture;
	Ref<Image> image;
	uint64_t version;
};

using ImageCache = std::unordered_map<const Texture2D *, ImageEntry>;

struct Layer {
	enum Order {
		BACKDROP,
		PEN,
		SPRITE,
	};

	Snapshot pixel_query;
	int z_index = 0;
	Order order = SPRITE;
	int tree_index = 0;
	bool in_front_of(const Layer &p_other) const;
};

Ref<Texture2D> frame_texture(AnimatedSprite2D *p_animation);
Rect2 local_rect(AnimatedSprite2D *p_animation, const Vector2 &p_texture_size);
Rect2 world_bounds(const Transform2D &p_transform, const Rect2 &p_local_rect);
bool capture(AnimatedSprite2D *p_animation, bool p_apply_collision_alpha, Snapshot &r_snapshot);
inline bool capture_silhouette(AnimatedSprite2D *p_animation, Snapshot &r_snapshot) {
	return capture(p_animation, false, r_snapshot) && r_snapshot.bounds.has_area();
}
bool load_image(Snapshot &r_snapshot, ImageCache *p_cache = nullptr);

// INTEGER samples world coordinates n; PIXEL_CENTER samples n + 0.5 in the
// same coordinate system. Both grids have unit spacing but differ in phase.
Rect2i sample_points(const Rect2 &p_bounds, SamplePointMode p_mode);
Rect2i overlap(const Rect2 &p_a, const Rect2 &p_b, SamplePointMode p_mode);
Vector2 sample_point(const Vector2i &p_grid_position, SamplePointMode p_mode);
template <typename Predicate>
bool any_sample_point(const Rect2i &p_rect, SamplePointMode p_mode, int p_step, const Predicate &p_matches) {
	const int64_t end_x = int64_t(p_rect.position.x) + p_rect.size.x;
	const int64_t end_y = int64_t(p_rect.position.y) + p_rect.size.y;
	for (int64_t x = p_rect.position.x; x < end_x; x += p_step) {
		for (int64_t y = p_rect.position.y; y < end_y; y += p_step) {
			if (p_matches(sample_point(Vector2i((int)x, (int)y), p_mode))) {
				return true;
			}
		}
	}
	return false;
}

// load_image must succeed first. Apply inverse transform, pivot/centering and
// texture flips in normalized coordinates before selecting the nearest texel.
bool sample(const Snapshot &p_snapshot, const Vector2 &p_world_pos, Color &r_color);
bool sample_premultiplied(const Snapshot &p_snapshot, const Vector2 &p_world_pos, Color &r_color);

// Silhouettes use normalized texture coordinates. NEAREST checks the base
// texel; LINEAR checks all four neighbors so scaled SVG edges are retained.
real_t silhouette_alpha(const Snapshot &p_snapshot, const Vector2 &p_world_pos);

// A single covered pixel has a valid zero-size box. No pixels means no bounds.
std::optional<Rect2> silhouette_bounds(Snapshot &r_snapshot, const Transform2D &p_transform);

// Layers arrive front-to-back (descending z, stage order, then tree index).
// Scratch composites their premultiplied colors over a white clear color.
Color composite(const std::vector<Layer> &p_layers, const Vector2 &p_world_pos);

} // namespace SpxPixelQuery

#endif // SPX_PIXEL_QUERY_H
