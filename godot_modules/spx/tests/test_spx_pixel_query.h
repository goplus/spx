/**************************************************************************/
/*  test_spx_pixel_query.h                                                */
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

#ifndef TEST_SPX_PIXEL_QUERY_H
#define TEST_SPX_PIXEL_QUERY_H

#include "../spx_image_texture.h"
#include "../spx_pixel_query.h"
#include "scene/main/viewport.h"
#include "scene/resources/atlas_texture.h"
#include "scene/resources/image_texture.h"
#include "scene/resources/material.h"
#include "scene/resources/placeholder_textures.h"
#include "scene/resources/shader.h"
#include "servers/rendering_server.h"
#include "spx_test_fixtures.h"
#include "tests/test_macros.h"

#include <algorithm>
#include <climits>

namespace TestSpxPixelQuery {

TEST_CASE("[SPX] Pixel sensing supports integer and center sample grids") {
	const Rect2 bounds(-0.6, -0.6, 3.2, 3.2);
	const Rect2i integer_points = SpxPixelQuery::sample_points(bounds, SpxPixelQuery::SamplePointMode::INTEGER);
	Vector<Vector2> visited;
	CHECK_FALSE(SpxPixelQuery::any_sample_point(integer_points, SpxPixelQuery::SamplePointMode::INTEGER, 2, [&](Vector2 point) {
		visited.push_back(point);
		return false;
	}));
	REQUIRE(visited.size() == 9);
	CHECK(visited[0] == Vector2(-1, -1));
	CHECK(visited[1] == Vector2(-1, 1));
	CHECK(visited[2] == Vector2(-1, 3));
	CHECK(visited[3] == Vector2(1, -1));
	CHECK(visited[8] == Vector2(3, 3));

	// Center sampling keeps the step but shifts the entire grid by half a unit.
	const Rect2i center_points = SpxPixelQuery::sample_points(bounds, SpxPixelQuery::SamplePointMode::PIXEL_CENTER);
	visited.clear();
	CHECK_FALSE(SpxPixelQuery::any_sample_point(center_points, SpxPixelQuery::SamplePointMode::PIXEL_CENTER, 2, [&](Vector2 point) {
		visited.push_back(point);
		return false;
	}));
	REQUIRE(visited.size() == 4);
	CHECK(visited[0] == Vector2(-0.5, -0.5));
	CHECK(visited[1] == Vector2(-0.5, 1.5));
	CHECK(visited[2] == Vector2(1.5, -0.5));
	CHECK(visited[3] == Vector2(1.5, 1.5));
}

TEST_CASE("[SPX] Pixel sampling handles steps and rectangle ends beyond integer coordinates") {
	for (SpxPixelQuery::SamplePointMode mode : { SpxPixelQuery::SamplePointMode::INTEGER, SpxPixelQuery::SamplePointMode::PIXEL_CENTER }) {
		for (const Rect2i &rect : { Rect2i(1, 1, 2, 2), Rect2i(INT_MAX - 1, INT_MAX - 1, 4, 4) }) {
			int visits = 0;
			CHECK_FALSE(SpxPixelQuery::any_sample_point(rect, mode, INT_MAX, [&](Vector2) {
				// Stop a regressed overflow loop before it can hang the test process.
				return ++visits > 1;
			}));
			CHECK(visits == 1);
		}
	}
}

TEST_CASE("[SPX] Silhouette sampling follows nearest and linear image filters") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(3, 2, false, Image::FORMAT_RGBA8);
	snapshot.image->fill(Color(0, 0, 0, 0));
	snapshot.image->set_pixel(2, 0, Color(1, 0, 0, 1));
	snapshot.image_size = snapshot.image->get_size();
	snapshot.local_rect = Rect2(0, 0, 3, 2);

	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(2, 0.5)) == 0.0f);
	snapshot.image_filter = SpxPixelQuery::ImageFilterMode::LINEAR;
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(2, 0.5)) == 1.0f);
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(3, 0.5)) == 1.0f);
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(2, 2)) == 0.0f);
	snapshot.image_filter = SpxPixelQuery::ImageFilterMode::NEAREST;
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(3, 0.5)) == 1.0f);
	snapshot.collision_alpha_scale = 0.5f;
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(3, 0.5)) == doctest::Approx(0.5));
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(4.6, 0.5)) == 0.0f);
	SpxPixelQuery::Snapshot empty_image;
	CHECK(SpxPixelQuery::silhouette_alpha(empty_image, Vector2()) == 0.0f);
	empty_image.image = Image::create_empty(1, 1, false, Image::FORMAT_RGBA8);
	empty_image.image_size = Vector2i(1, 0);
	CHECK(SpxPixelQuery::silhouette_alpha(empty_image, Vector2()) == 0.0f);
}

TEST_CASE("[SPX] Pixel sampling applies flips after inverse transforms") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(2, 1, false, Image::FORMAT_RGBA8);
	snapshot.image->set_pixel(0, 0, Color(1, 0, 0, 1));
	snapshot.image->set_pixel(1, 0, Color(0, 1, 0, 1));
	snapshot.image_size = Vector2i(2, 1);
	snapshot.inverse_transform = Transform2D(0, Vector2(-10, 0));
	Color color;
	CHECK(SpxPixelQuery::sample(snapshot, Vector2(10, 0.5), color));
	CHECK(color == Color(1, 0, 0, 1));
	snapshot.flip_h = true;
	snapshot.collision_alpha_scale = 0.5;
	CHECK(SpxPixelQuery::sample_premultiplied(snapshot, Vector2(10, 0.5), color));
	CHECK(color == Color(0, 0.5, 0, 0.5));
	CHECK_FALSE(SpxPixelQuery::sample(snapshot, Vector2(12.5, 0.5), color));
	SpxPixelQuery::Snapshot empty_image;
	empty_image.image = Image::create_empty(1, 1, false, Image::FORMAT_RGBA8);
	CHECK_FALSE(SpxPixelQuery::sample(empty_image, Vector2(), color));
}

TEST_CASE("[SPX] Pixel sampling applies the sprite whirl transform") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(5, 5, false, Image::FORMAT_RGBA8);
	snapshot.image->fill(Color(0, 0, 0, 0));
	// At radius 0.25, 2*pi radians rotates the sample by -90 degrees.
	snapshot.image->set_pixel(3, 1, Color(0, 1, 0, 1));
	snapshot.image->set_pixel(3, 2, Color(0, 1, 0, 1));
	snapshot.image_size = snapshot.image->get_size();
	snapshot.local_rect = Rect2(0, 0, 5, 5);
	const Vector2 sample_position(2.5, 1.25);
	Color color;
	CHECK_FALSE(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL).has_value());
	REQUIRE(SpxPixelQuery::sample(snapshot, sample_position, color));
	CHECK(color.a == 0.0f);

	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL, Math_TAU);
	REQUIRE(SpxPixelQuery::sample(snapshot, sample_position, color));
	CHECK(color == Color(0, 1, 0, 1));
}

