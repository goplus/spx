/**************************************************************************/
/*  spx_pixel_query.cpp                                                   */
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

#include "spx_pixel_query.h"

#include "core/math/geometry_2d.h"
#include "scene/main/viewport.h"
#include "scene/resources/atlas_texture.h"
#include "scene/resources/material.h"
#include "servers/rendering_server.h"
#include "spx_image_texture.h"

#include <algorithm>
#include <utility>

namespace SpxPixelQuery {

bool Layer::in_front_of(const Layer &p_other) const {
	if (z_index != p_other.z_index) {
		return z_index > p_other.z_index;
	}
	if (order != p_other.order) {
		return order > p_other.order;
	}
	return tree_index > p_other.tree_index;
}

using ShaderDefaultValues = HashMap<StringName, Variant>;
static HashMap<ObjectID, ShaderDefaultValues> shader_default_cache;

static void invalidate_shader_defaults(uint64_t p_shader_id) {
	shader_default_cache.erase(ObjectID(p_shader_id));
}

static Variant get_cached_shader_default(const Ref<Shader> &p_shader, const StringName &p_parameter) {
	// Shader defaults stay stable until the resource emits changed.
	const ObjectID shader_id = p_shader->get_instance_id();
	ShaderDefaultValues *entry = shader_default_cache.getptr(shader_id);
	if (entry == nullptr) {
		shader_default_cache.insert(shader_id, ShaderDefaultValues());
		entry = shader_default_cache.getptr(shader_id);
		p_shader->connect_changed(callable_mp_static(invalidate_shader_defaults).bind(uint64_t(shader_id)), Object::CONNECT_ONE_SHOT);
	}

	const Variant *cached = entry->getptr(p_parameter);
	if (cached != nullptr) {
		return *cached;
	}
	const Variant value = RenderingServer::get_singleton()->shader_get_parameter_default(p_shader->get_rid(), p_parameter);
	entry->insert(p_parameter, value);
	return value;
}

Ref<Texture2D> frame_texture(AnimatedSprite2D *p_anim2d) {
	if (!p_anim2d) {
		return Ref<Texture2D>();
	}

	Ref<SpriteFrames> frames = p_anim2d->get_sprite_frames();
	if (frames.is_null()) {
		return Ref<Texture2D>();
	}

	const StringName current_animation = p_anim2d->get_animation();
	const int current_frame = p_anim2d->get_frame();
	if (!frames->has_animation(current_animation) || current_frame < 0 ||
			current_frame >= frames->get_frame_count(current_animation)) {
		return Ref<Texture2D>();
	}

	return frames->get_frame_texture(current_animation, current_frame);
}

Rect2 local_rect(AnimatedSprite2D *p_anim2d, const Vector2 &p_texture_size) {
	Vector2 ofs = p_anim2d->get_offset();
	if (p_anim2d->is_centered()) {
		ofs -= p_texture_size / 2.0;
	}
	return Rect2(ofs, p_texture_size);
}

Rect2 world_bounds(const Transform2D &p_transform, const Rect2 &p_local_rect) {
	return p_transform.xform(p_local_rect);
}

static bool capture_material(AnimatedSprite2D *p_anim2d, bool p_apply_collision_alpha, Snapshot &r_query) {
	const Ref<ShaderMaterial> material = p_anim2d->get_material();
	if (material.is_null()) {
		return true;
	}
	const Ref<Shader> shader = material->get_shader();
	if (shader.is_null()) {
		return true;
	}

	auto parameter = [&](const StringName &name) {
		const Variant value = material->get_shader_parameter(name);
		return value.get_type() == Variant::NIL ? get_cached_shader_default(shader, name) : value;
	};
	auto amount = [&](const StringName &name) -> real_t {
		const Variant value = parameter(name);
		return value.get_type() == Variant::FLOAT || value.get_type() == Variant::INT ? (real_t)(double)value : 0.0f;
	};
	auto read_vector = [&](const StringName &name, Vector4 &r_value) {
		const Variant value = parameter(name);
		if (value.get_type() == Variant::VECTOR4) {
			r_value = value;
		}
	};

	if (p_apply_collision_alpha) {
		r_query.collision_alpha_scale = CLAMP(1.0f - amount(SNAME("alpha_amount")), 0.0f, 1.0f);
		if (r_query.collision_alpha_scale <= 0.0f) {
			return false;
		}
	}
	read_vector(SNAME("atlas_uv_rect2"), r_query.atlas_uv_rect);
	read_vector(SNAME("repeat_scale"), r_query.repeat_scale);
	r_query.set_shape_effect(ShapeEffectType::MOSAIC, amount(SNAME("uv_amount")));
	r_query.set_shape_effect(ShapeEffectType::PIXELATE, amount(SNAME("pixleate_amount")));
	r_query.set_shape_effect(ShapeEffectType::WHIRL, amount(SNAME("whirl_amount")));
	r_query.set_shape_effect(ShapeEffectType::FISHEYE, amount(SNAME("fisheye_amount")));
	return true;
}

static _FORCE_INLINE_ CanvasItem::TextureRepeat resolved_texture_repeat(AnimatedSprite2D *p_anim2d) {
	const CanvasItem::TextureRepeat texture_repeat = p_anim2d->get_texture_repeat_in_tree();
	if (texture_repeat != CanvasItem::TEXTURE_REPEAT_PARENT_NODE) {
		return texture_repeat;
	}

	Viewport *viewport = p_anim2d->get_viewport();
	if (viewport == nullptr) {
		return CanvasItem::TEXTURE_REPEAT_DISABLED;
	}
	switch (viewport->get_default_canvas_item_texture_repeat()) {
		case Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_REPEAT_ENABLED:
			return CanvasItem::TEXTURE_REPEAT_ENABLED;
		case Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_REPEAT_MIRROR:
			return CanvasItem::TEXTURE_REPEAT_MIRROR;
		default:
			return CanvasItem::TEXTURE_REPEAT_DISABLED;
	}
}

static _FORCE_INLINE_ ImageFilterMode resolved_image_filter(AnimatedSprite2D *p_anim2d) {
	const CanvasItem::TextureFilter texture_filter = p_anim2d->get_texture_filter_in_tree();
	if (texture_filter == CanvasItem::TEXTURE_FILTER_PARENT_NODE) {
		// An all-parent chain stays unresolved on CanvasItem; rendering falls back
		// to the viewport default instead.
		Viewport *viewport = p_anim2d->get_viewport();
		if (viewport != nullptr) {
			const Viewport::DefaultCanvasItemTextureFilter viewport_filter = viewport->get_default_canvas_item_texture_filter();
			if (viewport_filter == Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_FILTER_LINEAR ||
					viewport_filter == Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_FILTER_LINEAR_WITH_MIPMAPS) {
				return ImageFilterMode::LINEAR;
			}
		}
		return ImageFilterMode::NEAREST;
	}

	if (texture_filter == CanvasItem::TEXTURE_FILTER_LINEAR ||
			texture_filter == CanvasItem::TEXTURE_FILTER_LINEAR_WITH_MIPMAPS ||
			texture_filter == CanvasItem::TEXTURE_FILTER_LINEAR_WITH_MIPMAPS_ANISOTROPIC) {
		return ImageFilterMode::LINEAR;
	}
	return ImageFilterMode::NEAREST;
}

bool capture(AnimatedSprite2D *p_anim2d, bool p_apply_collision_alpha, Snapshot &r_query) {
	r_query = Snapshot();
	if (!p_anim2d || !capture_material(p_anim2d, p_apply_collision_alpha, r_query)) {
		return false;
	}

	r_query.texture = frame_texture(p_anim2d);
	if (r_query.texture.is_null()) {
		return false;
	}

	const Vector2 texture_size = r_query.texture->get_size();
	AtlasTexture *atlas_texture = Object::cast_to<AtlasTexture>(r_query.texture.ptr());
	r_query.atlas_texture = atlas_texture != nullptr;
	r_query.shape_effect_texture_size = atlas_texture != nullptr && atlas_texture->get_atlas().is_valid() ?
			atlas_texture->get_atlas()->get_size() : texture_size;
	r_query.local_rect = local_rect(p_anim2d, texture_size);
	const Transform2D transform = p_anim2d->get_global_transform();
	r_query.bounds = world_bounds(transform, r_query.local_rect);
	r_query.inverse_transform = transform.affine_inverse();
	r_query.image_size = Vector2i((int)texture_size.x, (int)texture_size.y);
	// Follow the resolved render filter instead of guessing from a file name.
	// Visual loading configures bitmaps as nearest and SVGs as linear.
	r_query.image_filter = resolved_image_filter(p_anim2d);
	r_query.texture_repeat = resolved_texture_repeat(p_anim2d);
	r_query.flip_h = p_anim2d->is_flipped_h();
	r_query.flip_v = p_anim2d->is_flipped_v();
	return true;
}

bool load_image(Snapshot &r_query, ImageCache *p_cache) {
	if (r_query.image.is_valid()) {
		return true;
	}
	if (r_query.texture.is_null()) {
		return false;
	}

	const SpxImageTexture *texture = p_cache != nullptr ? dynamic_cast<const SpxImageTexture *>(r_query.texture.ptr()) : nullptr;
	const uint64_t version = texture != nullptr ? texture->image_version() : 0;
	if (texture != nullptr) {
		const auto it = p_cache->find(texture);
		if (it != p_cache->end() && it->second.version == version) {
			r_query.image = it->second.image;
		}
	}
	if (r_query.image.is_null()) {
		r_query.image = r_query.texture->get_image();
		if (texture != nullptr) {
			if (r_query.image.is_valid()) {
				(*p_cache)[texture] = { r_query.texture, r_query.image, version };
			} else {
				p_cache->erase(texture);
			}
		}
	}
	if (r_query.image.is_null()) {
		return false;
	}

	r_query.image_size = r_query.image->get_size();
	return true;
}

Rect2i sample_points(const Rect2 &p_rect, SamplePointMode p_mode) {
	Vector2i begin;
	Vector2i end;
	if (p_mode == SamplePointMode::INTEGER) {
		// Snap outward and include both integer endpoints.
		begin = Vector2i(
				(int)Math::floor(p_rect.position.x),
				(int)Math::floor(p_rect.position.y));
		end = Vector2i(
				(int)Math::ceil(p_rect.position.x + p_rect.size.x) + 1,
				(int)Math::ceil(p_rect.position.y + p_rect.size.y) + 1);
	} else {
		// Keep only n + 0.5 centers contained by the original bounds.
		begin = Vector2i(
				(int)Math::ceil(p_rect.position.x - 0.5f),
				(int)Math::ceil(p_rect.position.y - 0.5f));
		end = Vector2i(
				(int)Math::floor(p_rect.position.x + p_rect.size.x - 0.5f) + 1,
				(int)Math::floor(p_rect.position.y + p_rect.size.y - 0.5f) + 1);
	}

	return Rect2i(begin, Vector2i(MAX(end.x - begin.x, 0), MAX(end.y - begin.y, 0)));
}

Rect2i overlap(const Rect2 &p_a, const Rect2 &p_b, SamplePointMode p_mode) {
	return sample_points(p_a, p_mode).intersection(sample_points(p_b, p_mode));
}

Vector2 sample_point(const Vector2i &p_grid_position, SamplePointMode p_mode) {
	// Rect2i stores grid indices; the mode determines their world-space offset.
	const real_t offset = p_mode == SamplePointMode::PIXEL_CENTER ? 0.5f : 0.0f;
	return Vector2(p_grid_position) + Vector2(offset, offset);
}

// Transform normalized sprite-local UVs in shader order.
namespace ShapeEffectTransform {
static _FORCE_INLINE_ Vector2 to_shader_uv(const Snapshot &p_query, const Vector2 &p_normalized) {
	return Vector2(
			p_query.atlas_uv_rect.x + p_normalized.x * p_query.atlas_uv_rect.z,
			p_query.atlas_uv_rect.y + p_normalized.y * p_query.atlas_uv_rect.w);
}

static _FORCE_INLINE_ Vector2 from_shader_uv(const Snapshot &p_query, const Vector2 &p_uv) {
	return Vector2(
			(p_uv.x - p_query.atlas_uv_rect.x) / p_query.atlas_uv_rect.z,
			(p_uv.y - p_query.atlas_uv_rect.y) / p_query.atlas_uv_rect.w);
}

Vector2 apply_mosaic(const Snapshot &p_query, Vector2 p_normalized) {
	const std::optional<real_t> mosaic_amount = p_query.get_shape_effect(ShapeEffectType::MOSAIC);
	if (!mosaic_amount.has_value()) {
		return p_normalized;
	}
	// Mosaic uses local UVs; pixelation follows in atlas UVs.
	Vector2 uv = p_normalized * (*mosaic_amount + 1.0f);
	uv.x = Math::fposmod(uv.x, 1.0f);
	uv.y = Math::fposmod(uv.y, 1.0f);
	return uv;
}

Vector2 apply_pixelate(const Snapshot &p_query, Vector2 p_normalized) {
	const std::optional<real_t> pixelate_amount = p_query.get_shape_effect(ShapeEffectType::PIXELATE);
	if (!pixelate_amount.has_value()) {
		return p_normalized;
	}
	if (MIN(p_query.shape_effect_texture_size.x, p_query.shape_effect_texture_size.y) <= 0 ||
			p_query.atlas_uv_rect.z == 0.0f || p_query.atlas_uv_rect.w == 0.0f) {
		return p_normalized;
	}

	// Match the shader's atlas-texel block calculation.
	const Vector2 texel_size(1.0f / p_query.shape_effect_texture_size.x,
			1.0f / p_query.shape_effect_texture_size.y);
	const Vector2 uv = to_shader_uv(p_query, p_normalized);
	const Vector2 texture_uv(Math::floor(uv.x / texel_size.x), Math::floor(uv.y / texel_size.y));
	const Vector2 offset(
			texture_uv.x - *pixelate_amount * Math::floor(texture_uv.x / *pixelate_amount),
			texture_uv.y - *pixelate_amount * Math::floor(texture_uv.y / *pixelate_amount));
	Vector2 target((texture_uv.x - offset.x) * texel_size.x,
			(texture_uv.y - offset.y) * texel_size.y);
	target += texel_size * (*pixelate_amount * 0.5f);
	return from_shader_uv(p_query, target);
}

Vector2 apply_whirl(const Snapshot &p_query, Vector2 p_normalized) {
	const std::optional<real_t> whirl_amount = p_query.get_shape_effect(ShapeEffectType::WHIRL);
	if (!whirl_amount.has_value()) {
		return p_normalized;
	}

	const Vector2 center(0.5f, 0.5f);
	const Vector2 offset = p_normalized - center;
	const real_t whirl_factor = MAX(1.0f - offset.length() / 0.5f, 0.0f);
	const real_t whirl_actual = -*whirl_amount * whirl_factor * whirl_factor;
	const real_t sin_whirl = Math::sin(whirl_actual);
	const real_t cos_whirl = Math::cos(whirl_actual);
	return center + Vector2(
			cos_whirl * offset.x + sin_whirl * offset.y,
			-sin_whirl * offset.x + cos_whirl * offset.y);
}

Vector2 apply_fisheye(const Snapshot &p_query, Vector2 p_normalized) {
	const std::optional<real_t> fisheye_amount = p_query.get_shape_effect(ShapeEffectType::FISHEYE);
	if (!fisheye_amount.has_value()) {
		return p_normalized;
	}
	const Vector2 center(0.5f, 0.5f);
	const Vector2 offset = (p_normalized - center) / 0.5f;
	const real_t offset_length = offset.length();
	// The shader adds one to the radial exponent.
	const real_t fish_eye_power = *fisheye_amount + 1.0f;
	if (offset_length == 0.0f) {
		// Keep the center fixed and avoid normalizing a zero vector.
		return p_normalized;
	}

	const real_t radius = Math::pow(MIN(offset_length, 1.0f), fish_eye_power) * MAX(1.0f, offset_length);
	const Vector2 unit = offset / offset_length;
	return center + radius * unit * 0.5f;
}
} // namespace ShapeEffectTransform

static _FORCE_INLINE_ real_t wrap_uv(real_t p_value, CanvasItem::TextureRepeat p_repeat) {
	switch (p_repeat) {
		case CanvasItem::TEXTURE_REPEAT_ENABLED:
			return Math::fposmod(p_value, 1.0f);
		case CanvasItem::TEXTURE_REPEAT_MIRROR: {
			const real_t value = Math::fposmod(p_value, 2.0f);
			return value <= 1.0f ? value : 2.0f - value;
		}
		default:
			return CLAMP(p_value, 0.0f, 1.0f);
	}
}

static _FORCE_INLINE_ Vector2 transform_uv(const Snapshot &p_query, Vector2 uv) {
	// Keep shader order explicit. An unchanged UV of 1 samples the final texel
	// even on repeating textures.
	const Vector2 input = uv;
	uv = ShapeEffectTransform::apply_mosaic(p_query, uv);
	uv = ShapeEffectTransform::apply_pixelate(p_query, uv);
	uv = ShapeEffectTransform::apply_whirl(p_query, uv);
	uv = ShapeEffectTransform::apply_fisheye(p_query, uv);
	if (!p_query.has_repeat_transform() && uv == input) {
		return uv;
	}

	// Cropped atlas frames must never sample a neighboring frame.
	const auto repeat = p_query.atlas_texture ? CanvasItem::TEXTURE_REPEAT_DISABLED : p_query.texture_repeat;
	uv.x = wrap_uv(uv.x * p_query.repeat_scale.x + p_query.repeat_scale.z, repeat);
	uv.y = wrap_uv(uv.y * p_query.repeat_scale.y + p_query.repeat_scale.w, repeat);
	return uv;
}

static _FORCE_INLINE_ bool to_normalized_image_coord(const Snapshot &p_query, const Vector2 &p_world_pos, Vector2 &r_normalized) {
	if (MIN(p_query.image_size.x, p_query.image_size.y) <= 0) {
		return false;
	}

	const Vector2 image_pos = p_query.inverse_transform.xform(p_world_pos) - p_query.local_rect.position;
	r_normalized = Vector2(
			image_pos.x / (real_t)p_query.image_size.x,
			image_pos.y / (real_t)p_query.image_size.y);
	if (p_query.flip_h) {
		r_normalized.x = 1.0f - r_normalized.x;
	}
	if (p_query.flip_v) {
		r_normalized.y = 1.0f - r_normalized.y;
	}
	if (r_normalized.x < 0.0f || r_normalized.x > 1.0f ||
			r_normalized.y < 0.0f || r_normalized.y > 1.0f) {
		return false;
	}
	r_normalized = transform_uv(p_query, r_normalized);
	return true;
}

static _FORCE_INLINE_ Vector2i scratch_sample_pixel(const Snapshot &p_query, const Vector2 &p_normalized) {
	return Vector2i(
			(int)Math::floor(p_normalized.x * (real_t)(p_query.image_size.x - 1)),
			(int)Math::floor(p_normalized.y * (real_t)(p_query.image_size.y - 1)));
}

static _FORCE_INLINE_ Vector2i rendered_sample_pixel(const Snapshot &p_query, const Vector2 &p_normalized) {
	return Vector2i(
			CLAMP((int)Math::floor(p_normalized.x * (real_t)p_query.image_size.x), 0, p_query.image_size.x - 1),
			CLAMP((int)Math::floor(p_normalized.y * (real_t)p_query.image_size.y), 0, p_query.image_size.y - 1));
}

enum class SampleGrid {
	SCRATCH,
	RENDERED,
};

static bool sample_with_grid(
		const Snapshot &p_query,
		const Vector2 &p_world_pos,
		Color &r_color,
		SampleGrid p_grid) {
	Vector2 normalized;
	if (!to_normalized_image_coord(p_query, p_world_pos, normalized)) {
		return false;
	}
	const Vector2i pixel = p_grid == SampleGrid::RENDERED ?
			rendered_sample_pixel(p_query, normalized) :
			scratch_sample_pixel(p_query, normalized);
	r_color = p_query.image->get_pixel(pixel.x, pixel.y);
	r_color.a *= p_query.collision_alpha_scale;
	return true;
}

bool sample(
		const Snapshot &p_query,
		const Vector2 &p_world_pos,
		Color &r_color) {
	// Shape effects transform UVs, but Scratch CPU queries keep their size-1 texel grid.
	return sample_with_grid(p_query, p_world_pos, r_color, SampleGrid::SCRATCH);
}

static bool sample_premultiplied_with_grid(
		const Snapshot &p_query,
		const Vector2 &p_world_pos,
		Color &r_color,
		SampleGrid p_grid) {
	if (!sample_with_grid(p_query, p_world_pos, r_color, p_grid)) {
		return false;
	}
	const real_t rgb_scale = p_query.image_premultiplied ? p_query.collision_alpha_scale : r_color.a;
	r_color.r *= rgb_scale;
	r_color.g *= rgb_scale;
	r_color.b *= rgb_scale;
	return true;
}

bool sample_premultiplied(
		const Snapshot &p_query,
		const Vector2 &p_world_pos,
		Color &r_color) {
	return sample_premultiplied_with_grid(p_query, p_world_pos, r_color, SampleGrid::SCRATCH);
}

static _FORCE_INLINE_ real_t image_alpha(const Snapshot &p_query, int p_x, int p_y) {
	if (!Rect2i(Vector2i(), p_query.image_size).has_point(Vector2i(p_x, p_y))) {
		return 0.0f;
	}
	return p_query.image->get_pixel(p_x, p_y).a;
}

static real_t silhouette_alpha_at_uv(const Snapshot &p_query, const Vector2 &p_uv, ImageFilterMode p_filter) {
	const Vector2i pixel = scratch_sample_pixel(p_query, p_uv);
	const int px = pixel.x;
	const int py = pixel.y;
	real_t alpha = image_alpha(p_query, px, py);
	if (p_filter == ImageFilterMode::LINEAR) {
		// Silhouette sensing tests coverage, so any covered neighbor is sufficient.
		alpha = MAX(alpha, image_alpha(p_query, px + 1, py));
		alpha = MAX(alpha, image_alpha(p_query, px, py + 1));
		alpha = MAX(alpha, image_alpha(p_query, px + 1, py + 1));
	}
	return alpha;
}

real_t silhouette_alpha(const Snapshot &p_query, const Vector2 &p_world_pos) {
	Vector2 normalized;
	if (p_query.image.is_null() || !to_normalized_image_coord(p_query, p_world_pos, normalized)) {
		return 0.0f;
	}
	return silhouette_alpha_at_uv(p_query, normalized, p_query.image_filter) * p_query.collision_alpha_scale;
}

static Vector<Vector2> build_silhouette_hull(const Snapshot &p_query, bool p_distorted) {
	const Vector2 size = p_query.image_size;
	// Scratch extracts the outline with linear coverage, then transforms the
	// centers of covered pixels. Interior points cannot change the extrema.
	auto covered = [&](int x, int y) {
		Vector2 uv = Vector2(x, y) / size;
		if (p_distorted) {
			uv = transform_uv(p_query, uv);
		}
		return silhouette_alpha_at_uv(p_query, uv, ImageFilterMode::LINEAR) > DEFAULT_COLLISION_ALPHA_THRESHOLD;
	};

	Vector<Vector2> points;
	for (int y = 0; y < p_query.image_size.y; ++y) {
		int left = 0;
		while (left < p_query.image_size.x && !covered(left, y)) {
			++left;
		}
		if (left == p_query.image_size.x) {
			continue;
		}
		int right = p_query.image_size.x - 1;
		while (right > left && !covered(right, y)) {
			--right;
		}
		points.push_back(Vector2(left + 0.5f, y + 0.5f) / size);
		if (right != left) {
			points.push_back(Vector2(right + 0.5f, y + 0.5f) / size);
		}
	}
	return Geometry2D::convex_hull(std::move(points));
}

std::optional<Rect2> silhouette_bounds(Snapshot &r_query, const Transform2D &p_transform) {
	// Only plain SPX images own an invalidation-aware cache. Atlas regions
	// and shader-distorted silhouettes must follow the current frame and UVs.
	const bool distorted = r_query.has_repeat_transform() ||
			std::any_of(r_query.shape_effects.begin(), r_query.shape_effects.end(), [](real_t amount) { return amount != 0; });
	SpxImageTexture *texture = distorted ? nullptr : dynamic_cast<SpxImageTexture *>(r_query.texture.ptr());
	Vector<Vector2> hull;
	if (texture && texture->get_silhouette_hull()) {
		hull = *texture->get_silhouette_hull();
	} else {
		if (!load_image(r_query)) {
			return std::nullopt;
		}
		hull = build_silhouette_hull(r_query, distorted);
		if (texture) {
			texture->set_silhouette_hull(hull);
		}
	}
	if (hull.is_empty()) {
		return std::nullopt;
	}

	// Transform the hull before taking its bounds so rotated transparent
	// corners never count as contact.
	const Vector2 start = r_query.local_rect.position;
	const Vector2 end = r_query.local_rect.get_end();
	const Vector2 origin(r_query.flip_h ? end.x : start.x, r_query.flip_v ? end.y : start.y);
	const Vector2 size = r_query.local_rect.size * Vector2(r_query.flip_h ? -1 : 1, r_query.flip_v ? -1 : 1);
	const Vector2 first = p_transform.xform(origin + hull[0] * size);
	Rect2 bounds(first, Vector2());
	for (int i = 1; i < hull.size(); ++i) {
		bounds.expand_to(p_transform.xform(origin + hull[i] * size));
	}
	return bounds;
}

Color composite(
		const std::vector<Layer> &p_queries,
		const Vector2 &p_world_pos) {
	Color composed_color(0.0f, 0.0f, 0.0f, 0.0f);
	real_t remaining_alpha = 1.0f;

	for (const Layer &query : p_queries) {
		if (remaining_alpha <= 0.0f) {
			break;
		}
		const Rect2 &bounds = query.pixel_query.bounds;
		const Vector2 bounds_end = bounds.position + bounds.size;
		// Normalized texture sampling accepts both edges, unlike Rect2::has_point().
		if (p_world_pos.x < bounds.position.x || p_world_pos.x > bounds_end.x ||
				p_world_pos.y < bounds.position.y || p_world_pos.y > bounds_end.y) {
			continue;
		}

		Color sample_color;
		const bool rendered_grid = query.order == Layer::BACKDROP && !query.pixel_query.atlas_texture &&
				query.pixel_query.has_repeat_transform();
		const SampleGrid sample_grid = rendered_grid ? SampleGrid::RENDERED : SampleGrid::SCRATCH;
		if (!sample_premultiplied_with_grid(query.pixel_query, p_world_pos, sample_color, sample_grid) || sample_color.a <= 0.0f) {
			continue;
		}

		composed_color.r += sample_color.r * remaining_alpha;
		composed_color.g += sample_color.g * remaining_alpha;
		composed_color.b += sample_color.b * remaining_alpha;
		remaining_alpha *= 1.0f - sample_color.a;
	}

	// Scratch blends the remaining transparent area over a white clear color.
	composed_color.r += remaining_alpha;
	composed_color.g += remaining_alpha;
	composed_color.b += remaining_alpha;
	composed_color.a = 1.0f - remaining_alpha;
	return composed_color;
}

} // namespace SpxPixelQuery