static SpxPixelQuery::Snapshot uv_gradient_snapshot(int p_size) {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(p_size, p_size, false, Image::FORMAT_RGBAF);
	snapshot.image_size = Vector2i(p_size, p_size);
	snapshot.shape_effect_texture_size = Vector2(p_size, p_size);
	snapshot.local_rect = Rect2(0, 0, p_size, p_size);
	for (int y = 0; y < p_size; ++y) {
		for (int x = 0; x < p_size; ++x) {
			snapshot.image->set_pixel(x, y, Color((real_t)(x + 1) / p_size, (real_t)(y + 1) / p_size, 0, 1));
		}
	}
	return snapshot;
}

TEST_CASE("[SPX] Pixelate follows the SPX shader's texture-texel block formula") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(8, 4, false, Image::FORMAT_RGBAF);
	snapshot.image_size = Vector2i(8, 4);
	snapshot.shape_effect_texture_size = Vector2(8, 4);
	snapshot.local_rect = Rect2(0, 0, 8, 4);
	for (int y = 0; y < 4; ++y) {
		for (int x = 0; x < 8; ++x) {
			snapshot.image->set_pixel(x, y, Color((real_t)(x + 1) / 8, (real_t)(y + 1) / 4, 0, 1));
		}
	}
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 2.0f);
	Color color;
	// amount=2 groups shader UV samples by two physical texture texels.
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(4, 1), color));
	CHECK(color.r == doctest::Approx(0.625));
	CHECK(color.g == doctest::Approx(0.25));
}

TEST_CASE("[SPX] Effect UVs follow texture repeat and cropped-atlas boundaries") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(4, 1, false, Image::FORMAT_RGBAF);
	snapshot.image->set_pixel(0, 0, Color(1, 0, 0, 1));
	snapshot.image->set_pixel(1, 0, Color(0, 1, 0, 1));
	snapshot.image->set_pixel(2, 0, Color(0, 0, 1, 1));
	snapshot.image->set_pixel(3, 0, Color(1, 1, 1, 1));
	snapshot.image_size = Vector2i(4, 1);
	snapshot.shape_effect_texture_size = Vector2(4, 1);
	snapshot.local_rect = Rect2(0, 0, 4, 1);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 8.0f);

	Color color;
	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(3.5, 0.5), color));
	CHECK(color == Color(1, 0, 0, 1));

	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_DISABLED;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(3.5, 0.5), color));
	CHECK(color == Color(1, 1, 1, 1));

	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_MIRROR;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(3.5, 0.5), color));
	CHECK(color == Color(1, 1, 1, 1));

	// AtlasTexture images are cropped, so transformed UVs clamp to this frame.
	snapshot.atlas_texture = true;
	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(3.5, 0.5), color));
	CHECK(color == Color(1, 1, 1, 1));
	snapshot.atlas_texture = false;
	for (CanvasItem::TextureRepeat repeat : {
			 CanvasItem::TEXTURE_REPEAT_PARENT_NODE,
			 static_cast<CanvasItem::TextureRepeat>(CanvasItem::TEXTURE_REPEAT_MAX) }) {
		snapshot.texture_repeat = repeat;
		REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(3.5, 0.5), color));
		CHECK(color == Color(1, 1, 1, 1));
	}

	SpxPixelQuery::Snapshot mirrored = uv_gradient_snapshot(4);
	mirrored.texture_repeat = CanvasItem::TEXTURE_REPEAT_MIRROR;
	mirrored.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 12.0f);
	REQUIRE(SpxPixelQuery::sample(mirrored, Vector2(0.5, 0.5), color));
	CHECK(color == mirrored.image->get_pixel(1, 1));
}

TEST_CASE("[SPX] Pixel queries apply plain-texture repeat transforms without shape effects") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(4, 1, false, Image::FORMAT_RGBAF);
	snapshot.image->set_pixel(0, 0, Color(1, 0, 0, 1));
	snapshot.image->set_pixel(1, 0, Color(0, 1, 0, 1));
	snapshot.image->set_pixel(2, 0, Color(0, 0, 1, 1));
	snapshot.image->set_pixel(3, 0, Color(1, 1, 1, 1));
	snapshot.image_size = Vector2i(4, 1);
	snapshot.local_rect = Rect2(0, 0, 4, 1);
	snapshot.repeat_scale = Vector4(2, 1, 0, 0);

	Color color;
	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(3, 0.5), color));
	CHECK(color == Color(0, 1, 0, 1));

	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_DISABLED;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(3, 0.5), color));
	CHECK(color == Color(1, 1, 1, 1));

	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_MIRROR;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(3, 0.5), color));
	CHECK(color == Color(0, 1, 0, 1));

	snapshot.repeat_scale = Vector4(1, 1, -0.5, 0);
	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(1, 0.5), color));
	CHECK(color == Color(0, 0, 1, 1));
}

TEST_CASE("[SPX] Silhouette queries apply repeat transforms without shape effects") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(4, 1, false, Image::FORMAT_RGBA8);
	snapshot.image->fill(Color(0, 0, 0, 0));
	snapshot.image->set_pixel(1, 0, Color(1, 1, 1, 1));
	snapshot.image_size = Vector2i(4, 1);
	snapshot.local_rect = Rect2(0, 0, 4, 1);
	snapshot.repeat_scale = Vector4(2, 1, 0, 0);
	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;

	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(3, 0.5)) == 1.0f);
}

TEST_CASE("[SceneTree][SPX] Silhouette bounds respect flips and UV transforms on a shared texture") {
	Ref<Image> image = Image::create_empty(4, 4, false, Image::FORMAT_RGBA8);
	image->fill(Color(0, 0, 0, 0));
	image->set_pixel(3, 3, Color(1, 1, 1));
	SpxPixelQuery::Snapshot plain;
	plain.texture = SpxImageTexture::create_from_image(image);
	plain.local_rect = Rect2(0, 0, 4, 4);
	auto bounds = [](SpxPixelQuery::Snapshot &snapshot) {
		return SpxPixelQuery::silhouette_bounds(snapshot, Transform2D());
	};

	// A single covered pixel has a position even though its bounds have no area.
	const Rect2 corner(3.5, 3.5, 0, 0);
	auto first = plain;
	CHECK(bounds(first) == corner);
	auto flipped = plain;
	flipped.flip_h = flipped.flip_v = true;
	CHECK(bounds(flipped) == Rect2(0.5, 0.5, 0, 0));
	CHECK(flipped.image.is_null()); // The cached outline avoids a second readback.

	auto repeated = plain;
	repeated.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;
	repeated.repeat_scale = Vector4(1, 1, 0.25, 0.25);
	CHECK(bounds(repeated) == Rect2(2.5, 2.5, 0, 0));
	auto mosaic = plain;
	mosaic.set_shape_effect(SpxPixelQuery::ShapeEffectType::MOSAIC, 1.0f);
	CHECK_FALSE(bounds(mosaic).has_value());
	CHECK(bounds(plain) == corner);
}

TEST_CASE("[SPX] Silhouette sampling follows transformed UV addressing and nearest texels") {
	SpxPixelQuery::Snapshot repeated;
	repeated.image = Image::create_empty(4, 1, false, Image::FORMAT_RGBAF);
	repeated.image->fill(Color(0, 0, 0, 0));
	repeated.image->set_pixel(0, 0, Color(1, 1, 1, 1));
	repeated.image_size = Vector2i(4, 1);
	repeated.shape_effect_texture_size = Vector2(4, 1);
	repeated.local_rect = Rect2(0, 0, 4, 1);
	repeated.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;
	repeated.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 8.0f);
	CHECK(SpxPixelQuery::silhouette_alpha(repeated, Vector2(3.5, 0.5)) == 1.0f);

	repeated.texture_repeat = CanvasItem::TEXTURE_REPEAT_DISABLED;
	CHECK(SpxPixelQuery::silhouette_alpha(repeated, Vector2(3.5, 0.5)) == 0.0f);

	SpxPixelQuery::Snapshot nearest;
	nearest.image = Image::create_empty(10, 10, false, Image::FORMAT_RGBAF);
	nearest.image->fill(Color(0, 0, 0, 0));
	nearest.image->set_pixel(4, 4, Color(1, 1, 1, 1));
	nearest.image_size = Vector2i(10, 10);
	nearest.shape_effect_texture_size = Vector2(10, 10);
	nearest.local_rect = Rect2(0, 0, 10, 10);
	nearest.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 2.0f);
	CHECK(SpxPixelQuery::silhouette_alpha(nearest, Vector2(4, 5)) == 1.0f);
	nearest.image_filter = SpxPixelQuery::ImageFilterMode::LINEAR;
	CHECK(SpxPixelQuery::silhouette_alpha(nearest, Vector2(4, 5)) == 1.0f);
}

TEST_CASE("[SPX] Pixelate skips atlas transforms when source dimensions are degenerate") {
	Color color;
	{
		SpxPixelQuery::Snapshot snapshot = uv_gradient_snapshot(4);
		snapshot.shape_effect_texture_size = Vector2(0, 4);
		snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 2.0f);
		REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(2, 2), color));
		CHECK(color == snapshot.image->get_pixel(1, 1));
	}
	{
		SpxPixelQuery::Snapshot snapshot = uv_gradient_snapshot(4);
		snapshot.atlas_uv_rect.z = 0.0f;
		snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 2.0f);
		REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(2, 2), color));
		CHECK(color == snapshot.image->get_pixel(1, 1));
	}
	{
		SpxPixelQuery::Snapshot snapshot = uv_gradient_snapshot(4);
		snapshot.atlas_uv_rect.w = 0.0f;
		snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 2.0f);
		REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(2, 2), color));
		CHECK(color == snapshot.image->get_pixel(1, 1));
	}
}

TEST_CASE("[SPX] Shape effects preserve Scratch nearest sampling when UV is unchanged") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(32, 32, false, Image::FORMAT_RGBA8);
	snapshot.image->fill(Color(0, 0, 0, 0));
	snapshot.image->set_pixel(9, 0, Color(1, 1, 1, 1));
	snapshot.image_size = snapshot.image->get_size();
	snapshot.local_rect = Rect2(0, 0, 32, 32);
	const Vector2 sample_position(10, 1); // UV (0.3125, 0.03125) is outside the whirl radius.
	Color color;

	REQUIRE(SpxPixelQuery::sample(snapshot, sample_position, color));
	CHECK(color.a == 1.0f);
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, sample_position) == 1.0f);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL, 1.0f);
	REQUIRE(SpxPixelQuery::sample(snapshot, sample_position, color));
	CHECK(color.a == 1.0f);
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, sample_position) == 1.0f);
}

TEST_CASE("[SPX] Shape effects preserve unchanged UV endpoints and wrap transformed endpoints") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(4, 4, false, Image::FORMAT_RGBA8);
	snapshot.image->fill(Color(0, 0, 0, 0));
	for (int y = 0; y < 4; ++y) {
		snapshot.image->set_pixel(3, y, Color(1, 1, 1, 1));
	}
	snapshot.image_size = snapshot.image->get_size();
	snapshot.shape_effect_texture_size = snapshot.image_size;
	snapshot.local_rect = Rect2(-2, -2, 4, 4);
	snapshot.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;
	Color color;

	// Whirl does not move UV (1, 0.5), so the right endpoint remains the last column.
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL, 1.0f);
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(2, 0), color));
	CHECK(color.a == 1.0f);
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(2, 0)) == 1.0f);

	// Pixelation moves an interior UV to 1.0, which repeat addressing wraps to column zero.
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL, 0.0f);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 8.0f);
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(0, 0), color));
	CHECK(color.a == 0.0f);
	CHECK(SpxPixelQuery::silhouette_alpha(snapshot, Vector2(0, 0)) == 0.0f);
}

TEST_CASE("[SPX] Shape effect NONE has no value and does not change the snapshot") {
	SpxPixelQuery::Snapshot snapshot;
	const auto invalid_effect = static_cast<SpxPixelQuery::ShapeEffectType>(UINT8_MAX);
	CHECK_FALSE(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::NONE).has_value());
	CHECK_FALSE(snapshot.get_shape_effect(invalid_effect).has_value());
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::NONE, 1.0f);
	snapshot.set_shape_effect(invalid_effect, 1.0f);
	CHECK_FALSE(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::NONE).has_value());
	CHECK_FALSE(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::MOSAIC).has_value());
	CHECK_FALSE(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE).has_value());
	CHECK_FALSE(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL).has_value());
	CHECK_FALSE(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::FISHEYE).has_value());
}

TEST_CASE("[SPX] Pixel sampling applies SPX mosaic, pixelate, and fisheye transforms") {
	Color color;
	{
		SpxPixelQuery::Snapshot snapshot = uv_gradient_snapshot(10);
		// Shader mosaic factor 2 maps UV (0.73, 0.32) to (0.46, 0.64).
		snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::MOSAIC, 1.0f);
		REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(7.3, 3.2), color));
		CHECK(color.r == doctest::Approx(0.5)); // source texel (4, 5)
		CHECK(color.g == doctest::Approx(0.6));
	}
	{
		SpxPixelQuery::Snapshot snapshot = uv_gradient_snapshot(10);
		// Shader's amount=2 block transform maps UV (0.4, 0.5) to (0.5, 0.5).
		snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 2.0f);
		REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(4, 5), color));
		CHECK(color.r == doctest::Approx(0.5)); // source texel (4, 4)
		CHECK(color.g == doctest::Approx(0.5));
	}
	{
		SpxPixelQuery::Snapshot snapshot = uv_gradient_snapshot(10);
		// Shader adds one to fisheye_amount, so 1.0 gives radial power 2.
		snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::FISHEYE, 1.0f);
		REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(7, 5), color));
		CHECK(color.r == doctest::Approx(0.6)); // transformed UV x=0.58, source texel (5, 4)
		CHECK(color.g == doctest::Approx(0.5));
		// The exact center remains fixed instead of producing NaN from a zero vector.
		REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(5, 5), color));
		CHECK(color.r == doctest::Approx(0.5));
		CHECK(color.g == doctest::Approx(0.5));
	}
}

TEST_CASE("[SPX] Mosaic keeps its sprite-local UV basis before atlas pixelation") {
	SpxPixelQuery::Snapshot snapshot = uv_gradient_snapshot(10);
	snapshot.atlas_uv_rect = Vector4(0.25, 0.25, 0.5, 0.5);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::MOSAIC, 1.0f);
	Color color;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(7.3, 3.2), color));
	// Local UV (0.73, 0.32) mosaics to (0.46, 0.64), independent of atlas offset/scale.
	CHECK(color.r == doctest::Approx(0.5));
	CHECK(color.g == doctest::Approx(0.6));
}

TEST_CASE("[SPX] Shape effects transform the upper UV edge like the shader") {
	SpxPixelQuery::Snapshot snapshot;
	snapshot.image = Image::create_empty(2, 1, false, Image::FORMAT_RGBA8);
	snapshot.image->set_pixel(0, 0, Color(0, 1, 0, 1));
	snapshot.image->set_pixel(1, 0, Color(1, 0, 0, 1));
	snapshot.image_size = Vector2i(2, 1);
	snapshot.local_rect = Rect2(0, 0, 2, 1);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::MOSAIC, 1.0f);
	Color color;
	// SPX shader applies mosaic at UV x == 1, so factor 2 wraps to UV x == 0.
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(2, 0.5), color));
	CHECK(color == Color(0, 1, 0, 1));
}

TEST_CASE("[SPX] Combined shape effects follow shader transform order") {
	SpxPixelQuery::Snapshot snapshot = uv_gradient_snapshot(20);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::MOSAIC, 1.0f);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE, 2.0f);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL, -(real_t)Math_PI / 2.0f);
	snapshot.set_shape_effect(SpxPixelQuery::ShapeEffectType::FISHEYE, 1.0f);
	Color color;
	REQUIRE(SpxPixelQuery::sample(snapshot, Vector2(14.6, 6.4), color));
	// SPX shader formulas in order map to approximately (0.5201, 0.5458),
	// selecting source texel (9, 10) with Scratch's size-1 sampling grid.
	CHECK(color.r == doctest::Approx(0.5));
	CHECK(color.g == doctest::Approx(0.55));
}

static SpxPixelQuery::Layer solid_layer(const Color &p_color, SpxPixelQuery::Layer::Order p_order) {
	SpxPixelQuery::Layer layer;
	layer.order = p_order;
	layer.pixel_query.image = Image::create_empty(1, 1, false, Image::FORMAT_RGBAF);
	layer.pixel_query.image->fill(p_color);
	layer.pixel_query.image_size = Vector2i(1, 1);
	layer.pixel_query.bounds = Rect2(0, 0, 1, 1);
	layer.pixel_query.local_rect = layer.pixel_query.bounds;
	return layer;
}

TEST_CASE("[SceneTree][SPX] Pixel image cache tracks reloads and atlas changes") {
	Ref<Image> red = Image::create_empty(1, 1, false, Image::FORMAT_RGBA8);
	red->fill(Color(1, 0, 0));
	Ref<Image> blue = Image::create_empty(1, 1, false, Image::FORMAT_RGBA8);
	blue->fill(Color(0, 0, 1));
	Ref<ImageTexture> texture = SpxImageTexture::create_from_image(red);

	SpxPixelQuery::Snapshot first;
	first.texture = texture;
	SpxPixelQuery::Snapshot shared;
	shared.texture = texture;
	SpxPixelQuery::ImageCache cache;
	REQUIRE(SpxPixelQuery::load_image(first, &cache));
	REQUIRE(SpxPixelQuery::load_image(shared, &cache));
	CHECK(cache.size() == 1);
	CHECK(first.image == shared.image);
	CHECK(first.image->get_pixel(0, 0).r == 1.0f);

	SpxImageTexture::replace_image(texture, blue);
	SpxPixelQuery::Snapshot reloaded;
	reloaded.texture = texture;
	REQUIRE(SpxPixelQuery::load_image(reloaded, &cache));
	CHECK(cache.size() == 1);
	CHECK(reloaded.image != first.image);
	CHECK(reloaded.image->get_pixel(0, 0).b == 1.0f);
	CHECK(first.image->get_pixel(0, 0).r == 1.0f);

	Ref<AtlasTexture> atlas;
	atlas.instantiate();
	atlas->set_atlas(texture);
	atlas->set_region(Rect2(0, 0, 1, 1));
	SpxPixelQuery::Snapshot atlas_query;
	atlas_query.texture = atlas;
	REQUIRE(SpxPixelQuery::load_image(atlas_query, &cache));
	CHECK(cache.size() == 1);
	CHECK(atlas_query.image->get_pixel(0, 0).b == 1.0f);
	Ref<Image> strip = Image::create_empty(2, 1, false, Image::FORMAT_RGBA8);
	strip->fill(Color(0, 0, 1));
	strip->set_pixel(1, 0, Color(0, 1, 0));
	SpxImageTexture::replace_image(texture, strip);
	atlas->set_region(Rect2(1, 0, 1, 1));
	SpxPixelQuery::Snapshot moved_region;
	moved_region.texture = atlas;
	REQUIRE(SpxPixelQuery::load_image(moved_region, &cache));
	CHECK(cache.size() == 1);
	CHECK(moved_region.image->get_pixel(0, 0).g == 1.0f);
	const int refs = texture->get_reference_count();
	cache.clear();
	CHECK(texture->get_reference_count() == refs - 1);
}

TEST_CASE("[SceneTree][SPX] Pixel image cache bypasses unversioned textures") {
	class CpuTexture : public ImageTexture {
	public:
		Ref<Image> image;
		Ref<Image> get_image() const override { return image; }
	};
	Ref<CpuTexture> texture;
	texture.instantiate();
	texture->image = Image::create_empty(1, 1, false, Image::FORMAT_RGBA8);
	texture->image->fill(Color(1, 0, 0));
	SpxPixelQuery::ImageCache cache;
	SpxPixelQuery::Snapshot first;
	first.texture = texture;
	REQUIRE(SpxPixelQuery::load_image(first, &cache));
	CHECK(cache.empty());
	texture->image = Image::create_empty(1, 1, false, Image::FORMAT_RGBA8);
	texture->image->fill(Color(0, 0, 1));
	SpxPixelQuery::Snapshot second;
	second.texture = texture;
	REQUIRE(SpxPixelQuery::load_image(second, &cache));
	CHECK(cache.empty());
	CHECK(second.image->get_pixel(0, 0).b == 1.0f);
	CHECK(first.image->get_pixel(0, 0).r == 1.0f);
}

TEST_CASE("[SceneTree][SPX] Pixel snapshots reject unavailable frames and honor shader opacity") {
	TestSpx::EngineScene scene;
	SpxPixelQuery::Snapshot snapshot;
	CHECK(SpxPixelQuery::frame_texture(nullptr).is_null());
	CHECK_FALSE(SpxPixelQuery::capture(nullptr, true, snapshot));
	CHECK_FALSE(SpxPixelQuery::load_image(snapshot));
	CHECK_FALSE(SpxPixelQuery::silhouette_bounds(snapshot, Transform2D()).has_value());
	auto *animation = memnew(AnimatedSprite2D);
	scene.root->add_child(animation);
	animation->set_sprite_frames(Ref<SpriteFrames>());
	CHECK(SpxPixelQuery::frame_texture(animation).is_null());
	CHECK_FALSE(SpxPixelQuery::capture(animation, false, snapshot));
	Ref<SpriteFrames> frames;
	frames.instantiate();
	frames->remove_animation("default");
	animation->set_sprite_frames(frames);
	CHECK(SpxPixelQuery::frame_texture(animation).is_null());
	frames->add_animation("default");
	Ref<Image> image = Image::create_empty(2, 2, false, Image::FORMAT_RGBA8);
	image->fill(Color(1, 0, 0));
	frames->add_frame("default", SpxImageTexture::create_from_image(image));
	animation->set_animation("default");
	Ref<Shader> shader;
	shader.instantiate();
	shader->set_code("shader_type canvas_item; uniform float alpha_amount = 0.0; uniform float uv_amount = 0.0; uniform float pixleate_amount = 0.0; uniform float whirl_amount = 0.0; uniform float fisheye_amount = 0.0; uniform vec4 atlas_uv_rect2 = vec4(0.0, 0.0, 1.0, 1.0); uniform vec4 repeat_scale = vec4(1.0, 1.0, 0.0, 0.0);");
	Ref<ShaderMaterial> material;
	material.instantiate();
	material->set_shader(shader);
	animation->set_material(material);
	animation->set_flip_v(true);
	animation->set_texture_filter(CanvasItem::TEXTURE_FILTER_LINEAR);
	material->set_shader_parameter("alpha_amount", 0.25);
	material->set_shader_parameter("uv_amount", 2.25);
	material->set_shader_parameter("pixleate_amount", 3.25);
	material->set_shader_parameter("whirl_amount", 1.25);
	material->set_shader_parameter("fisheye_amount", 4.25);
	material->set_shader_parameter("atlas_uv_rect2", Vector4(0, 0, 1, 1));
	material->set_shader_parameter("repeat_scale", Vector4(2, 3, 0.25, -0.5));
	animation->set_texture_repeat(CanvasItem::TEXTURE_REPEAT_ENABLED);
	REQUIRE(SpxPixelQuery::capture(animation, true, snapshot));
	CHECK(snapshot.collision_alpha_scale == doctest::Approx(0.75));
	CHECK(snapshot.atlas_uv_rect == Vector4(0, 0, 1, 1));
	CHECK(snapshot.repeat_scale == Vector4(2, 3, 0.25, -0.5));
	CHECK(snapshot.texture_repeat == CanvasItem::TEXTURE_REPEAT_ENABLED);
	CHECK(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::MOSAIC) == 2.25f);
	CHECK(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::PIXELATE) == 3.25f);
	CHECK(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL) == 1.25f);
	CHECK(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::FISHEYE) == 4.25f);
	material->set_shader_parameter("whirl_amount", int64_t(2));
	REQUIRE(SpxPixelQuery::capture(animation, true, snapshot));
	CHECK(snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL) == 2.0f);
	struct FilterCase {
		CanvasItem::TextureFilter texture_filter;
		SpxPixelQuery::ImageFilterMode image_filter;
	};
	for (const FilterCase &filter_case : {
			 FilterCase{ CanvasItem::TEXTURE_FILTER_LINEAR, SpxPixelQuery::ImageFilterMode::LINEAR },
			 FilterCase{ CanvasItem::TEXTURE_FILTER_LINEAR_WITH_MIPMAPS, SpxPixelQuery::ImageFilterMode::LINEAR },
			 FilterCase{ CanvasItem::TEXTURE_FILTER_LINEAR_WITH_MIPMAPS_ANISOTROPIC, SpxPixelQuery::ImageFilterMode::LINEAR },
			 FilterCase{ CanvasItem::TEXTURE_FILTER_NEAREST, SpxPixelQuery::ImageFilterMode::NEAREST },
			 FilterCase{ CanvasItem::TEXTURE_FILTER_NEAREST_WITH_MIPMAPS, SpxPixelQuery::ImageFilterMode::NEAREST },
			 FilterCase{ CanvasItem::TEXTURE_FILTER_NEAREST_WITH_MIPMAPS_ANISOTROPIC, SpxPixelQuery::ImageFilterMode::NEAREST } }) {
		animation->set_texture_filter(filter_case.texture_filter);
		REQUIRE(SpxPixelQuery::capture(animation, true, snapshot));
		CHECK(snapshot.image_filter == filter_case.image_filter);
	}
	auto *filter_parent = memnew(Node2D);
	scene.root->add_child(filter_parent);
	animation->reparent(filter_parent);
	animation->set_texture_filter(CanvasItem::TEXTURE_FILTER_PARENT_NODE);
	filter_parent->set_texture_filter(CanvasItem::TEXTURE_FILTER_LINEAR_WITH_MIPMAPS);
	REQUIRE(SpxPixelQuery::capture(animation, true, snapshot));
	CHECK(snapshot.image_filter == SpxPixelQuery::ImageFilterMode::LINEAR);

	filter_parent->set_texture_filter(CanvasItem::TEXTURE_FILTER_PARENT_NODE);
	Viewport *viewport = animation->get_viewport();
	REQUIRE(viewport != nullptr);
	const Viewport::DefaultCanvasItemTextureRepeat original_viewport_repeat = viewport->get_default_canvas_item_texture_repeat();
	animation->set_texture_repeat(CanvasItem::TEXTURE_REPEAT_PARENT_NODE);
	struct ViewportRepeatCase {
		Viewport::DefaultCanvasItemTextureRepeat viewport_repeat;
		CanvasItem::TextureRepeat texture_repeat;
	};
	for (const ViewportRepeatCase &repeat_case : {
			 ViewportRepeatCase{ Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_REPEAT_ENABLED, CanvasItem::TEXTURE_REPEAT_ENABLED },
			 ViewportRepeatCase{ Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_REPEAT_MIRROR, CanvasItem::TEXTURE_REPEAT_MIRROR },
			 ViewportRepeatCase{ Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_REPEAT_DISABLED, CanvasItem::TEXTURE_REPEAT_DISABLED } }) {
		viewport->set_default_canvas_item_texture_repeat(repeat_case.viewport_repeat);
		REQUIRE(SpxPixelQuery::capture(animation, true, snapshot));
		CHECK(snapshot.texture_repeat == repeat_case.texture_repeat);
	}
	viewport->set_default_canvas_item_texture_repeat(original_viewport_repeat);
	animation->set_texture_repeat(CanvasItem::TEXTURE_REPEAT_ENABLED);
	const Viewport::DefaultCanvasItemTextureFilter original_viewport_filter = viewport->get_default_canvas_item_texture_filter();
	struct ViewportFilterCase {
		Viewport::DefaultCanvasItemTextureFilter texture_filter;
		SpxPixelQuery::ImageFilterMode image_filter;
	};
	for (const ViewportFilterCase &filter_case : {
			 ViewportFilterCase{ Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_FILTER_LINEAR, SpxPixelQuery::ImageFilterMode::LINEAR },
			 ViewportFilterCase{ Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_FILTER_LINEAR_WITH_MIPMAPS, SpxPixelQuery::ImageFilterMode::LINEAR },
			 ViewportFilterCase{ Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_FILTER_NEAREST, SpxPixelQuery::ImageFilterMode::NEAREST },
			 ViewportFilterCase{ Viewport::DEFAULT_CANVAS_ITEM_TEXTURE_FILTER_NEAREST_WITH_MIPMAPS, SpxPixelQuery::ImageFilterMode::NEAREST } }) {
		viewport->set_default_canvas_item_texture_filter(filter_case.texture_filter);
		REQUIRE(SpxPixelQuery::capture(animation, true, snapshot));
		CHECK(snapshot.image_filter == filter_case.image_filter);
	}
	viewport->set_default_canvas_item_texture_filter(original_viewport_filter);
	auto *detached_animation = memnew(AnimatedSprite2D);
	scene.root->add_child(detached_animation);
	detached_animation->set_sprite_frames(frames);
	scene.root->remove_child(detached_animation);
	SpxPixelQuery::Snapshot detached_snapshot;
	REQUIRE(SpxPixelQuery::capture(detached_animation, false, detached_snapshot));
	CHECK(detached_snapshot.image_filter == SpxPixelQuery::ImageFilterMode::NEAREST);
	memdelete(detached_animation);
	// The test below isolates alpha sampling; clear the shape effects captured above.
	material->set_shader_parameter("uv_amount", 0.0);
	material->set_shader_parameter("pixleate_amount", 0.0);
	material->set_shader_parameter("whirl_amount", 0.0);
	material->set_shader_parameter("fisheye_amount", 0.0);
	REQUIRE(SpxPixelQuery::capture(animation, true, snapshot));
	REQUIRE(SpxPixelQuery::load_image(snapshot));
	const auto retained_image = snapshot.image;
	CHECK(SpxPixelQuery::load_image(snapshot));
	CHECK(snapshot.image == retained_image);
	Color color;
	CHECK(SpxPixelQuery::sample(snapshot, Vector2(-0.5, -0.5), color));
	CHECK(color.a == doctest::Approx(0.75));
	material->set_shader_parameter("alpha_amount", 2.0);
	CHECK_FALSE(SpxPixelQuery::capture(animation, true, snapshot));
	CHECK(snapshot.image.is_null());
	CHECK(SpxPixelQuery::capture_silhouette(animation, snapshot));
	CHECK(snapshot.collision_alpha_scale == 1);
	material->set_shader_parameter("alpha_amount", -1.0);
	CHECK(SpxPixelQuery::capture(animation, true, snapshot));
	CHECK(snapshot.collision_alpha_scale == 1);
	animation->set_centered(false);
	animation->set_offset(Vector2(3, 4));
	material->set_shader(Ref<Shader>());
	REQUIRE(SpxPixelQuery::capture(animation, true, snapshot));
	CHECK(snapshot.local_rect == Rect2(3, 4, 2, 2));
	CHECK(snapshot.collision_alpha_scale == 1);
	shader->set_code("shader_type canvas_item;");
	material->set_shader(shader);
	material->set_shader_parameter("alpha_amount", Variant());
	CHECK(SpxPixelQuery::capture(animation, true, snapshot));
	CHECK(snapshot.collision_alpha_scale == 1);
}

TEST_CASE("[SceneTree][SPX] Shape effect capture reads shader defaults when unset") {
	TestSpx::EngineScene scene;
	auto *animation = memnew(AnimatedSprite2D);
	scene.root->add_child(animation);
	Ref<SpriteFrames> frames;
	frames.instantiate();
	Ref<Image> image = Image::create_empty(2, 2, false, Image::FORMAT_RGBA8);
	image->fill(Color(1, 1, 1, 1));
	frames->add_frame("default", SpxImageTexture::create_from_image(image));
	animation->set_sprite_frames(frames);
	Ref<Shader> shader;
	shader.instantiate();
	shader->set_code("shader_type canvas_item; uniform float whirl_amount = 1.0; uniform vec4 atlas_uv_rect2 = vec4(0.25, 0.0, 0.5, 1.0);");
	const Variant declared_whirl_default = RenderingServer::get_singleton()->shader_get_parameter_default(shader->get_rid(), "whirl_amount");
	const bool defaults_available = declared_whirl_default.get_type() != Variant::NIL;
	if (!defaults_available) {
		MESSAGE("Skipping shader-default assertions because this renderer does not expose shader defaults.");
	}
	Ref<ShaderMaterial> material;
	material.instantiate();
	material->set_shader(shader);
	animation->set_material(material);

	SpxPixelQuery::Snapshot snapshot;
	REQUIRE(SpxPixelQuery::capture(animation, false, snapshot));
	const std::optional<real_t> whirl = snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL);
	if (defaults_available) {
		REQUIRE(whirl.has_value());
		CHECK(*whirl == doctest::Approx(1.0));
		CHECK(snapshot.atlas_uv_rect == Vector4(0.25, 0.0, 0.5, 1.0));
	} else {
		CHECK_FALSE(whirl.has_value());
		CHECK(snapshot.atlas_uv_rect == Vector4(0, 0, 1, 1));
	}
	REQUIRE(SpxPixelQuery::capture(animation, false, snapshot));

	material->set_shader_parameter("whirl_amount", 3.0);
	REQUIRE(SpxPixelQuery::capture(animation, false, snapshot));
	const std::optional<real_t> explicit_whirl = snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL);
	REQUIRE(explicit_whirl.has_value());
	CHECK(*explicit_whirl == doctest::Approx(3.0));
	material->set_shader_parameter("whirl_amount", Variant());

	shader->set_code("shader_type canvas_item; uniform float whirl_amount = 2.0; uniform vec4 atlas_uv_rect2 = vec4(0.0, 0.25, 1.0, 0.5);");
	REQUIRE(SpxPixelQuery::capture(animation, false, snapshot));
	const std::optional<real_t> updated_whirl = snapshot.get_shape_effect(SpxPixelQuery::ShapeEffectType::WHIRL);
	if (defaults_available) {
		REQUIRE(updated_whirl.has_value());
		CHECK(*updated_whirl == doctest::Approx(2.0));
		CHECK(snapshot.atlas_uv_rect == Vector4(0.0, 0.25, 1.0, 0.5));
	} else {
		CHECK_FALSE(updated_whirl.has_value());
		CHECK(snapshot.atlas_uv_rect == Vector4(0, 0, 1, 1));
	}
}

TEST_CASE("[SceneTree][SPX] Pixel snapshot captures atlas texture dimensions and UV mapping") {
	TestSpx::EngineScene scene;
	Ref<Image> image = Image::create_empty(8, 4, false, Image::FORMAT_RGBA8);
	image->fill(Color(1, 1, 1, 1));
	Ref<Texture2D> atlas_image = SpxImageTexture::create_from_image(image);
	Ref<AtlasTexture> atlas_frame;
	atlas_frame.instantiate();
	atlas_frame->set_atlas(atlas_image);
	atlas_frame->set_region(Rect2(2, 1, 4, 2));
	Ref<SpriteFrames> frames;
	frames.instantiate();
	frames->add_frame("default", atlas_frame);

	auto *animation = memnew(AnimatedSprite2D);
	scene.root->add_child(animation);
	animation->set_sprite_frames(frames);
	animation->set_animation("default");
	Ref<Shader> shader;
	shader.instantiate();
	shader->set_code("shader_type canvas_item; uniform vec4 atlas_uv_rect2 = vec4(0.0, 0.0, 1.0, 1.0);");
	Ref<ShaderMaterial> material;
	material.instantiate();
	material->set_shader(shader);
	material->set_shader_parameter("atlas_uv_rect2", Vector4(0.25, 0.25, 0.5, 0.5));
	animation->set_material(material);

	SpxPixelQuery::Snapshot snapshot;
	REQUIRE(SpxPixelQuery::capture(animation, false, snapshot));
	CHECK(snapshot.image_size == Vector2i(4, 2));
	CHECK(snapshot.shape_effect_texture_size == Vector2(8, 4));
	CHECK(snapshot.atlas_uv_rect == Vector4(0.25, 0.25, 0.5, 0.5));

	Ref<AtlasTexture> missing_atlas_frame;
	missing_atlas_frame.instantiate();
	Ref<SpriteFrames> missing_atlas_frames;
	missing_atlas_frames.instantiate();
	missing_atlas_frames->add_frame("default", missing_atlas_frame);
	animation->set_sprite_frames(missing_atlas_frames);
	REQUIRE(SpxPixelQuery::capture(animation, false, snapshot));
	CHECK(snapshot.shape_effect_texture_size == Vector2(1, 1));
}

TEST_CASE("[SceneTree][SPX] Pixel cache drops stale images when texture readback fails") {
	class ReadbackTexture : public SpxImageTexture {
	public:
		bool readable = true;
		Ref<Image> get_image() const override { return readable ? SpxImageTexture::get_image() : Ref<Image>(); }
	};
	Ref<ReadbackTexture> texture;
	texture.instantiate();
	const auto image = Image::create_empty(2, 2, false, Image::FORMAT_RGBA8);
	image->fill(Color(1, 1, 1));
	SpxImageTexture::replace_image(texture, image);
	SpxPixelQuery::Snapshot first;
	first.texture = texture;
	SpxPixelQuery::ImageCache cache;
	REQUIRE(SpxPixelQuery::load_image(first, &cache));
	REQUIRE(cache.size() == 1);
	texture->readable = false;
	SpxImageTexture::replace_image(texture, image);
	SpxPixelQuery::Snapshot unavailable;
	unavailable.texture = texture;
	unavailable.local_rect = Rect2(0, 0, 2, 2);
	CHECK_FALSE(SpxPixelQuery::load_image(unavailable, &cache));
	CHECK_FALSE(SpxPixelQuery::silhouette_bounds(unavailable, Transform2D()).has_value());
	CHECK(cache.empty());
	CHECK(first.image.is_valid());
	texture->readable = true;
	CHECK(SpxPixelQuery::load_image(unavailable, &cache));
	CHECK(SpxPixelQuery::silhouette_bounds(unavailable, Transform2D()) == Rect2(0.5, 0.5, 1, 1));
	CHECK(cache.size() == 1);
}

TEST_CASE("[SceneTree][SPX] CPU image textures invalidate inherited mutations and accept ordinary replacements") {
	CHECK(SpxImageTexture::get_logical_size(Ref<Texture2D>()) == Vector2());
	CHECK(SpxImageTexture::get_pixel_to_logical_scale(Ref<Texture2D>()) == Vector2(1, 1));
	Ref<SpxImageTexture> empty;
	empty.instantiate();
	CHECK(empty->get_image().is_null());
	CHECK(empty->is_pixel_opaque(0, 0));
	CHECK(SpxImageTexture::get_pixel_to_logical_scale(empty) == Vector2(1, 1));
	Ref<Image> image = Image::create_empty(4, 4, false, Image::FORMAT_RGBA8);
	image->fill(Color(1, 0, 0));
	Ref<ImageTexture> texture = SpxImageTexture::create_from_image(image, Vector2(2, 2));
	CHECK(SpxImageTexture::get_logical_size(texture) == Vector2(2, 2));
	auto *cpu_texture = dynamic_cast<SpxImageTexture *>(texture.ptr());
	REQUIRE(cpu_texture != nullptr);
	const uint64_t version = cpu_texture->image_version();
	texture->set_image(image);
	CHECK(cpu_texture->image_version() > version);
	CHECK(SpxImageTexture::get_logical_size(texture) == Vector2(4, 4));
	Ref<ImageTexture> ordinary;
	ordinary.instantiate();
	SpxImageTexture::replace_image(ordinary, image);
	CHECK(ordinary->get_size() == Vector2(4, 4));
	CHECK(SpxImageTexture::get_pixel_to_logical_scale(ordinary) == Vector2(1, 1));
}

TEST_CASE("[SPX] Scene colors blend premultiplied pen pixels between sprites and backdrop") {
	using SpxPixelQuery::Layer;
	Layer backdrop = solid_layer(Color(0, 1, 0, 1), Layer::BACKDROP);
	backdrop.tree_index = 100;
	Layer pen = solid_layer(Color(0.5, 0, 0, 0.5), Layer::PEN);
	pen.pixel_query.image_premultiplied = true;
	Layer sprite = solid_layer(Color(0, 0, 1, 1), Layer::SPRITE);
	std::vector<Layer> layers{ backdrop, pen, sprite };
	auto sort_layers = [&]() {
		std::sort(layers.begin(), layers.end(), [](const Layer &a, const Layer &b) {
			return a.in_front_of(b);
		});
	};
	sort_layers();
	CHECK(layers[0].order == Layer::SPRITE);
	CHECK(layers[1].order == Layer::PEN);
	CHECK(layers[2].order == Layer::BACKDROP);
	CHECK(SpxPixelQuery::composite(layers, Vector2(0.5, 0.5)) == Color(0, 0, 1, 1));

	layers[0].pixel_query.collision_alpha_scale = 0.25;
	CHECK(SpxPixelQuery::composite(layers, Vector2(0.5, 0.5)) == Color(0.375, 0.375, 0.25, 1));
	layers[0].z_index = -1;
	sort_layers();
	CHECK(SpxPixelQuery::composite(layers, Vector2(0.5, 0.5)) == Color(0.5, 0.5, 0, 1));
}

TEST_CASE("[SPX] Scene colors keep transparent and tied layer ordering") {
	using SpxPixelQuery::Layer;
	Layer transparent = solid_layer(Color(1, 0, 0, 0), Layer::SPRITE);
	transparent.z_index = 2;
	Layer half = solid_layer(Color(0, 0, 1, 0.5), Layer::SPRITE);
	half.z_index = 1;
	Layer backdrop = solid_layer(Color(0, 1, 0, 1), Layer::BACKDROP);
	std::vector<Layer> layers{ transparent, half, backdrop };
	CHECK(SpxPixelQuery::composite(layers, Vector2(0.5, 0.5)) == Color(0, 0.5, 0.5, 1));

	transparent.pixel_query.image->fill(Color(1, 0, 0, 1));
	CHECK(SpxPixelQuery::composite(layers, Vector2(0.5, 0.5)) == Color(1, 0, 0, 1));

	layers[0].pixel_query.image->fill(Color(0, 0, 0, 0));
	layers[1].pixel_query.image->fill(Color(0, 0, 0, 0));
	layers[2].pixel_query.image->fill(Color(0, 0, 0, 0));
	CHECK(SpxPixelQuery::composite(layers, Vector2(0.5, 0.5)) == Color(1, 1, 1, 0));

	Layer first = solid_layer(Color(1, 0, 0, 1), Layer::SPRITE);
	Layer last = solid_layer(Color(0, 0, 1, 1), Layer::SPRITE);
	first.tree_index = 1;
	last.tree_index = 2;
	layers = { first, last };
	std::sort(layers.begin(), layers.end(), [](const Layer &a, const Layer &b) {
		return a.in_front_of(b);
	});
	CHECK(SpxPixelQuery::composite(layers, Vector2(0.5, 0.5)) == Color(0, 0, 1, 1));
}

TEST_CASE("[SPX] Scene colors use rendered texels for plain tiled backdrops") {
	using SpxPixelQuery::Layer;
	Layer backdrop;
	backdrop.order = Layer::BACKDROP;
	backdrop.pixel_query.image = Image::create_empty(2, 1, false, Image::FORMAT_RGBA8);
	backdrop.pixel_query.image->set_pixel(0, 0, Color(1, 0, 0, 1));
	backdrop.pixel_query.image->set_pixel(1, 0, Color(0, 0, 1, 1));
	backdrop.pixel_query.image_size = Vector2i(2, 1);
	backdrop.pixel_query.local_rect = Rect2(0, 0, 2, 1);
	backdrop.pixel_query.bounds = backdrop.pixel_query.local_rect;
	backdrop.pixel_query.repeat_scale = Vector4(2, 1, 0, 0);
	backdrop.pixel_query.texture_repeat = CanvasItem::TEXTURE_REPEAT_ENABLED;
	const Vector2 sample_position(1.75, 0.5);

	Color collision_color;
	REQUIRE(SpxPixelQuery::sample(backdrop.pixel_query, sample_position, collision_color));
	CHECK(collision_color == Color(1, 0, 0, 1));
	CHECK(SpxPixelQuery::composite({ backdrop }, sample_position) == Color(0, 0, 1, 1));

	backdrop.order = Layer::SPRITE;
	CHECK(SpxPixelQuery::composite({ backdrop }, sample_position) == Color(1, 0, 0, 1));
	backdrop.order = Layer::BACKDROP;
	backdrop.pixel_query.atlas_texture = true;
	backdrop.pixel_query.repeat_scale = Vector4(1, 1, -0.1, 0);
	CHECK(SpxPixelQuery::composite({ backdrop }, sample_position) == Color(1, 0, 0, 1));
}

TEST_CASE("[SPX] Premultiplied snapshots apply opacity once and retain world transforms") {
	SpxPixelQuery::Snapshot snapshot = solid_layer(Color(0.5, 0, 0, 0.5), SpxPixelQuery::Layer::PEN).pixel_query;
	snapshot.image_premultiplied = true;
	snapshot.inverse_transform = Transform2D(0, Vector2(-10, -20));
	snapshot.collision_alpha_scale = 0.5;
	Color color;
	CHECK(SpxPixelQuery::sample_premultiplied(snapshot, Vector2(10.5, 20.5), color));
	CHECK(color == Color(0.25, 0, 0, 0.25));
	CHECK_FALSE(SpxPixelQuery::sample_premultiplied(snapshot, Vector2(0.5, 0.5), color));
	for (Vector2 outside : { Vector2(9.5, 20.5), Vector2(11.5, 20.5),
			 Vector2(10.5, 19.5), Vector2(10.5, 21.5) }) {
		color = Color(0, 1, 0);
		CHECK_FALSE(SpxPixelQuery::sample(snapshot, outside, color));
		CHECK(color == Color(0, 1, 0));
	}
}

TEST_CASE("[SPX] Scene colors ignore empty corners of rotated sprites and distant layers") {
	using SpxPixelQuery::Layer;
	Layer rotated = solid_layer(Color(1, 0, 0), Layer::SPRITE);
	const Transform2D transform(Math_PI / 4, Vector2());
	rotated.pixel_query.inverse_transform = transform.affine_inverse();
	rotated.pixel_query.bounds = SpxPixelQuery::world_bounds(transform, rotated.pixel_query.local_rect);
	const Vector2 empty_corner(-0.5, 0.1);
	REQUIRE(rotated.pixel_query.bounds.has_point(empty_corner));
	CHECK(SpxPixelQuery::composite({ rotated }, empty_corner) == Color(1, 1, 1, 0));
	CHECK(SpxPixelQuery::composite({ rotated }, Vector2(10, 10)) == Color(1, 1, 1, 0));
	CHECK(SpxPixelQuery::composite({ rotated }, Vector2(0, 10)) == Color(1, 1, 1, 0));
	CHECK(SpxPixelQuery::composite({ rotated }, Vector2(-10, 0)) == Color(1, 1, 1, 0));
	CHECK(SpxPixelQuery::composite({ rotated }, Vector2(0, -10)) == Color(1, 1, 1, 0));
	CHECK(SpxPixelQuery::composite({ rotated }, transform.xform(Vector2(0.5, 0.5))) == Color(1, 0, 0));
}

} // namespace TestSpxPixelQuery

#endif // TEST_SPX_PIXEL_QUERY_H
