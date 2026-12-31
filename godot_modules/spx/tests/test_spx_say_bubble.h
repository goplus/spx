/**************************************************************************/
/*  test_spx_say_bubble.h                                                 */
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

#ifndef TEST_SPX_SAY_BUBBLE_H
#define TEST_SPX_SAY_BUBBLE_H

#include "../spx_say_bubble.h"
#include "../spx_sprite.h"
#include "../spx_sprite_mgr.h"
#include "../spx_image_texture.h"
#include "../spx_res_mgr.h"
#include "../spx_platform_mgr.h"
#include "spx_test_fixtures.h"
#include "scene/2d/animated_sprite_2d.h"
#include "scene/resources/atlas_texture.h"
#include "scene/main/canvas_layer.h"
#include "scene/2d/camera_2d.h"
#include "../spx_say_bubble_overlap_manager.h"
#include "core/io/file_access.h"
#include "scene/gui/box_container.h"
#include "scene/gui/label.h"
#include "scene/gui/margin_container.h"
#include "scene/gui/panel_container.h"
#include "scene/main/scene_tree.h"
#include "scene/main/viewport.h"
#include "scene/resources/style_box_flat.h"
#include "scene/resources/text_paragraph.h"
#include "spx_test_data.h"
#include "tests/test_macros.h"

namespace TestSpxSayBubble {

struct SayBubbleFixture {
	SubViewport *viewport = nullptr;
	int64_t speech_sequence = 0;

	SayBubbleFixture() {
		viewport = memnew(SubViewport);
		viewport->set_size(Size2i(480, 360));
		SceneTree::get_singleton()->get_root()->add_child(viewport);
	}

	~SayBubbleFixture() {
		memdelete(viewport);
	}

	SpxSayBubble *add_uninitialized_bubble(const Vector2 &p_position,
			real_t p_text_width,
			bool p_fit_text = true) {
		SpxSayBubble *bubble = memnew(SpxSayBubble);
		bubble->set_position(p_position);
		bubble->set_fit_text_to_viewport(p_fit_text);

		const char *variant_names[] = { "VL", "VR", "VLThink", "VRThink" };
		for (int i = 0; i < 4; ++i) {
			VBoxContainer *variant = memnew(VBoxContainer);
			variant->set_name(variant_names[i]);
			variant->set_visible(i == 0);
			variant->set_h_grow_direction(i % 2 == 0 ? Control::GROW_DIRECTION_END : Control::GROW_DIRECTION_BEGIN);
			variant->set_v_grow_direction(Control::GROW_DIRECTION_BEGIN);
			variant->set_size(Size2(57, 40));
			bubble->add_child(variant);

			PanelContainer *background = memnew(PanelContainer);
			background->set_name("BG");
			variant->add_child(background);
			Control *label_parent = background;
			if (i >= 2) {
				MarginContainer *margin = memnew(MarginContainer);
				margin->set_name("MC");
				background->add_child(margin);
				label_parent = margin;
			}

			Label *label = memnew(Label);
			label->set_name("Label");
			label->set_autowrap_mode(TextServer::AUTOWRAP_WORD_SMART);
			label->set_custom_minimum_size(Size2(p_text_width, 20));
			label_parent->add_child(label);
		}

		viewport->add_child(bubble);
		return bubble;
	}

	SpxSayBubble *add_bubble(const Vector2 &p_position, real_t p_text_width,
			bool p_fit_text = true) {
		SpxSayBubble *bubble = add_uninitialized_bubble(
				p_position, p_text_width, p_fit_text);
		bubble->set_label_text(SpxSayBubbleType::LeftSay,
					"Ahhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhh!!!!",
					next_speech_sequence());
		return bubble;
	}

	int64_t next_speech_sequence() {
		return ++speech_sequence;
	}

	static Label *label(SpxSayBubble *p_bubble, SpxSayBubbleType p_type) {
		const char *paths[] = {
			"VL/BG/Label",
			"VR/BG/Label",
			"VLThink/BG/MC/Label",
			"VRThink/BG/MC/Label",
		};
		return Object::cast_to<Label>(
				p_bubble->get_node(NodePath(paths[static_cast<int>(p_type)])));
	}

	// Bundled subset containing only A and V, with deterministic fallback behavior.
	static Ref<FontFile> load_av_subset() {
		Ref<FontFile> font;
		font.instantiate();
		font->set_data(FileAccess::get_file_as_bytes(TestSpxData::get_path("fonts/lunasvg_kerning.ttf")));
		font->set_allow_system_fallback(false);
		return font;
	}

	static real_t wrapped_width(Label *p_label, real_t p_width) {
		return Math::ceil(p_label->get_theme_font("font")->get_multiline_string_size(
				p_label->get_text(), HORIZONTAL_ALIGNMENT_LEFT, p_width,
				p_label->get_theme_font_size("font_size"), -1,
				TextServer::BREAK_MANDATORY | TextServer::BREAK_WORD_BOUND |
						TextServer::BREAK_ADAPTIVE | TextServer::BREAK_TRIM_EDGE_SPACES).x);
	}

	static Control *variant(SpxSayBubble *p_bubble, SpxSayBubbleType p_type) {
		const char *paths[] = { "VL", "VR", "VLThink", "VRThink" };
		return Object::cast_to<Control>(
				p_bubble->get_node(NodePath(paths[static_cast<int>(p_type)])));
	}

	void flush_layout() {
		for (int i = 0; i < 12; ++i) {
			SceneTree::get_singleton()->process(0);
		}
	}
};

// Match UiSay.tscn: the bottom corner of each variant is the origin.
struct SpeakerFixture : SayBubbleFixture {
	TestSpx::EngineScene scene;
	SpxSpriteMgr *sprites = scene.engine->get_sprite();
	GdObj id = sprites->create_bare_sprite(Vector2());
	SpxSprite *sprite = sprites->get_sprite(id);

	SpeakerFixture() {
		sprite->reparent(viewport, false);
		sprite->set_position(Vector2(100, 180));
		sprite->set_trigger_rect(Vector2(), Size2(10, 40));
	}

	SpxSayBubble *speech(bool adaptive = true) {
		SpxSayBubble *bubble = add_uninitialized_bubble(Vector2(), 1);
		CHECK(bubble->is_adaptive_placement_enabled());
		bubble->set_adaptive_placement_enabled(adaptive);
		for (int i = 0; i < 4; ++i) {
			Control *v = variant(bubble, static_cast<SpxSayBubbleType>(i));
			v->set_position(Vector2(i % 2 ? -v->get_size().x : 0, -v->get_size().y));
		}
		return bubble;
	}

	void check_same(SpxSayBubble *a, SpxSayBubble *b) {
		CHECK(a->get_position().is_equal_approx(b->get_position()));
		CHECK(a->get_target_global_rect().is_equal_approx(b->get_target_global_rect()));
		Label *first = label(a, SpxSayBubbleType::LeftSay);
		Label *second = label(b, SpxSayBubbleType::LeftSay);
		CHECK(first->get_custom_minimum_size() == second->get_custom_minimum_size());
		CHECK(first->get_size() == second->get_size());
		CHECK(first->get_max_lines_visible() == second->get_max_lines_visible());
		CHECK(first->get_text_overrun_behavior() == second->get_text_overrun_behavior());
		CHECK(first->get_autowrap_mode() == second->get_autowrap_mode());
	}
};

TEST_CASE("[SceneTree][SPX] Speaker placement catches the final transform before a single step pauses") {
	SpeakerFixture f;
	auto *bubble = f.speech();
	bubble->set_speech(f.sprite, false, "hello", 1);
	f.flush_layout();
	auto *engine = f.scene.engine;
	engine->pause();
	engine->next_frame();
	bubble->notification(Node::NOTIFICATION_INTERNAL_PROCESS);
	// The script commits its transform after the scene has processed this frame.
	f.sprite->set_position(Vector2(380, 210));
	engine->on_update(0.016f);
	CHECK(bubble->get_tree()->is_paused());
	CHECK(bubble->get_position() == Vector2(380, 190));
	CHECK(f.variant(bubble, SpxSayBubbleType::RightSay)->is_visible_in_tree());
	engine->resume();
}

TEST_CASE("[SceneTree][SPX] Speaker recovers from an empty inset or negligible display scale") {
	SpeakerFixture f;
	auto *platform = f.scene.engine->get_platform();
	auto *bubble = f.speech();
	f.sprite->set_position(Vector2(100, 21));
	SUBCASE("Viewport height equals both insets") {
		f.viewport->set_size(Size2i(480, 8));
		f.sprite->set_position(Vector2(100, 4));
	}
	SUBCASE("Tiny logical stage") {
		platform->set_stage_metrics(Vector2(1, 1), 1);
	}
	bubble->set_speech(f.sprite, false, "hello", 1);
	f.flush_layout();
	CHECK(bubble->get_position() == f.sprite->get_position() - Vector2(0, 20));

	f.viewport->set_size(Size2i(480, 360));
	platform->set_stage_metrics(Vector2(480, 360), 1);
	f.sprite->set_position(Vector2(100, 21));
	f.flush_layout();
	CHECK(bubble->get_position().y > 1);
	CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));
}

TEST_CASE("[SceneTree][SPX] Speech scales uniformly by the limiting stage dimension") {
	SpeakerFixture f;
	auto *platform = f.scene.engine->get_platform();
	auto *bubble = f.speech();
	platform->set_stage_metrics(Vector2(960, 540), 1);
	bubble->set_speech(f.sprite, false, "hello", 1);
	CHECK(bubble->get_scale().is_equal_approx(Vector2(1.5, 1.5)));
	platform->set_stage_metrics(Vector2(240, 360), 1);
	f.flush_layout();
	CHECK(bubble->get_scale().is_equal_approx(Vector2(0.5, 0.5)));
	bubble->set_speech(f.sprite, true, "hello", 2);
	CHECK(bubble->get_scale().is_equal_approx(Vector2(0.4, 0.4)));
}

TEST_CASE("[SceneTree][SPX] Speaker follows trigger centers but lifts by local height along world up") {
	SpeakerFixture f;
	auto *bubble = f.speech(false);
	f.sprite->set_render_offset(Vector2(10, 5));
	f.sprite->set_rotation(Math_PI / 2);
	f.sprite->set_scale(Vector2(-1, 1));
	f.sprite->set_trigger_enabled(false);
	// Local (6, -8) becomes (8, -6). The padded height is already in sprite units.
	f.sprites->set_auto_trigger_rect(f.id, Vector2(6, 8), Size2(80, 40), 2);
	bubble->set_speech(f.sprite, false, "auto", 1);
	CHECK(bubble->get_position().is_equal_approx(Vector2(108, 154)));
	f.sprite->set_trigger_circle(Vector2(6, 8), 5);
	f.flush_layout();
	CHECK(bubble->get_position().is_equal_approx(Vector2(108, 169)));
	f.sprite->set_trigger_capsule(Vector2(6, 8), Size2(8, 24));
	bubble->set_speech(f.sprite, true, "custom", 2);
	CHECK(bubble->get_position().is_equal_approx(Vector2(108, 162)));
	CHECK(bubble->get_scale().is_equal_approx(Vector2(0.8, 0.8)));

	float vertices[] = { 0, 0, 40, 0, 0, 20 };
	GdArrayInfo points{ 6, GD_ARRAY_TYPE_FLOAT, vertices };
	f.sprite->set_trigger_polygon(Vector2(), &points);
	f.flush_layout();
	CHECK(bubble->get_position().is_equal_approx(Vector2(110, 150)));
}

TEST_CASE("[SceneTree][SPX] Speaker follows the full current frame through missing textures and trigger changes") {
	SpeakerFixture f;
	auto *bubble = f.speech(false);
	f.sprite->clear_collider_shape(true);
	bubble->set_speech(f.sprite, false, "loading", 1);
	CHECK(bubble->get_position() == Vector2(100, 180));

	Ref<Image> image = Image::create_empty(80, 40, false, Image::FORMAT_RGBA8);
	image->fill(Color(0, 0, 0, 0));
	image->set_pixel(0, 0, Color(1, 1, 1));
	Ref<Texture2D> texture = SpxImageTexture::create_from_image(image);
	Ref<AtlasTexture> atlas;
	atlas.instantiate();
	atlas->set_atlas(texture);
	atlas->set_region(Rect2(4, 6, 20, 12));
	Ref<SpriteFrames> frames;
	frames.instantiate();
	frames->add_frame("default", texture);
	frames->add_frame("default", atlas);
	AnimatedSprite2D *anim = f.sprite->get_anim2d();
	anim->set_sprite_frames(frames);
	f.sprite->set_dynamic_frame_offset_enabled(false);
	f.sprite->set_render_offset(Vector2(10, 5));
	f.sprite->set_render_scale(Vector2(0.5, 0.5));
	f.sprite->set_anim_offset(Vector2(5, -8));
	f.flush_layout();
	CHECK(bubble->get_position().is_equal_approx(Vector2(112.5, 171)));
	anim->set_frame(1);
	f.flush_layout();
	CHECK(bubble->get_position().is_equal_approx(Vector2(112.5, 178)));
	f.sprite->set_scale(Vector2(-2, 3));
	f.sprite->set_rotation(Math_PI / 2);
	f.flush_layout();
	// Center offset (12.5, 1) becomes (-3, -25), half-height is 12 * 0.5 * 3 / 2.
	CHECK(bubble->get_position().is_equal_approx(Vector2(97, 146)));
	f.sprite->set_trigger_rect(Vector2(), Size2(80, 10));
	f.flush_layout();
	CHECK(bubble->get_position().is_equal_approx(Vector2(100, 165)));
	f.sprite->clear_collider_shape(true);
	f.flush_layout();
	CHECK(bubble->get_position().is_equal_approx(Vector2(97, 146)));
}

TEST_CASE("[SceneTree][SPX] Speaker follows fractional SVG frame heights and dynamic drawing offsets") {
	SpeakerFixture f;
	TestSpx::TempDirectory files("speech_frames");
	files.write("a.svg", R"(<svg width="10" height="6.25"><rect width="10" height="6.25"/></svg>)");
	files.write("b.svg", R"(<svg width="10" height="9.75"><rect width="10" height="9.75"/></svg>)");
	const String clip = vformat(R"({"frames":[{"path":"%s","bitmap":1,"offset":[4,6]},{"path":"%s","bitmap":1,"offset":[-2,3]}],"max_bitmap":1})",
			files.file("a.svg"), files.file("b.svg"));
	f.scene.engine->get_res()->create_animation("Speaker", "talk", clip.utf8().get_data(), 10, false);
	f.sprite->clear_collider_shape(true);
	f.sprite->set_type_name("Speaker");
	f.sprite->play_anim("talk", 1, false, false);
	auto *bubble = f.speech(false);
	bubble->set_speech(f.sprite, false, "talk", 1);
	CHECK(bubble->get_position().is_equal_approx(Vector2(104, 186 - 6.25 / 2)));
	f.sprite->set_anim_frame(1);
	f.flush_layout();
	CHECK(bubble->get_position().is_equal_approx(Vector2(98, 183 - 9.75 / 2)));
}

TEST_CASE("[SceneTree][SPX] Speaker uses default stage metrics without a running SPX engine") {
	SayBubbleFixture f;
	auto *sprite = memnew(SpxSprite);
	f.viewport->add_child(sprite);
	sprite->set_position(Vector2(380, 180));
	auto *bubble = f.add_uninitialized_bubble(Vector2(), 1, false);
	bubble->set_speech(sprite, true, "preview", 1);
	f.flush_layout();
	CHECK(bubble->get_scale().is_equal_approx(Vector2(0.8, 0.8)));
	CHECK(f.variant(bubble, SpxSayBubbleType::RightThink)->is_visible_in_tree());
	sprite->queue_free();
	bubble->notification(Node::NOTIFICATION_INTERNAL_PROCESS);
	CHECK_FALSE(bubble->is_visible());
}

TEST_CASE("[SceneTree][SPX] Speaker reevaluates visibility and direction at a stationary anchor") {
	SpeakerFixture f;
	auto *bubble = f.speech();
	f.sprite->set_position(Vector2(100, 2));
	bubble->set_speech(f.sprite, false, "hello", 1);
	f.flush_layout();
	CHECK(bubble->get_position().y > 0);
	// Moving the center up by ten and halving the height keeps the anchor at -18.
	f.sprite->set_trigger_rect(Vector2(0, 10), Size2(10, 20));
	f.flush_layout();
	CHECK(bubble->get_position() == Vector2(100, -18));
	bubble->set_fit_text_to_viewport(false);
	f.sprite->set_trigger_rect(Vector2(), Size2(10, 40));
	f.flush_layout();
	CHECK(bubble->get_position() == Vector2(100, -18));

	auto *platform = f.scene.engine->get_platform();
	platform->set_stage_metrics(Vector2(960, 720), 2);
	f.sprite->set_position(Vector2(252, 180));
	f.flush_layout();
	CHECK(f.variant(bubble, SpxSayBubbleType::LeftSay)->is_visible_in_tree());
	platform->set_stage_metrics(Vector2(480, 0), 1);
	f.flush_layout();
	CHECK(f.variant(bubble, SpxSayBubbleType::RightSay)->is_visible_in_tree());
	CHECK(bubble->get_scale() == Vector2(1, 1));
	CHECK(bubble->get_speech_sequence() == 1);
}

TEST_CASE("[SceneTree][SPX] Speaker binding tolerates delayed tree entry and removal") {
	SpeakerFixture f;
	auto *bubble = f.speech();
	bubble->notification(Node::NOTIFICATION_INTERNAL_PROCESS);
	f.viewport->remove_child(bubble);
	f.viewport->remove_child(f.sprite);
	bubble->set_speech(f.sprite, true, "pending", 1);
	bubble->notification(Node::NOTIFICATION_INTERNAL_PROCESS);
	f.viewport->add_child(bubble);
	bubble->set_speech(f.sprite, true, "pending", 2);
	f.sprite->set_position(Vector2(380, 200));
	f.viewport->add_child(f.sprite);
	f.flush_layout();
	CHECK(f.variant(bubble, SpxSayBubbleType::RightThink)->is_visible_in_tree());
	CHECK(bubble->get_position() == Vector2(380, 180));
	f.viewport->remove_child(f.sprite);
	f.flush_layout();
	CHECK_FALSE(bubble->is_visible());
	f.viewport->add_child(f.sprite);
}

TEST_CASE("[SceneTree][SPX] Speaker preserves legacy placement when horizontal fitting is impossible") {
	SpeakerFixture f;
	auto *bubble = f.speech();
	auto *legacy = f.speech(false);
	f.sprite->set_position(Vector2(100, 2));
	// No space, less than one glyph, or an authored left edge outside the viewport.
	for (int offset : { 376, 373, -110 }) {
		for (auto *panel : { bubble, legacy }) {
			f.variant(panel, SpxSayBubbleType::LeftSay)->set_position(Vector2(offset, -40));
			panel->set_speech(f.sprite, false, "Wide", f.next_speech_sequence());
		}
		f.flush_layout();
		f.check_same(bubble, legacy);
		CHECK(bubble->get_position() == Vector2(100, -18));
	}
}

TEST_CASE("[SceneTree][SPX] Speaker fits two lines at the fixed anchor by splitting words") {
	SpeakerFixture f;
	auto *bubble = f.speech();
	Label *label = f.label(bubble, SpxSayBubbleType::LeftSay);
	const String word = "MMMMMMMM";
	const real_t width = label->get_theme_font("font")->get_string_size(
			word, HORIZONTAL_ALIGNMENT_LEFT, -1, label->get_theme_font_size("font_size")).x;
	bubble->set_ideal_text_width(Math::ceil(width));
	// Two words cannot share a line, but three words can fit in two split lines.
	bubble->set_max_auto_expand_width(width * 1.75);
	const int line_height = label->get_theme_font("font")->get_height(label->get_theme_font_size("font_size"));
	const int anchor_y = 4 + 2 * (line_height + 1) + label->get_theme_constant("line_spacing") + 2;
	f.sprite->set_position(Vector2(100, anchor_y + 20));
	bubble->set_speech(f.sprite, false, word + " " + word + " " + word, 1);
	f.flush_layout();
	CHECK(bubble->get_position() == Vector2(100, anchor_y));
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	CHECK(label->get_custom_minimum_size().x > width);
	CHECK(label->get_line_count() == 2);
	CHECK(label->get_max_lines_visible() == -1);
}

TEST_CASE("[SceneTree][SPX] Speaker follows rendered camera and changes direction only beyond the center band") {
	SpeakerFixture f;
	auto *bubble = f.speech(false);
	CanvasLayer *ui = memnew(CanvasLayer);
	f.viewport->add_child(ui);
	bubble->reparent(ui, false);
	bubble->set_speech(f.sprite, false, "follow", 7);
	CHECK(bubble->get_position() == Vector2(100, 160));
	for (int x : { 200, 240, 248, 249, 242, 232, 231 }) {
		f.viewport->set_canvas_transform(Transform2D(0, Vector2(x - 100, -15)));
		f.flush_layout();
		CHECK(bubble->get_position() == Vector2(x, 145));
		CHECK(f.variant(bubble, SpxSayBubbleType::LeftSay)->is_visible() == (x != 249 && x != 242 && x != 232));
		CHECK(bubble->get_speech_sequence() == 7);
	}
	f.viewport->set_canvas_transform(Transform2D(0, Vector2(2, 2), 0, Vector2(10, -50)));
	f.flush_layout();
	CHECK(bubble->get_position() == Vector2(210, 270));
	CHECK(bubble->get_scale() == Vector2(2, 2));
	memdelete(f.sprite);
	f.flush_layout();
	CHECK_FALSE(bubble->get_target_global_rect().has_area());
}

TEST_CASE("[SceneTree][SPX] Speaker tracks each smoothed Camera2D frame in a separate UI canvas") {
	SpeakerFixture f;
	auto *bubble = f.speech(false);
	CanvasLayer *ui = memnew(CanvasLayer);
	f.viewport->add_child(ui);
	bubble->reparent(ui, false);
	Camera2D *camera = memnew(Camera2D);
	camera->set_position(Vector2(100, 180));
	camera->set_process_callback(Camera2D::CAMERA2D_PROCESS_IDLE);
	f.viewport->add_child(camera);
	camera->make_current();
	camera->set_zoom(Vector2(1.5, 1.5));
	camera->set_position_smoothing_enabled(true);
	camera->reset_smoothing();
	camera->force_update_scroll();
	bubble->set_speech(f.sprite, true, "follow", 7);
	camera->set_position(Vector2(180, 180));
	real_t previous = bubble->get_position().x;
	for (int i = 0; i < 5; ++i) {
		SceneTree::get_singleton()->process(1.0 / 60);
		const Vector2 expected = f.viewport->get_canvas_transform().xform(Vector2(100, 160));
		CHECK(bubble->get_position().is_equal_approx(expected));
		CHECK(bubble->get_scale().is_equal_approx(Vector2(1.2, 1.2)));
		CHECK(expected.x < previous);
		CHECK(expected.x > 120);
		previous = expected.x;
	}
}

TEST_CASE("[SceneTree][SPX] Speaker restores an offscreen truncated baseline and follows a replacement sprite") {
	SpeakerFixture f;
	auto *adaptive = f.speech();
	auto *legacy = f.speech(false);
	f.sprite->set_position(Vector2(80, 28));
	for (auto *bubble : { adaptive, legacy }) {
		bubble->set_speech(f.sprite, false, "first\nsecond\nthird", 3);
	}
	f.flush_layout();
	CHECK(f.label(legacy, SpxSayBubbleType::LeftSay)->get_max_lines_visible() == 1);
	CHECK(f.label(adaptive, SpxSayBubbleType::LeftSay)->get_max_lines_visible() == -1);
	for (int i = 0; i < 3; ++i) {
		f.sprite->set_position(Vector2(80, -1));
		f.flush_layout();
		f.check_same(adaptive, legacy);
		f.sprite->set_position(Vector2(80, 28));
		f.flush_layout();
		CHECK(adaptive->get_position().y > 8);
	}
	memdelete(f.sprite);
	f.flush_layout();
	CHECK_FALSE(adaptive->is_visible());
	SpxSprite *next = memnew(SpxSprite);
	f.viewport->add_child(next);
	next->set_position(Vector2(150, 190));
	adaptive->set_speech(next, false, "next", 4);
	f.flush_layout();
	CHECK(adaptive->is_visible());
	CHECK(adaptive->get_position() == Vector2(150, 190));
	CHECK(adaptive->get_target_global_rect().has_area());
}

TEST_CASE("[SceneTree][SPX] Speaker can move down without widening when auto expansion is disabled") {
	SpeakerFixture f;
	auto *bubble = f.speech();
	bubble->set_auto_expand_to_fit(false);
	bubble->set_ideal_text_width(60);
	f.sprite->set_position(Vector2(40, 85));
	bubble->set_speech(f.sprite, false, "one two three four five six seven eight nine ten", 1);
	f.flush_layout();
	Label *label = f.label(bubble, SpxSayBubbleType::LeftSay);
	CHECK(label->get_custom_minimum_size().x == 60);
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(bubble->get_position().y > 65);
	CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));
}

TEST_CASE("[SceneTree][SPX] Adaptive speaker expands before moving and restores the original origin") {
	SpeakerFixture f;
	auto *bubble = f.speech();
	bubble->set_ideal_text_width(60);
	f.sprite->set_position(Vector2(40, 85));
	bubble->set_speech(f.sprite, false, "one two three four five six seven eight nine ten eleven twelve", 1);
	f.flush_layout();
	Label *label = f.label(bubble, SpxSayBubbleType::LeftSay);
	CHECK(bubble->get_position() == Vector2(40, 65));
	CHECK(label->get_custom_minimum_size().x > 60);
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));

	f.sprite->set_position(Vector2(40, 2));
	bubble->set_speech(f.sprite, false, "Hi\nHi", 2);
	f.flush_layout();
	CHECK(bubble->get_position().x == 40);
	CHECK(bubble->get_position().y > 0);
	CHECK(label->get_custom_minimum_size().x < 60);
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));
	CHECK(f.sprite->get_position() == Vector2(40, 2));
	bubble->set_adaptive_placement_enabled(false);
	CHECK(bubble->get_position() == Vector2(40, -18));
	bubble->set_adaptive_placement_enabled(true);
	CHECK(bubble->get_position().y > 0);
	for (int x : { 1, 479 }) {
		f.sprite->set_position(Vector2(x, 359));
		f.flush_layout();
		CHECK(bubble->get_position() == Vector2(x, 339));
		CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));
	}
}

TEST_CASE("[SceneTree][SPX] Playground speech uses the smallest width that fits after moving down") {
	SpeakerFixture f;
	f.viewport->set_size(Size2i(640, 480));
	f.scene.engine->get_platform()->set_stage_metrics(Vector2(640, 480), 1);
	f.sprite->set_position(Vector2(160, 2));
	auto *bubble = f.speech();
	bool think = false;
	String text;
	SUBCASE("Say") {
		text =
			"This deliberately oversized message exercises truncation and recovery. It contains enough words to "
			"need many visual lines when the bubble is narrow. Move the actor near the top edge until vertical "
			"space is severely limited, continue outside the viewport, and then return toward the center. The "
			"bubble should use arbitrary wrapping and an ellipsis only when the complete message cannot fit. "
			"When enough space returns, the full text should become visible again without width flicker.";
	}
	SUBCASE("Think") {
		think = true;
		text =
			"This long thought checks the complete fitting path. Move the thinker close to the top of the fixed "
			"viewport, across the center line, toward both side boundaries, and finally outside the viewport. "
			"The cloud contour, tail ellipses, wrapping, width recovery, and truncation state should remain "
			"stable throughout the trip.";
	}
	Label *label = f.label(bubble, think ? SpxSayBubbleType::LeftThink : SpxSayBubbleType::LeftSay);
	if (think) {
		label->add_theme_font_size_override("font_size", 24);
	}
	bubble->set_speech(f.sprite, think, text, 1);
	f.flush_layout();
	const real_t width = label->get_custom_minimum_size().x;
	CHECK(width > bubble->get_ideal_text_width());
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
	CHECK(bubble->get_position().x == 160);
	CHECK(bubble->get_position().y > 0);
	CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));
	CHECK(f.sprite->get_position() == Vector2(160, 2));

	bubble->set_max_auto_expand_width(width - 1);
	f.flush_layout();
	CHECK(bubble->get_position() == Vector2(160, -18));
	bubble->set_max_auto_expand_width(0);
	for (int y : { 2, 240, 2 }) {
		f.sprite->set_position(Vector2(160, y));
		f.flush_layout();
		CHECK(label->get_custom_minimum_size().x == width);
		CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));
	}

	bubble->set_auto_expand_to_fit(false);
	f.flush_layout();
	CHECK(bubble->get_position() == Vector2(160, -18));

	bubble->set_auto_expand_to_fit(true);
	bubble->set_speech(f.sprite, think, "This fits at the ideal width after moving down.", 2);
	f.flush_layout();
	CHECK(label->get_custom_minimum_size().x == bubble->get_ideal_text_width());
	CHECK(bubble->get_position().y > 0);
	CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));
	f.sprite->set_position(Vector2(160, 240));
	f.flush_layout();
	CHECK(bubble->get_position() == Vector2(160, 220));
	CHECK(label->get_custom_minimum_size().x <= bubble->get_ideal_text_width());
}

TEST_CASE("[SceneTree][SPX] Adaptive speaker gates on pre-offset center and preserves legacy fallback") {
	SpeakerFixture f;
	auto *adaptive = f.speech();
	auto *legacy = f.speech(false);
	f.sprite->set_trigger_rect(Vector2(0, -10), Size2(10, 80));
	for (auto *bubble : { adaptive, legacy }) {
		bubble->set_speech(f.sprite, false, "hello\nthere", 1);
	}
	for (real_t y : { -10.f, -10.01f, -100.f, -9.99f, 350.f, 400.f }) {
		f.sprite->set_position(Vector2(100, y));
		f.flush_layout();
		CHECK(legacy->get_position().y == doctest::Approx(y - 30));
		if (y >= -10 && y < 350) {
			CHECK(adaptive->get_position().y > 0);
			CHECK(f.viewport->get_visible_rect().encloses(adaptive->get_target_global_rect()));
		} else {
			f.check_same(adaptive, legacy);
		}
	}
	f.sprite->set_position(Vector2(100, 35));
	for (auto *bubble : { adaptive, legacy }) {
		bubble->set_speech(f.sprite, false, String("a\n").repeat(60), 2);
	}
	f.flush_layout();
	f.check_same(adaptive, legacy);
	CHECK(adaptive->get_position().y == 5);
}

TEST_CASE("[SceneTree][SPX] Bottom overflow moves only the speaker origin upwards") {
	SpeakerFixture f;
	auto *bubble = f.speech();
	Control *variant = f.variant(bubble, SpxSayBubbleType::LeftSay);
	variant->set_position(Vector2(0, 0));
	f.sprite->set_position(Vector2(80, 359));
	bubble->set_speech(f.sprite, false, "bottom", 1);
	f.flush_layout();
	CHECK(bubble->get_position().x == 80);
	CHECK(bubble->get_position().y < 339);
	CHECK(f.viewport->get_visible_rect().encloses(bubble->get_target_global_rect()));
	CHECK(f.sprite->get_position() == Vector2(80, 359));
}

TEST_CASE("[SceneTree][SPX] Adjusted speaker overlap only reorders the committed rectangles") {
	SpeakerFixture f;
	auto *newer = f.speech();
	auto *older = f.speech();
	SpxSprite *other = memnew(SpxSprite);
	f.viewport->add_child(other);
	other->set_position(Vector2(108, 44));
	newer->set_speech(other, false, "new", 9);
	older->set_speech(f.sprite, false, "old", 2);
	f.flush_layout();
	const Rect2 stationary = newer->get_target_global_rect();
	CHECK_FALSE(stationary.intersects(older->get_target_global_rect()));
	f.sprite->set_position(Vector2(100, 3));
	f.flush_layout();
	CHECK(stationary.intersects(older->get_target_global_rect()));
	CHECK(newer->get_index() > older->get_index());
	CHECK(newer->get_target_global_rect() == stationary);
	const Rect2 adjusted = older->get_target_global_rect();
	f.flush_layout();
	CHECK(older->get_target_global_rect() == adjusted);
	CHECK(older->get_speech_sequence() == 2);
}

TEST_CASE("[SceneTree][SPX] Say and Think tighten complete lines before committing the background") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_uninitialized_bubble(Vector2(200, 280), 1);
	for (auto type : { SpxSayBubbleType::LeftSay, SpxSayBubbleType::RightSay,
				SpxSayBubbleType::LeftThink, SpxSayBubbleType::RightThink }) {
		Label *label = fixture.label(bubble, type);
		Control *variant = fixture.variant(bubble, type);
		Control *background = Object::cast_to<Control>(variant->get_node(NodePath("BG")));
		// Match UiSay's speech panel insets and thought cloud margins.
		const bool think = type == SpxSayBubbleType::LeftThink || type == SpxSayBubbleType::RightThink;
		const int inset = think ? 32 : 15;
		Ref<StyleBoxFlat> panel;
		panel.instantiate();
		panel->set_content_margin(SIDE_LEFT, inset);
		panel->set_content_margin(SIDE_RIGHT, inset);
		panel->set_content_margin(SIDE_TOP, type == SpxSayBubbleType::RightSay ? 13 : inset);
		panel->set_content_margin(SIDE_BOTTOM, think ? 32 : 27);
		background->add_theme_style_override("panel", panel);
		const bool right = variant->get_h_grow_direction() == Control::GROW_DIRECTION_BEGIN;
		const Vector2 anchor = variant->get_global_position() + Vector2(right ? variant->get_size().x : 0, variant->get_size().y);
		Ref<StyleBoxFlat> style;
		style.instantiate();
		style->set_content_margin(SIDE_LEFT, 4);
		style->set_content_margin(SIDE_RIGHT, 6);
		label->add_theme_style_override("normal", style);
		const String word = "WelcomeTo";
		const real_t width = Math::ceil(label->get_theme_font("font")->get_string_size(
				word, HORIZONTAL_ALIGNMENT_LEFT, -1, label->get_theme_font_size("font_size")).x + 10);
		REQUIRE(width > 80);
		REQUIRE(width < 160);
		const String wrapped = "Welcome " + word;
		auto check_layout = [&](const String &p_text, int p_lines, real_t p_width) {
			bubble->set_label_text(type, p_text, fixture.next_speech_sequence());
			const Rect2 target = bubble->get_target_global_rect();
			fixture.flush_layout();
			CHECK(bubble->get_target_global_rect() == target);
			CHECK(label->get_custom_minimum_size().x == doctest::Approx(p_width));
			CHECK(label->get_text() == p_text);
			CHECK(label->get_line_count() == p_lines);
			CHECK(label->get_visible_line_count() == p_lines);
			CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
			const Rect2 rect = bubble->get_target_global_rect();
			CHECK(background->get_global_rect() == rect);
			CHECK(rect.size.x == p_width + 2 * inset);
			CHECK(rect.get_end().y == anchor.y);
			CHECK((right ? rect.get_end().x : rect.position.x) == anchor.x);
			bubble->set_label_text(type, p_text, fixture.next_speech_sequence());
			fixture.flush_layout();
			CHECK(bubble->get_target_global_rect() == rect);
		};
		check_layout("i", 1, 30);
		check_layout(word, 1, width);
		check_layout("Hi\n" + word, 2, width);
		const real_t two_line_height = label->get_custom_minimum_size().y;
		check_layout(wrapped, 2, width);
		CHECK(label->get_custom_minimum_size().y == two_line_height);
		// At exactly one word's width the separating space forces a third line.
		check_layout(word + " " + word, 2, 160);
		CHECK(label->get_custom_minimum_size().y == two_line_height);
		check_layout(wrapped + "\nHi", 3, width);
		check_layout("i", 1, 30);
	}
}

TEST_CASE("[SceneTree][SPX] Say and Think keep compact fallback widths across the top boundary") {
	SayBubbleFixture fixture;
	for (auto type : { SpxSayBubbleType::LeftSay, SpxSayBubbleType::LeftThink }) {
		SpxSayBubble *bubble = fixture.add_uninitialized_bubble(Vector2(100, 240), 1);
		Label *label = fixture.label(bubble, type);
		Control *variant = fixture.variant(bubble, type);
		variant->set_position(Vector2(0, -variant->get_size().y));
		bubble->set_label_text(type, "Hello", fixture.next_speech_sequence());
		fixture.flush_layout();
		const Size2 compact = label->get_custom_minimum_size();
		REQUIRE(compact.x == fixture.wrapped_width(label, 160));
		const real_t decoration = variant->get_combined_minimum_size().y - label->get_combined_minimum_size().y;
		const real_t boundary = compact.y + decoration + 4;
		for (int i = 0; i < 6; ++i) {
			const bool fallback = i % 2 == 0;
			bubble->set_position(Vector2(100, boundary - (fallback ? 1 : 0)));
			fixture.flush_layout();
			CHECK(label->get_autowrap_mode() == (fallback ? TextServer::AUTOWRAP_ARBITRARY : TextServer::AUTOWRAP_WORD_SMART));
			CHECK(label->get_custom_minimum_size() == compact);
			CHECK(label->get_max_lines_visible() == -1);
			CHECK(label->get_visible_line_count() == 1);
			CHECK(bubble->get_target_global_rect().get_end().y == bubble->get_position().y);
		}

		bubble->set_label_text(type, "Hello\nHi", fixture.next_speech_sequence());
		fixture.flush_layout();
		const Ref<Font> font = label->get_theme_font("font");
		const int font_size = label->get_theme_font_size("font_size");
		const real_t ellipsis = Math::ceil(font->get_char_size(0x2026, font_size).x);
		const real_t with_ellipsis = compact.x + ellipsis;
		CHECK(label->get_custom_minimum_size() == Size2(with_ellipsis, compact.y));
		CHECK(label->get_max_lines_visible() == 1);
		CHECK(label->get_visible_line_count() == 1);
		CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_TRIM_ELLIPSIS);
		CHECK(label->get_text() == "Hello\nHi");

		// No room for the whole visible line plus its ellipsis. Keep the fitting width.
		bubble->set_ideal_text_width(with_ellipsis - 1);
		fixture.flush_layout();
		CHECK(label->get_custom_minimum_size().x == with_ellipsis - 1);
		CHECK(label->get_max_lines_visible() == 1);
		bubble->set_ideal_text_width(160);
		// The font adds spacing to the ellipsis beyond its raw glyph advance.
		// Reject the trial if it trims a glyph, even with the same visible line count.
		Ref<FontVariation> spaced;
		spaced.instantiate();
		spaced->set_base_font(font);
		spaced->set_spacing(TextServer::SPACING_GLYPH, 4);
		label->add_theme_font_override("font", spaced);
		bubble->set_label_text(type, "Hello\nHi", fixture.next_speech_sequence());
		fixture.flush_layout();
		CHECK(label->get_custom_minimum_size().x == 160);
		CHECK(label->get_max_lines_visible() == 1);
		label->remove_theme_font_override("font");
		bubble->set_position(Vector2(100, 240));
		fixture.flush_layout();
		CHECK(label->get_custom_minimum_size().x == compact.x);
		CHECK(label->get_visible_line_count() == 2);
		CHECK(label->get_max_lines_visible() == -1);
		CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
	}
}

TEST_CASE("[SceneTree][SPX] Say bubble rejects a two-line trial that grows taller or overflows") {
	SayBubbleFixture fixture;
	const auto type = SpxSayBubbleType::LeftSay;
	SpxSayBubble *bubble = fixture.add_uninitialized_bubble(Vector2(100, 240), 1);
	Label *label = fixture.label(bubble, type);
	const int font_size = label->get_theme_font_size("font_size");
	String text;

	SUBCASE("A tab moves to the second line and pushes the score past the candidate width") {
		bubble->set_ideal_text_width(120);
		PackedFloat32Array stops;
		stops.push_back(40);
		label->set_tab_stops(stops);
		text = "Player Score\t123";
	}
	SUBCASE("Reflow splits two tall initials across both lines") {
		Ref<FontFile> initials = fixture.load_av_subset();
		TypedArray<Font> fallbacks;
		fallbacks.push_back(label->get_theme_font("font"));
		initials->set_fallbacks(fallbacks);
		initials->set_cache_ascent(0, font_size, 30);
		label->add_theme_font_override("font", initials);
		text = "Alice met Andy today";
	}

	// Verify that the same line count alone would accept the unsafe width.
	Ref<TextParagraph> paragraph;
	paragraph.instantiate();
	paragraph->set_alignment(HORIZONTAL_ALIGNMENT_LEFT);
	paragraph->set_break_flags(TextServer::BREAK_MANDATORY | TextServer::BREAK_WORD_BOUND |
			TextServer::BREAK_ADAPTIVE | TextServer::BREAK_TRIM_EDGE_SPACES);
	paragraph->add_string(text, label->get_theme_font("font"), font_size);
	paragraph->tab_align(label->get_tab_stops());
	paragraph->set_width(bubble->get_ideal_text_width());
	REQUIRE(paragraph->get_line_count() == 2);
	const real_t candidate = MAX(paragraph->get_line_size(0).x, paragraph->get_line_size(1).x);
	const real_t height = paragraph->get_line_size(0).y + paragraph->get_line_size(1).y;
	REQUIRE(candidate < bubble->get_ideal_text_width());
	paragraph->set_width(candidate);
	REQUIRE(paragraph->get_line_count() == 2);
	if (label->get_tab_stops().is_empty()) {
		REQUIRE(paragraph->get_line_size(0).y + paragraph->get_line_size(1).y > height);
	} else {
		REQUIRE(paragraph->get_line_size(1).x > candidate);
	}

	bubble->set_label_text(type, text, fixture.next_speech_sequence());
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == bubble->get_ideal_text_width());
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
	CHECK(label->get_visible_line_count() == 2);
	CHECK(label->get_max_lines_visible() == -1);
}

TEST_CASE("[SceneTree][SPX] Truncated bubbles only tighten when the visible line can carry an ellipsis") {
	SayBubbleFixture fixture;
	const auto type = SpxSayBubbleType::LeftSay;
	SpxSayBubble *bubble = fixture.add_uninitialized_bubble(Vector2(100, 10), 1);
	Control *variant = fixture.variant(bubble, type);
	variant->set_position(Vector2(0, -variant->get_size().y));
	Label *label = fixture.label(bubble, type);
	String text = "Hello\nHi";
	real_t expected_width = bubble->get_ideal_text_width();

	SUBCASE("The last visible paragraph is empty") {
		text = "\nHi";
	}
	SUBCASE("Justification can change the final glyph positions") {
		label->set_horizontal_alignment(HORIZONTAL_ALIGNMENT_FILL);
	}
	SUBCASE("An empty ellipsis setting uses the default Unicode ellipsis") {
		label->set_ellipsis_char(String());
		const Ref<Font> font = label->get_theme_font("font");
		const int size = label->get_theme_font_size("font_size");
		expected_width = Math::ceil(font->get_string_size("Hello", HORIZONTAL_ALIGNMENT_LEFT, -1, size).x +
				font->get_char_size(0x2026, size).x);
		REQUIRE(expected_width < bubble->get_ideal_text_width());
	}
	SUBCASE("A subset font has neither an ellipsis nor a period for the three-dot fallback") {
		Ref<FontFile> subset = fixture.load_av_subset();
		REQUIRE(subset->has_char('A'));
		REQUIRE_FALSE(subset->has_char(0x2026));
		REQUIRE_FALSE(subset->has_char('.'));
		label->add_theme_font_override("font", subset);
		text = "AVA\nAV";
	}

	bubble->set_label_text(type, text, fixture.next_speech_sequence());
	fixture.flush_layout();
	CHECK(label->get_text() == text);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	CHECK(label->get_line_count() == 2);
	CHECK(label->get_max_lines_visible() == 1);
	CHECK(label->get_visible_line_count() == 1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_TRIM_ELLIPSIS);
	CHECK(label->get_custom_minimum_size().x == expected_width);

	bubble->set_position(Vector2(100, 240));
	fixture.flush_layout();
	CHECK(label->get_visible_line_count() == 2);
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
}

TEST_CASE("[SceneTree][SPX] Bubble minimum respects narrow viewports and offscreen initialization") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_uninitialized_bubble(Vector2(-200, 200), 1);
	Label *label = fixture.label(bubble, SpxSayBubbleType::LeftSay);
	bubble->set_label_text(SpxSayBubbleType::LeftSay, "i", fixture.next_speech_sequence());
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == 30);
	bubble->set_position(Vector2(100, 200));
	bubble->set_ideal_text_width(22);
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == 22);
	bubble->set_ideal_text_width(160);
	bubble->set_position(Vector2(450, 200));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x < 30);
	CHECK(label->get_custom_minimum_size().x >= 1);
}

TEST_CASE("[SceneTree][SPX] Say bubble uses a boolean text fitting policy") {
	SpxSayBubble bubble;
	CHECK(bubble.is_fit_text_to_viewport());
	CHECK(bubble.is_auto_expand_to_fit());
	CHECK(bubble.get_max_auto_expand_width() == 0);
	CHECK(bubble.get_ideal_text_width() == 160);
	bubble.set_fit_text_to_viewport(false);
	bubble.set_fit_text_to_viewport(false);
	bubble.set_auto_expand_to_fit(false);
	bubble.set_auto_expand_to_fit(false);
	bubble.set_max_auto_expand_width(240);
	bubble.set_max_auto_expand_width(240);
	bubble.set_ideal_text_width(200);
	bubble.set_ideal_text_width(200);
	CHECK_FALSE(bubble.is_fit_text_to_viewport());
	CHECK_FALSE(bubble.is_auto_expand_to_fit());
	CHECK(bubble.get_max_auto_expand_width() == 240);
	CHECK(bubble.get_ideal_text_width() == 200);

	bubble.set_fit_text_to_viewport(true);
	bubble.set_auto_expand_to_fit(true);
	bubble.set_max_auto_expand_width(-1);
	bubble.set_ideal_text_width(0);
	CHECK(bubble.is_fit_text_to_viewport());
	CHECK(bubble.is_auto_expand_to_fit());
	CHECK(bubble.get_max_auto_expand_width() == 0);
	CHECK(bubble.get_ideal_text_width() == 1);
}

TEST_CASE("[SceneTree][SPX] Say bubble selects variants and preserves text") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 180), 160, false);
	const String text = "  Ahhhhhhhh!!!!  \nsecond line";

	for (int type = 0; type < 4; ++type) {
		bubble->set_label_text(static_cast<SpxSayBubbleType>(type), text,
				fixture.next_speech_sequence());
		for (int candidate = 0; candidate < 4; ++candidate) {
			Label *label = SayBubbleFixture::label(
					bubble, static_cast<SpxSayBubbleType>(candidate));
			CHECK(label->is_visible_in_tree() == (candidate == type));
		}
		CHECK(SayBubbleFixture::label(
					  bubble, static_cast<SpxSayBubbleType>(type))
						->get_text() == text);
	}
}

TEST_CASE("[SceneTree][SPX] Say bubble narrows overflowing text in Godot") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble =
			fixture.add_bubble(Vector2(350, 180), 180, true);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	const real_t fitted_width = label->get_custom_minimum_size().x;
	const Rect2 target_rect = bubble->get_target_global_rect();

	CHECK(fitted_width < 160);
	CHECK(fitted_width >= 1);
	CHECK(target_rect.get_end().x <= fixture.viewport->get_size().x);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);

	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == fitted_width);
	CHECK(bubble->get_target_global_rect() == target_rect);
}

TEST_CASE("[SceneTree][SPX] Say bubble keeps one line when top space is insufficient") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble =
			fixture.add_bubble(Vector2(240, 10), 160, true);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);

	fixture.flush_layout();

	CHECK(label->get_max_lines_visible() == 1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_TRIM_ELLIPSIS);

	label->set_autowrap_mode(TextServer::AUTOWRAP_WORD_SMART);
	SayBubbleFixture::variant(bubble, SpxSayBubbleType::LeftSay)
			->emit_signal(SNAME("resized"));
	fixture.flush_layout();
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
}

TEST_CASE("[SceneTree][SPX] Arbitrary wrapping can avoid word-wrap truncation") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 30), 1, true);
	bubble->set_auto_expand_to_fit(false);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	const String text = "MMMMMM MMMMMM MM";
	const Ref<Font> font = label->get_theme_font(SNAME("font"));
	const int font_size = label->get_theme_font_size(SNAME("font_size"));
	const real_t two_line_width = Math::ceil(
			font->get_string_size(text, HORIZONTAL_ALIGNMENT_LEFT, -1, font_size).x *
			0.5);
	bubble->set_ideal_text_width(two_line_width);
	bubble->set_label_text(SpxSayBubbleType::LeftSay, text,
			fixture.next_speech_sequence());
	fixture.flush_layout();

	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
}

TEST_CASE("[SceneTree][SPX] Truncated text recovers when vertical space returns") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 10), 80, true);
	bubble->set_ideal_text_width(80);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);

	fixture.flush_layout();
	CHECK(label->get_max_lines_visible() == 1);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_TRIM_ELLIPSIS);

	bubble->set_position(Vector2(240, 300));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(80));
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
}

TEST_CASE("[SceneTree][SPX] Text fitting leaves an offscreen anchor unchanged") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(-20, 180), 160, true);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);

	fixture.flush_layout();

	const real_t expected_width = fixture.wrapped_width(label, 160);
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(expected_width));

	SayBubbleFixture::variant(bubble, SpxSayBubbleType::LeftSay)
			->emit_signal(SNAME("resized"));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(expected_width));
}

TEST_CASE("[SceneTree][SPX] Moving an expanded bubble offscreen preserves its layout") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(40, 50), 60, true);
	bubble->set_ideal_text_width(60);
	bubble->set_max_auto_expand_width(260);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	const Size2 expanded_minimum = label->get_custom_minimum_size();
	const int max_lines_visible = label->get_max_lines_visible();
	const TextServer::OverrunBehavior overrun =
			label->get_text_overrun_behavior();
	REQUIRE(expanded_minimum.x > 60);

	bubble->set_position(Vector2(-20, 50));
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size() == expanded_minimum);
	CHECK(label->get_max_lines_visible() == max_lines_visible);
	CHECK(label->get_text_overrun_behavior() == overrun);
}

TEST_CASE("[SceneTree][SPX] Moving a truncated bubble offscreen preserves its layout") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 10), 80, true);
	bubble->set_ideal_text_width(80);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	const Size2 fitted_minimum = label->get_custom_minimum_size();
	const int max_lines_visible = label->get_max_lines_visible();
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	REQUIRE(max_lines_visible == 1);
	REQUIRE(label->get_text_overrun_behavior() ==
			TextServer::OVERRUN_TRIM_ELLIPSIS);

	bubble->set_position(Vector2(-20, 10));
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size() == fitted_minimum);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	CHECK(label->get_max_lines_visible() == max_lines_visible);
	CHECK(label->get_text_overrun_behavior() ==
			TextServer::OVERRUN_TRIM_ELLIPSIS);
}

TEST_CASE("[SceneTree][SPX] Say bubble initializes wrapping for an offscreen anchor") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(490, 180), 160, true);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::RightSay);
	label->set_autowrap_mode(TextServer::AUTOWRAP_OFF);
	label->set_custom_minimum_size(Size2(1, 20));
	bubble->set_label_text(SpxSayBubbleType::RightSay,
			"offscreen anchors still need natural wrapping before fitting",
			fixture.next_speech_sequence());

	fixture.flush_layout();

	CHECK(bubble->get_position() == Vector2(490, 180));
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(160));
}

TEST_CASE("[SceneTree][SPX] New offscreen text clears previous truncation") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(350, 10), 160, true);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::RightSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::RightSay);
	fixture.flush_layout();

	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	REQUIRE(label->get_max_lines_visible() >= 1);
	REQUIRE(label->get_max_lines_visible() < label->get_line_count());

	const String replacement =
		"alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu";
	bubble->set_position(Vector2(485, 260));
	bubble->set_label_text(SpxSayBubbleType::RightSay, replacement,
			fixture.next_speech_sequence());
	fixture.flush_layout();

	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
	CHECK(label->get_visible_line_count() == label->get_line_count());
	CHECK(label->get_custom_minimum_size() == Size2(160, 20));
}

TEST_CASE("[SceneTree][SPX] Disabled fitting defers the natural layout reset") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(490, 180), 160, false);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::RightThink);
	label->set_autowrap_mode(TextServer::AUTOWRAP_ARBITRARY);
	label->set_max_lines_visible(1);
	label->set_text_overrun_behavior(TextServer::OVERRUN_TRIM_ELLIPSIS);
	label->set_custom_minimum_size(Size2(73, 9));
	bubble->set_label_text(SpxSayBubbleType::RightThink,
			"new text keeps authored layout while fitting is disabled",
			fixture.next_speech_sequence());
	fixture.flush_layout();

	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	CHECK(label->get_max_lines_visible() == 1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_TRIM_ELLIPSIS);
	CHECK(label->get_custom_minimum_size() == Size2(73, 9));

	bubble->set_fit_text_to_viewport(true);
	fixture.flush_layout();

	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
	CHECK(label->get_custom_minimum_size() == Size2(160, 20));
}

TEST_CASE("[SceneTree][SPX] Say bubble measures LabelSettings spacing") {
	auto measure_height = [](real_t p_line_spacing, real_t p_paragraph_spacing) {
		SayBubbleFixture fixture;
		SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 300), 160, true);
		Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
		Ref<LabelSettings> settings;
		settings.instantiate();
		settings->set_font(label->get_theme_font(SNAME("font")));
		settings->set_font_size(16);
		settings->set_line_spacing(p_line_spacing);
		settings->set_paragraph_spacing(p_paragraph_spacing);
		label->set_label_settings(settings);
		bubble->set_label_text(SpxSayBubbleType::LeftSay,
				"one\ntwo\nthree\nfour\nfive",
				fixture.next_speech_sequence());
		fixture.flush_layout();
		real_t expected_height = 0;
		for (int line = 0; line < label->get_line_count(); ++line) {
			expected_height += MAX(1, label->get_line_height(line)) + 1;
		}
		expected_height += (label->get_line_count() - 1) * static_cast<int>(p_line_spacing);
		expected_height += label->get_text().count("\n") * static_cast<int>(p_paragraph_spacing);
		return Vector2(label->get_custom_minimum_size().y, expected_height);
	};

	const Vector2 zero_spacing_height = measure_height(0, 0);
	const Vector2 spaced_height = measure_height(8, 6);
	CHECK(zero_spacing_height.x == doctest::Approx(zero_spacing_height.y));
	CHECK(spaced_height.x == doctest::Approx(spaced_height.y));
}

TEST_CASE("[SceneTree][SPX] Truncated text includes visible paragraph spacing") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(120, 130), 160, true);
	bubble->set_auto_expand_to_fit(false);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	Ref<LabelSettings> settings;
	settings.instantiate();
	settings->set_font(label->get_theme_font(SNAME("font")));
	settings->set_font_size(16);
	settings->set_line_spacing(0);
	settings->set_paragraph_spacing(6);
	label->set_label_settings(settings);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one\ntwo\nthree\nfour\nfive\nsix\nseven\neight",
			fixture.next_speech_sequence());
	fixture.flush_layout();

	auto expected_height = [label](int p_lines) {
		real_t height = 0.0;
		for (int line = 0; line < p_lines; ++line) {
			height += MAX(1, label->get_line_height(line)) + 1;
		}
		return height + MAX(0, p_lines - 1) * 6;
	};

	const int initial_lines = label->get_max_lines_visible();
	REQUIRE(initial_lines > 1);
	REQUIRE(initial_lines < label->get_line_count());
	CHECK(label->get_custom_minimum_size().y ==
			doctest::Approx(expected_height(initial_lines)));
	CHECK(label->get_visible_line_count() == initial_lines);

	bubble->set_position(Vector2(120, 170));
	fixture.flush_layout();
	const int expanded_lines = label->get_max_lines_visible();
	REQUIRE(expanded_lines > initial_lines);
	REQUIRE(expanded_lines < label->get_line_count());
	CHECK(label->get_custom_minimum_size().y ==
			doctest::Approx(expected_height(expanded_lines)));
	CHECK(label->get_visible_line_count() == expanded_lines);
}

TEST_CASE("[SceneTree][SPX] Truncated multiline text stays stable while moving") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(120, 130), 160, true);
	bubble->set_auto_expand_to_fit(false);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one\ntwo\nthree\nfour\nfive\nsix\nseven\neight\nnine\nten\neleven\ntwelve\nthirteen",
			fixture.next_speech_sequence());
	fixture.flush_layout();

	REQUIRE(label->get_theme_constant(SNAME("paragraph_spacing")) == 0);
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	const int settled_lines = label->get_max_lines_visible();
	const Size2 settled_size = label->get_custom_minimum_size();
	REQUIRE(settled_lines > 1);
	REQUIRE(settled_lines < label->get_line_count());

	for (int frame = 0; frame < 180; ++frame) {
		bubble->set_position(Vector2(120 + frame % 2, 130));
		SceneTree::get_singleton()->process(0);
	}
	fixture.flush_layout();

	CHECK(label->get_max_lines_visible() == settled_lines);
	CHECK(label->get_custom_minimum_size() == settled_size);
}

TEST_CASE("[SceneTree][SPX] Multiline expansion probe converges when height is insufficient") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(20, 171), 160, true);
	Control *variant = SayBubbleFixture::variant(bubble, SpxSayBubbleType::LeftSay);
	variant->set_position(Vector2(0, -variant->get_size().y));
	PanelContainer *background = Object::cast_to<PanelContainer>(
			bubble->get_node(NodePath("VL/BG")));
	Ref<StyleBoxFlat> panel_style;
	panel_style.instantiate();
	panel_style->set_content_margin(SIDE_TOP, 15);
	panel_style->set_content_margin(SIDE_BOTTOM, 27);
	background->add_theme_style_override(SNAME("panel"), panel_style);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one\ntwo\nthree\nfour\nfive",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	REQUIRE(label->get_theme_constant(SNAME("line_spacing")) > 0);
	REQUIRE(label->get_max_lines_visible() >= 1);
	REQUIRE(label->get_max_lines_visible() < label->get_line_count());
	const Size2 settled_size = label->get_custom_minimum_size();
	REQUIRE(label->get_max_lines_visible() == 4);
	const Ref<Font> font = label->get_theme_font("font");
	const int font_size = label->get_theme_font_size("font_size");
	const real_t fourth_line = font->get_string_size("four", HORIZONTAL_ALIGNMENT_LEFT, -1, font_size).x;
	CHECK(settled_size.x == Math::ceil(fourth_line + font->get_char_size(0x2026, font_size).x));

	for (int frame = 0; frame < 200; ++frame) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(label->get_custom_minimum_size() == settled_size);
}

TEST_CASE("[SceneTree][SPX] Empty paragraphs keep expansion probe stable") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(20, 171), 160, true);
	Control *variant = SayBubbleFixture::variant(bubble, SpxSayBubbleType::LeftSay);
	variant->set_position(Vector2(0, -variant->get_size().y));
	PanelContainer *background = Object::cast_to<PanelContainer>(
			bubble->get_node(NodePath("VL/BG")));
	Ref<StyleBoxFlat> panel_style;
	panel_style.instantiate();
	panel_style->set_content_margin(SIDE_TOP, 15);
	panel_style->set_content_margin(SIDE_BOTTOM, 27);
	background->add_theme_style_override(SNAME("panel"), panel_style);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one\n\nthree\n\nfive",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	const Size2 settled_size = label->get_custom_minimum_size();
	CHECK(settled_size.x == doctest::Approx(160));

	for (int frame = 0; frame < 200; ++frame) {
		SceneTree::get_singleton()->process(0);
	}
	CHECK(label->get_custom_minimum_size() == settled_size);
}

TEST_CASE("[SceneTree][SPX] Text fitting handles label growth after layout") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 80), 100, true);
	bubble->set_ideal_text_width(100);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay, "short text",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	label->set_text(
			"one two three four five six seven eight nine ten eleven twelve "
			"thirteen fourteen fifteen sixteen seventeen eighteen");
	label->update_minimum_size();
	fixture.flush_layout();

	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	CHECK(label->get_max_lines_visible() >= 1);
	CHECK(label->get_max_lines_visible() < label->get_line_count());
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_TRIM_ELLIPSIS);
}

TEST_CASE("[SceneTree][SPX] Text fitting corrects label width after layout") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(300, 240), 100, true);
	bubble->set_ideal_text_width(100);
	bubble->set_label_text(SpxSayBubbleType::LeftSay, "short text",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	label->set_custom_minimum_size(Size2(300, label->get_custom_minimum_size().y));
	label->update_minimum_size();
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x < 300);
	CHECK(label->get_custom_minimum_size().x >= 1);
}

TEST_CASE("[SceneTree][SPX] Incomplete say bubble safely skips layout") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = memnew(SpxSayBubble);
	Control *variant_without_label = memnew(Control);
	variant_without_label->set_name("VL");
	variant_without_label->set_size(Size2(40, 20));
	bubble->add_child(variant_without_label);
	fixture.viewport->add_child(bubble);
	SpxSayBubble *empty_bubble = memnew(SpxSayBubble);
	fixture.viewport->add_child(empty_bubble);

	fixture.flush_layout();

	CHECK(bubble->is_inside_tree());
	CHECK(empty_bubble->is_inside_tree());
	ERR_PRINT_OFF;
	bubble->set_label_text(SpxSayBubbleType::LeftSay, "missing label", 1);
	bubble->set_label_text(static_cast<SpxSayBubbleType>(-1), "invalid left", 2);
	bubble->set_label_text(static_cast<SpxSayBubbleType>(4), "invalid right", 3);
	ERR_PRINT_ON;
}

TEST_CASE("[SceneTree][SPX] Say bubble discovers a later active variant") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_uninitialized_bubble(
			Vector2(240, 180), 160, false);
	for (int type = 0; type < 4; ++type) {
		SayBubbleFixture::variant(bubble, static_cast<SpxSayBubbleType>(type))
				->set_visible(type == static_cast<int>(SpxSayBubbleType::RightThink));
	}
	SpxSayBubble *uninitialized = memnew(SpxSayBubble);
	fixture.viewport->add_child(uninitialized);
	fixture.flush_layout();

	CHECK(SayBubbleFixture::variant(bubble, SpxSayBubbleType::RightThink)
			->is_visible_in_tree());
	CHECK(uninitialized->get_target_global_rect() == Rect2());
}

TEST_CASE("[SceneTree][SPX] Say bubble expands once and restores its ideal width") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(40, 50), 60, true);
	bubble->set_ideal_text_width(60);
	bubble->set_max_auto_expand_width(260);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);

	fixture.flush_layout();

	const real_t expanded_width = label->get_custom_minimum_size().x;
	CHECK(expanded_width > 60);
	CHECK(expanded_width <= 260);
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);

	// Horizontal movement that still has room for the cached expansion must not
	// continuously resize and reflow the bubble.
	bubble->set_position(Vector2(60, 50));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(expanded_width));

	const real_t capped_width = expanded_width - 1;
	bubble->set_max_auto_expand_width(capped_width);
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x <= capped_width);

	// Once the ideal width has enough vertical room again, the temporary
	// expansion is discarded and the preferred layout is restored.
	bubble->set_position(Vector2(60, 300));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(60));
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
}

TEST_CASE("[SceneTree][SPX] Expanded layout observes both recovery margins") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(40, 50), 60, true);
	bubble->set_ideal_text_width(60);
	bubble->set_max_auto_expand_width(260);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();
	REQUIRE(label->get_custom_minimum_size().x > 60);

	bubble->set_position(Vector2(414, 50));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x < 64);

	bubble->set_position(Vector2(40, 10));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x > 60);

	bubble->set_position(Vector2(40, 300));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(60));
}

TEST_CASE("[SceneTree][SPX] Target rect rejects hidden and removed content") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 180), 160, false);
	Control *variant = SayBubbleFixture::variant(bubble, SpxSayBubbleType::LeftSay);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();
	REQUIRE(bubble->get_target_global_rect().has_area());

	bubble->hide();
	CHECK(bubble->get_target_global_rect() == Rect2());
	bubble->show();
	variant->hide();
	CHECK(bubble->get_target_global_rect() == Rect2());
	variant->show();
	label->hide();
	CHECK(bubble->get_target_global_rect() == Rect2());
	label->show();

	fixture.viewport->remove_child(bubble);
	CHECK(bubble->get_target_global_rect() == Rect2());
	fixture.viewport->add_child(bubble);
	fixture.flush_layout();

	Node *label_parent = label->get_parent();
	label_parent->remove_child(label);
	CHECK(bubble->get_target_global_rect() == Rect2());
	label_parent->add_child(label);
	fixture.flush_layout();

	Node *variant_parent = variant->get_parent();
	variant_parent->remove_child(variant);
	CHECK(bubble->get_target_global_rect() == Rect2());
	variant_parent->add_child(variant);
}

TEST_CASE("[SceneTree][SPX] Direction changes preserve a fitting expanded width") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 50), 60, true);
	bubble->set_ideal_text_width(60);
	bubble->set_max_auto_expand_width(220);
	const String text =
			"one two three four five six seven eight nine ten eleven twelve";
	bubble->set_label_text(SpxSayBubbleType::LeftThink, text,
			fixture.next_speech_sequence());
	fixture.flush_layout();

	Label *left = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftThink);
	const real_t left_width = left->get_custom_minimum_size().x;
	REQUIRE(left_width > 60);

	bubble->set_label_text(SpxSayBubbleType::RightThink, text,
			bubble->get_speech_sequence());
	fixture.flush_layout();

	Label *right = SayBubbleFixture::label(bubble, SpxSayBubbleType::RightThink);
	CHECK(right->get_custom_minimum_size().x == doctest::Approx(left_width));
	CHECK(right->get_max_lines_visible() == left->get_max_lines_visible());
	CHECK(right->get_text_overrun_behavior() == left->get_text_overrun_behavior());
}

TEST_CASE("[SceneTree][SPX] Changing expanded text does not restore the ideal width first") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(40, 50), 60, true);
	bubble->set_ideal_text_width(60);
	bubble->set_max_auto_expand_width(260);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	const String prefix =
			"one two three four five six seven eight nine ten eleven twelve ";
	bubble->set_label_text(SpxSayBubbleType::LeftSay, prefix + "1",
			fixture.next_speech_sequence());
	fixture.flush_layout();
	REQUIRE(label->get_custom_minimum_size().x > 60);

	for (int frame = 0; frame < 20; ++frame) {
		bubble->set_label_text(SpxSayBubbleType::LeftSay,
				prefix + (frame % 2 == 0 ? "2" : "1"),
				fixture.next_speech_sequence());
		SceneTree::get_singleton()->process(0);
		CHECK(label->get_custom_minimum_size().x > 60);
	}

	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x > 60);
	CHECK(label->get_max_lines_visible() == -1);

	bubble->set_label_text(SpxSayBubbleType::LeftSay, "short",
			fixture.next_speech_sequence());
	SceneTree::get_singleton()->process(0);
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(fixture.wrapped_width(label, 60)));

	bubble->set_label_text(SpxSayBubbleType::LeftSay, prefix + "1",
			fixture.next_speech_sequence());
	SceneTree::get_singleton()->process(0);
	CHECK(label->get_custom_minimum_size().x > 60);
}

TEST_CASE("[SceneTree][SPX] Truncated text retries expansion when horizontal room returns") {
	SayBubbleFixture fixture;
	fixture.viewport->set_size(Size2i(320, 240));
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(230, 130), 160, true);
	bubble->set_max_auto_expand_width(260);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve "
			"thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	const real_t constrained_width = label->get_custom_minimum_size().x;
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	REQUIRE(constrained_width < 160);

	// A small boundary movement stays inside the growth hysteresis.
	bubble->set_position(Vector2(225, 130));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(constrained_width));

	bubble->set_position(Vector2(20, 130));
	fixture.flush_layout();
	const real_t expanded_width = label->get_custom_minimum_size().x;
	CHECK(expanded_width > 160);
	CHECK(expanded_width <= 260);
	CHECK(label->get_max_lines_visible() == -1);

	// Once expanded, movement that leaves enough room keeps the cached width.
	bubble->set_position(Vector2(21, 130));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(expanded_width));
}

TEST_CASE("[SceneTree][SPX] Failed expansion probe stays stable near a boundary") {
	SayBubbleFixture fixture;
	fixture.viewport->set_size(Size2i(320, 240));
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(20, 130), 160, true);
	bubble->set_max_auto_expand_width(260);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve "
			"thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty "
			"twenty-one twenty-two twenty-three twenty-four twenty-five twenty-six",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	const Size2 stable_size = label->get_custom_minimum_size();
	bubble->set_position(Vector2(21, 130));
	SceneTree::get_singleton()->process(0);

	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	CHECK(label->get_custom_minimum_size() == stable_size);
}

TEST_CASE("[SceneTree][SPX] Expansion retries after a wider failed probe") {
	SayBubbleFixture fixture;
	fixture.viewport->set_size(Size2i(320, 240));
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(140, 130), 160, true);
	bubble->set_max_auto_expand_width(260);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve "
			"thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	REQUIRE(label->get_custom_minimum_size().x == doctest::Approx(160));

	bubble->set_position(Vector2(20, 130));
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x > 160);
	CHECK(label->get_max_lines_visible() == -1);
}

TEST_CASE("[SceneTree][SPX] Expansion retries after vertical capacity increases") {
	SayBubbleFixture fixture;
	fixture.viewport->set_size(Size2i(320, 240));
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(20, 70), 160, true);
	bubble->set_max_auto_expand_width(260);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve "
			"thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();

	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	REQUIRE(label->get_custom_minimum_size().x == doctest::Approx(160));

	bubble->set_position(Vector2(20, 130));
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x > 160);
	CHECK(label->get_max_lines_visible() == -1);
}

TEST_CASE("[SceneTree][SPX] Say bubble measures styled RTL uppercase text") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 80), 60, true);
	bubble->set_ideal_text_width(60);
	bubble->set_max_auto_expand_width(260);
	Control *variant = SayBubbleFixture::variant(bubble, SpxSayBubbleType::LeftSay);
	variant->set_h_grow_direction(Control::GROW_DIRECTION_BOTH);
	variant->set_v_grow_direction(Control::GROW_DIRECTION_BOTH);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	Ref<LabelSettings> settings;
	settings.instantiate();
	settings->set_font_size(18);
	settings->set_line_spacing(2);
	settings->set_paragraph_spacing(3);
	label->set_label_settings(settings);
	label->set_layout_direction(Control::LAYOUT_DIRECTION_LTR);
	label->set_text_direction(Control::TEXT_DIRECTION_INHERITED);
	label->set_uppercase(true);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten\nsecond paragraph",
			fixture.next_speech_sequence());

	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x >= 60);
	CHECK(label->get_line_count() >= 1);

	settings->set_font(label->get_theme_font(SNAME("font")));
	label->set_layout_direction(Control::LAYOUT_DIRECTION_RTL);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"inherited right to left measurement",
			fixture.next_speech_sequence());
	fixture.flush_layout();
	CHECK(label->get_line_count() >= 1);

	label->set_text_direction(Control::TEXT_DIRECTION_RTL);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"explicit direction also takes part in measurement",
			fixture.next_speech_sequence());
	fixture.flush_layout();
	CHECK(label->get_line_count() >= 1);
}

TEST_CASE("[SceneTree][SPX] Say bubble measurement respects custom tab stops") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(20, 165), 160, true);
	bubble->set_auto_expand_to_fit(false);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	Ref<LabelSettings> settings;
	settings.instantiate();
	settings->set_font_size(16);
	settings->set_line_spacing(0);
	settings->set_paragraph_spacing(25);
	label->set_label_settings(settings);
	PackedFloat32Array tab_stops;
	tab_stops.push_back(110);
	label->set_tab_stops(tab_stops);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"a\tb\tc\nd\ne\nf\ng\nh", fixture.next_speech_sequence());

	fixture.flush_layout();

	CHECK(label->get_max_lines_visible() == 5);
}

TEST_CASE("[SceneTree][SPX] Right bubble narrows toward its left boundary") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(30, 180), 180, true);
	bubble->set_label_text(SpxSayBubbleType::RightSay,
			"Ahhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhh!!!!",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::RightSay);

	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x < 180);
	CHECK(label->get_custom_minimum_size().x >= 1);
}

TEST_CASE("[SceneTree][SPX] Say bubble skips fitting in a viewport smaller than its inset") {
	SayBubbleFixture fixture;
	fixture.viewport->set_size(Size2i(4, 10));
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(1, 1), 160, true);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);

	fixture.flush_layout();

	const real_t expected_width = fixture.wrapped_width(label, 160);
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(expected_width));
	fixture.viewport->set_size(Size2i(10, 4));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(expected_width));
}

TEST_CASE("[SceneTree][SPX] Say bubble skips fitting with a zero label scale") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 180), 160, true);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	Control *variant = SayBubbleFixture::variant(bubble, SpxSayBubbleType::LeftSay);

	label->set_scale(Vector2(0, 1));
	variant->emit_signal(SNAME("resized"));
	fixture.flush_layout();
	const real_t expected_width = fixture.wrapped_width(label, 160);
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(expected_width));

	label->set_scale(Vector2(1, 0));
	variant->emit_signal(SNAME("resized"));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(expected_width));
}

TEST_CASE("[SceneTree][SPX] Truncated text follows a narrower horizontal boundary") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 10), 120, true);
	bubble->set_ideal_text_width(120);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);

	label->set_text_overrun_behavior(TextServer::OVERRUN_NO_TRIMMING);
	bubble->set_position(Vector2(450, 10));
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x < 120);
	CHECK(label->get_max_lines_visible() == 1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_TRIM_ELLIPSIS);
}

TEST_CASE("[SceneTree][SPX] Truncated text probes the ideal width after horizontal room returns") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(450, 10), 160, true);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();
	REQUIRE(label->get_custom_minimum_size().x < 160);
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);

	bubble->set_position(Vector2(240, 10));
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x == doctest::Approx(160));
	CHECK(label->get_max_lines_visible() >= 1);
}

TEST_CASE("[SceneTree][SPX] Truncated text keeps a cached narrower measurement while growing") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(420, 10), 160, true);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();
	const real_t narrow_width = label->get_custom_minimum_size().x;
	REQUIRE(narrow_width < 160);
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);

	bubble->set_position(Vector2(400, 10));
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x > narrow_width);
	CHECK(label->get_custom_minimum_size().x < 160);
}

TEST_CASE("[SceneTree][SPX] Truncated text restores a cached nonideal layout") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(400, 300), 160, true);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();
	const real_t available_width = label->get_custom_minimum_size().x;
	REQUIRE(available_width < 160);
	REQUIRE(label->get_max_lines_visible() == -1);

	bubble->set_position(Vector2(400, 10));
	fixture.flush_layout();
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);

	bubble->set_position(Vector2(400, 300));
	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x == doctest::Approx(available_width));
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
}

TEST_CASE("[SceneTree][SPX] An already truncated bubble reduces its visible lines") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 150), 80, true);
	bubble->set_ideal_text_width(80);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve "
			"thirteen fourteen fifteen sixteen seventeen eighteen",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	Control *variant = SayBubbleFixture::variant(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);
	const int previous_lines = label->get_max_lines_visible();
	REQUIRE(previous_lines > 1);

	variant->set_position(Vector2(0, -200));
	variant->emit_signal(SNAME("resized"));
	fixture.flush_layout();

	CHECK(label->get_max_lines_visible() < previous_lines);
	CHECK(label->get_max_lines_visible() >= 1);
}

TEST_CASE("[SceneTree][SPX] Cached layout is discarded when external text changes") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(240, 10), 80, true);
	bubble->set_ideal_text_width(80);
	bubble->set_auto_expand_to_fit(false);
	bubble->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve",
			fixture.next_speech_sequence());
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	fixture.flush_layout();
	REQUIRE(label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY);

	label->set_text(
			"changed text has thirteen fourteen fifteen sixteen seventeen words");
	bubble->set_position(Vector2(241, 10));
	fixture.flush_layout();

	CHECK(label->get_text().begins_with("changed text"));
	CHECK(label->get_max_lines_visible() >= 1);

	label->set_text("short text");
	bubble->set_position(Vector2(242, 10));
	fixture.flush_layout();
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
	CHECK(label->get_max_lines_visible() == -1);
}

TEST_CASE("[SceneTree][SPX] Think bubble returns to its natural width") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble = fixture.add_bubble(Vector2(100, 200), 1, true);
	bubble->set_ideal_text_width(160);
	bubble->set_auto_expand_to_fit(false);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftThink);

	bubble->set_label_text(SpxSayBubbleType::LeftThink, "Emmm...",
			fixture.next_speech_sequence());
	fixture.flush_layout();
	const real_t short_width = label->get_custom_minimum_size().x;
	CHECK(short_width > 1);
	CHECK(short_width < 160);

	bubble->set_label_text(SpxSayBubbleType::LeftThink,
			"This longer thought should use the full preferred width.",
			fixture.next_speech_sequence());
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(160));

	bubble->set_label_text(SpxSayBubbleType::LeftThink, "Emmm...",
			fixture.next_speech_sequence());
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(short_width));
}

TEST_CASE("[SPX] Bubble overlap order resolution preserves unrelated order") {
	using spx_say_bubble_overlap::BubbleLayout;

	struct OrderCase {
		const char *name;
		BubbleLayout bubbles[3];
		int speaker_key;
		int expected[3];
	};
	const OrderCase cases[] = {
		{
			"chain overlap",
			{
				{ 0, Rect2(0, 0, 100, 100), 0, 100 },
				{ 1, Rect2(80, 0, 100, 100), 0, 2 },
				{ 2, Rect2(160, 0, 100, 100), 0, 3 },
			},
			0,
			{ 1, 0, 2 },
		},
		{
			"speaker overlaps two disjoint bubbles",
			{
				{ 0, Rect2(0, 0, 260, 100), 0, 100 },
				{ 1, Rect2(20, 0, 80, 100), 0, 200 },
				{ 2, Rect2(180, 0, 80, 100), 0, 1 },
			},
			0,
			{ 2, 0, 1 },
		},
		{
			"same-frame speech sequences",
			{
				{ 0, Rect2(0, 0, 100, 100), 0, 4 },
				{ 1, Rect2(0, 0, 100, 100), 0, 5 },
				{ 2, Rect2(0, 0, 100, 100), 0, 3 },
			},
			1,
			{ 2, 0, 1 },
		},
		{
			"zero-area bubble",
			{
				{ 0, Rect2(0, 0, 100, 100), 0, 100 },
				{ 1, Rect2(0, 0, 0, 100), 0, 200 },
				{ 2, Rect2(0, 0, 100, 100), 0, 1 },
			},
			0,
			{ 2, 1, 0 },
		},
		{
			"different layers",
			{
				{ 0, Rect2(0, 0, 100, 100), 0, 100 },
				{ 1, Rect2(0, 0, 100, 100), 1, 1 },
				{ 2, Rect2(200, 0, 100, 100), 0, 2 },
			},
			0,
			{ 0, 1, 2 },
		},
		{
			"missing speaker",
			{
				{ 0, Rect2(0, 0, 100, 100), 0, 1 },
				{ 1, Rect2(0, 0, 100, 100), 0, 2 },
				{ 2, Rect2(0, 0, 100, 100), 0, 3 },
			},
			99,
			{ 0, 1, 2 },
		},
		{
			"zero-height speaker",
			{
				{ 0, Rect2(0, 0, 100, 0), 0, 100 },
				{ 1, Rect2(0, 0, 100, 100), 0, 1 },
				{ 2, Rect2(0, 0, 100, 100), 0, 2 },
			},
			0,
			{ 0, 1, 2 },
		},
		{
			"zero-width speaker",
			{
				{ 0, Rect2(0, 0, 0, 100), 0, 100 },
				{ 1, Rect2(0, 0, 100, 100), 0, 1 },
				{ 2, Rect2(0, 0, 100, 100), 0, 2 },
			},
			0,
			{ 0, 1, 2 },
		},
		{
			"zero-height candidate",
			{
				{ 0, Rect2(0, 0, 100, 100), 0, 100 },
				{ 1, Rect2(0, 0, 100, 0), 0, 200 },
				{ 2, Rect2(0, 0, 100, 100), 0, 1 },
			},
			0,
			{ 2, 1, 0 },
		},
	};

	for (const OrderCase &test_case : cases) {
		CAPTURE(test_case.name);
		Vector<BubbleLayout> bubbles;
		for (const BubbleLayout &bubble : test_case.bubbles) {
			bubbles.push_back(bubble);
		}
		const Vector<int> result =
			spx_say_bubble_overlap::resolve_draw_order(
					bubbles, test_case.speaker_key);
		REQUIRE(result.size() == 3);
		for (int index = 0; index < result.size(); ++index) {
			CHECK(result[index] == test_case.expected[index]);
		}
	}
}

TEST_CASE("[SceneTree][SPX] Say bubble moves only above overlapping bubbles in front") {
	SayBubbleFixture fixture;
	SpxSayBubble *first =
			fixture.add_bubble(Vector2(120, 180), 160, false);
	SpxSayBubble *blocking =
			fixture.add_bubble(Vector2(120, 180), 160, false);
	SpxSayBubble *unrelated =
			fixture.add_bubble(Vector2(400, 20), 160, false);
	const Vector2 first_position = first->get_position();

	first->set_label_text(SpxSayBubbleType::LeftSay, "new text",
			fixture.next_speech_sequence());

	fixture.flush_layout();

	CHECK(first->get_target_global_rect().intersects(
			blocking->get_target_global_rect()));
	CHECK(first->get_position() == first_position);
	CHECK(blocking->get_index() == 0);
	CHECK(first->get_index() == 1);
	CHECK(unrelated->get_index() == 2);

	blocking->set_label_text(SpxSayBubbleType::LeftSay, "blocking speaks later",
			fixture.next_speech_sequence());
	fixture.flush_layout();

	CHECK(first->get_index() == 0);
	CHECK(blocking->get_index() == 1);
	CHECK(unrelated->get_index() == 2);
}

TEST_CASE("[SceneTree][SPX] Repeating identical speech promotes the bubble") {
	SayBubbleFixture fixture;
	SpxSayBubble *first =
			fixture.add_bubble(Vector2(120, 180), 160, false);
	SpxSayBubble *blocking =
			fixture.add_bubble(Vector2(120, 180), 160, false);
	const String unchanged_text =
			"Ahhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhh!!!!";

	first->set_label_text(SpxSayBubbleType::LeftSay, unchanged_text,
			fixture.next_speech_sequence());
	fixture.flush_layout();

	CHECK(blocking->get_index() == 0);
	CHECK(first->get_index() == 1);
}

TEST_CASE("[SceneTree][SPX] Refreshing placement does not promote old speech") {
	SayBubbleFixture fixture;
	SpxSayBubble *first =
			fixture.add_bubble(Vector2(120, 180), 160, false);
	SpxSayBubble *blocking =
			fixture.add_bubble(Vector2(120, 180), 160, false);
	const String unchanged_text =
			"Ahhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhh!!!!";
	const int64_t original_sequence = first->get_speech_sequence();

	first->set_position(Vector2(121, 180));
	first->set_label_text(SpxSayBubbleType::LeftSay, unchanged_text,
			original_sequence);
	fixture.flush_layout();

	CHECK(first->get_index() == 0);
	CHECK(blocking->get_index() == 1);
}

TEST_CASE("[SceneTree][SPX] Deferred promotion preserves later speech order") {
	SayBubbleFixture fixture;
	SpxSayBubble *first =
			fixture.add_bubble(Vector2(120, 180), 160, false);
	SpxSayBubble *blocking =
			fixture.add_bubble(Vector2(120, 180), 160, false);

	first->set_label_text(SpxSayBubbleType::LeftSay, "first speaks",
			fixture.next_speech_sequence());
	blocking->set_label_text(SpxSayBubbleType::LeftSay, "blocking speaks later",
			fixture.next_speech_sequence());
	fixture.flush_layout();

	CHECK(first->get_index() == 0);
	CHECK(blocking->get_index() == 1);
}

TEST_CASE("[SceneTree][SPX] Overlap promotion uses the tightened speech width") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_uninitialized_bubble(Vector2(100, 180), 1);
	SpxSayBubble *front = fixture.add_uninitialized_bubble(Vector2(180, 180), 1);
	front->set_label_text(SpxSayBubbleType::LeftSay, "i", fixture.next_speech_sequence());
	source->set_label_text(SpxSayBubbleType::LeftSay, "i", fixture.next_speech_sequence());
	CHECK_FALSE(source->get_target_global_rect().intersects(front->get_target_global_rect()));
	CHECK(source->get_index() < front->get_index());
	source->set_label_text(SpxSayBubbleType::LeftSay, "WelcomeHome", fixture.next_speech_sequence());
	CHECK(source->get_target_global_rect().intersects(front->get_target_global_rect()));
	CHECK(source->get_index() > front->get_index());
	fixture.flush_layout();
	CHECK(source->get_index() > front->get_index());
}

TEST_CASE("[SceneTree][SPX] Overlap promotion uses synchronous target layout") {
	SayBubbleFixture fixture;
	SpxSayBubble *source =
			fixture.add_bubble(Vector2(120, 180), 160, false);
	SpxSayBubble *front =
			fixture.add_bubble(Vector2(120, 180), 160, true);

	front->set_label_text(SpxSayBubbleType::LeftSay,
			"front bubble content triggers another layout pass",
			front->get_speech_sequence());
	REQUIRE(source->get_target_global_rect().intersects(
			front->get_target_global_rect()));

	SpxSayBubbleOverlapManager manager;
	manager.request_promotion(source, 100);
	CHECK(manager.apply_requested_promotion(source));
	CHECK_FALSE(manager.is_promotion_pending());
	CHECK(source->get_index() > front->get_index());
}

TEST_CASE("[SceneTree][SPX] Unrelated content layout does not block overlap promotion") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(120, 240), 160, false);
	SpxSayBubble *blocking = fixture.add_bubble(Vector2(120, 240), 160, false);
	SpxSayBubble *unrelated = fixture.add_bubble(Vector2(350, 240), 160, false);
	fixture.flush_layout();

	const String unchanged_text = SayBubbleFixture::label(
			source, SpxSayBubbleType::LeftSay)->get_text();
	source->set_label_text(SpxSayBubbleType::LeftSay, unchanged_text,
			fixture.next_speech_sequence());
	for (int frame = 0; frame < 120 && source->get_index() < blocking->get_index(); ++frame) {
		unrelated->set_label_text(SpxSayBubbleType::LeftSay,
				frame % 2 == 0 ? "unrelated first width" : "unrelated second width is longer",
				unrelated->get_speech_sequence());
		SceneTree::get_singleton()->process(0);
	}

	CHECK(source->get_index() > blocking->get_index());
	CHECK(source->get_index() < unrelated->get_index());
}

TEST_CASE("[SceneTree][SPX] Repeated speech does not restart a pending promotion") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(120, 240), 160, false);
	SpxSayBubble *blocking = fixture.add_bubble(Vector2(120, 240), 160, false);
	SpxSayBubble *unrelated = fixture.add_bubble(Vector2(350, 240), 160, false);
	fixture.flush_layout();

	const String unchanged_text = SayBubbleFixture::label(
			source, SpxSayBubbleType::LeftSay)->get_text();
	for (int frame = 0; frame < 120 && source->get_index() < blocking->get_index(); ++frame) {
		source->set_label_text(SpxSayBubbleType::LeftSay, unchanged_text,
				fixture.next_speech_sequence());
		unrelated->set_label_text(SpxSayBubbleType::LeftSay,
				frame % 2 == 0 ? "unrelated first width" : "unrelated second width is longer",
				unrelated->get_speech_sequence());
		SceneTree::get_singleton()->process(0);
	}

	CHECK(source->get_index() > blocking->get_index());
	CHECK(source->get_index() < unrelated->get_index());
}

TEST_CASE("[SceneTree][SPX] Continuous source reflow does not block overlap promotion") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(120, 240), 160, true);
	SpxSayBubble *blocking = fixture.add_bubble(Vector2(120, 240), 160, false);
	fixture.flush_layout();

	for (int frame = 0; frame < 30 && source->get_index() < blocking->get_index(); ++frame) {
		source->set_label_text(SpxSayBubbleType::LeftSay,
				frame % 2 == 0 ? "a" : "a\nb",
				fixture.next_speech_sequence());
		SceneTree::get_singleton()->process(0);
	}

	CHECK(source->get_index() > blocking->get_index());
}

TEST_CASE("[SceneTree][SPX] Promotion follows a blocker that expands after moving") {
	SayBubbleFixture fixture;
	fixture.viewport->set_size(Size2i(320, 240));
	SpxSayBubble *source = fixture.add_bubble(Vector2(281, 130), 100, false);
	source->set_label_text(SpxSayBubbleType::RightSay, "source",
			fixture.next_speech_sequence());
	SpxSayBubble *blocking = fixture.add_bubble(Vector2(140, 130), 160, true);
	blocking->set_max_auto_expand_width(260);
	blocking->set_label_text(SpxSayBubbleType::LeftSay,
			"one two three four five six seven eight nine ten eleven twelve "
			"thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty",
			blocking->get_speech_sequence());
	fixture.flush_layout();

	blocking->set_position(Vector2(20, 130));
	Control *source_variant = SayBubbleFixture::variant(
			source, SpxSayBubbleType::RightSay);
	Control *blocking_variant = SayBubbleFixture::variant(
			blocking, SpxSayBubbleType::LeftSay);
	const Rect2 old_blocking_rect = blocking_variant->get_global_rect();
	const real_t source_shift = old_blocking_rect.get_end().x + 1.0 -
			source_variant->get_global_rect().position.x;
	source->set_position(source->get_position() + Vector2(source_shift, 0));
	REQUIRE_FALSE(source_variant->get_global_rect().intersects(old_blocking_rect));
	source->set_label_text(SpxSayBubbleType::RightSay, "source",
			fixture.next_speech_sequence());

	for (int frame = 0; frame < 30 && source->get_index() < blocking->get_index(); ++frame) {
		SceneTree::get_singleton()->process(0);
	}

	const Rect2 expanded_blocking_rect = blocking_variant->get_global_rect();
	REQUIRE(expanded_blocking_rect.size.x > old_blocking_rect.size.x + 1.0);
	REQUIRE(source_variant->get_global_rect().intersects(expanded_blocking_rect));
	CHECK(source->get_index() > blocking->get_index());
}

TEST_CASE("[SceneTree][SPX] Overlap component preserves every speech order constraint") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(100, 180), 260, false);
	SpxSayBubble *newer = fixture.add_bubble(Vector2(80, 180), 80, false);
	SpxSayBubble *older = fixture.add_bubble(Vector2(300, 180), 80, false);
	newer->set_label_text(SpxSayBubbleType::LeftSay,
			SayBubbleFixture::label(newer, SpxSayBubbleType::LeftSay)->get_text(), 200);
	fixture.flush_layout();

	const Rect2 source_rect = SayBubbleFixture::variant(
			source, SpxSayBubbleType::LeftSay)->get_global_rect();
	const Rect2 newer_rect = SayBubbleFixture::variant(
			newer, SpxSayBubbleType::LeftSay)->get_global_rect();
	const Rect2 older_rect = SayBubbleFixture::variant(
			older, SpxSayBubbleType::LeftSay)->get_global_rect();
	REQUIRE(source_rect.intersects(newer_rect));
	REQUIRE(source_rect.intersects(older_rect));
	REQUIRE_FALSE(newer_rect.intersects(older_rect));

	SpxSayBubbleOverlapManager manager;
	manager.request_promotion(source, 100);
	CHECK(manager.apply_requested_promotion(source));

	CHECK(older->get_index() == 0);
	CHECK(source->get_index() == 1);
	CHECK(newer->get_index() == 2);
}

TEST_CASE("[SceneTree][SPX] Promotion preserves the order of nonoverlapping bubbles") {
	SayBubbleFixture fixture;
	SpxSayBubble *speaker = fixture.add_bubble(Vector2(20, 180), 100, false);
	SpxSayBubble *middle = fixture.add_bubble(Vector2(100, 180), 100, false);
	SpxSayBubble *front = fixture.add_bubble(Vector2(180, 180), 100, false);
	fixture.flush_layout();

	const Rect2 speaker_rect = SayBubbleFixture::variant(
			speaker, SpxSayBubbleType::LeftSay)->get_global_rect();
	const Rect2 middle_rect = SayBubbleFixture::variant(
			middle, SpxSayBubbleType::LeftSay)->get_global_rect();
	const Rect2 front_rect = SayBubbleFixture::variant(
			front, SpxSayBubbleType::LeftSay)->get_global_rect();
	REQUIRE(speaker_rect.intersects(middle_rect));
	REQUIRE(middle_rect.intersects(front_rect));
	REQUIRE_FALSE(speaker_rect.intersects(front_rect));

	SpxSayBubbleOverlapManager manager;
	manager.request_promotion(speaker, 100);
	CHECK(manager.apply_requested_promotion(speaker));

	CHECK(middle->get_index() == 0);
	CHECK(speaker->get_index() == 1);
	CHECK(front->get_index() == 2);
}

TEST_CASE("[SceneTree][SPX] Promotion follows a bubble that synchronously grows into overlap") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(150, 240), 160, false);
	SpxSayBubble *front = fixture.add_bubble(Vector2(20, 240), 20, false);
	Label *front_label = SayBubbleFixture::label(front, SpxSayBubbleType::LeftSay);
	front_label->set_autowrap_mode(TextServer::AUTOWRAP_OFF);
	front_label->set_custom_minimum_size(Size2(1, 20));
	front->set_label_text(SpxSayBubbleType::LeftSay, "short",
			front->get_speech_sequence());
	fixture.flush_layout();
	REQUIRE_FALSE(SayBubbleFixture::variant(source, SpxSayBubbleType::LeftSay)
			->get_global_rect().intersects(
					SayBubbleFixture::variant(front, SpxSayBubbleType::LeftSay)
							->get_global_rect()));

	const String source_text = SayBubbleFixture::label(
			source, SpxSayBubbleType::LeftSay)->get_text();
	source->set_label_text(SpxSayBubbleType::LeftSay, source_text, 100);
	front->set_label_text(SpxSayBubbleType::LeftSay,
			"this bubble becomes wide enough to cover the source bubble",
			front->get_speech_sequence());

	const Rect2 source_rect = SayBubbleFixture::variant(
			source, SpxSayBubbleType::LeftSay)->get_global_rect();
	const Rect2 front_rect = SayBubbleFixture::variant(
			front, SpxSayBubbleType::LeftSay)->get_global_rect();
	REQUIRE(source_rect.intersects(front_rect));
	CHECK(source->get_index() > front->get_index());
}

TEST_CASE("[SceneTree][SPX] Moving blocker does not indefinitely delay overlap promotion") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(120, 240), 160, false);
	SpxSayBubble *blocking = fixture.add_bubble(Vector2(120, 240), 160, false);
	fixture.flush_layout();

	const String unchanged_text = SayBubbleFixture::label(
			source, SpxSayBubbleType::LeftSay)->get_text();
	source->set_label_text(SpxSayBubbleType::LeftSay, unchanged_text,
			fixture.next_speech_sequence());
	for (int frame = 0; frame < 120 && source->get_index() < blocking->get_index(); ++frame) {
		blocking->set_position(Vector2(120 + frame % 2, 240));
		SceneTree::get_singleton()->process(0);
	}

	CHECK(source->get_index() > blocking->get_index());
}

TEST_CASE("[SceneTree][SPX] Hidden content does not block overlap promotion") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(120, 240), 160, false);
	SpxSayBubble *front = fixture.add_bubble(Vector2(120, 240), 160, false);
	fixture.flush_layout();

	front->set_label_text(SpxSayBubbleType::LeftSay,
			"content without a visible variant",
			front->get_speech_sequence());
	for (int type = 0; type < 4; ++type) {
		SayBubbleFixture::variant(front, static_cast<SpxSayBubbleType>(type))->hide();
	}

	SpxSayBubbleOverlapManager manager;
	manager.request_promotion(source, 100);
	CHECK_FALSE(manager.apply_requested_promotion(source));
	CHECK_FALSE(manager.is_promotion_pending());
}

TEST_CASE("[SceneTree][SPX] Overlap promotion rejects hidden and empty bubbles") {
	SpxSayBubbleOverlapManager detached_manager;
	SpxSayBubble detached;
	ERR_PRINT_OFF;
	detached_manager.request_promotion(nullptr, 0);
	ERR_PRINT_ON;
	detached_manager.request_promotion(&detached, 1);
	CHECK_FALSE(detached_manager.is_promotion_pending());
	CHECK_FALSE(detached_manager.apply_requested_promotion(&detached));
	CHECK_FALSE(detached_manager.reconcile_layout(&detached));

	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(120, 180), 160, false);
	fixture.add_bubble(Vector2(120, 180), 160, false);

	SpxSayBubbleOverlapManager null_manager;
	null_manager.request_promotion(source, 10);
	ERR_PRINT_OFF;
	CHECK_FALSE(null_manager.apply_requested_promotion(nullptr));
	CHECK_FALSE(null_manager.reconcile_layout(nullptr));
	ERR_PRINT_ON;

	SpxSayBubbleOverlapManager hidden_manager;
	hidden_manager.request_promotion(source, 10);
	CHECK(hidden_manager.apply_requested_promotion(source));
	hidden_manager.request_promotion(source, 10);
	CHECK_FALSE(hidden_manager.apply_requested_promotion(source));
	fixture.viewport->move_child(source, 0);
	hidden_manager.request_promotion(source, 10);
	source->hide();
	CHECK_FALSE(hidden_manager.apply_requested_promotion(source));
	source->show();

	fixture.viewport->move_child(source, 0);
	for (int type = 0; type < 4; ++type) {
		SayBubbleFixture::variant(source, static_cast<SpxSayBubbleType>(type))->hide();
	}
	SpxSayBubbleOverlapManager empty_manager;
	empty_manager.request_promotion(source, 11);
	CHECK_FALSE(empty_manager.apply_requested_promotion(source));
	CHECK_FALSE(empty_manager.apply_requested_promotion(source));
}

TEST_CASE("[SceneTree][SPX] Overlap promotion ignores nonblocking siblings") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = fixture.add_bubble(Vector2(120, 180), 160, false);

	Control *non_bubble = memnew(Control);
	fixture.viewport->add_child(non_bubble);
	SpxSayBubble *hidden = fixture.add_bubble(Vector2(120, 180), 160, false);
	hidden->hide();
	SpxSayBubble *different_layer = fixture.add_bubble(Vector2(120, 180), 160, false);
	different_layer->set_z_index(1);
	SpxSayBubble *empty = memnew(SpxSayBubble);
	fixture.viewport->add_child(empty);
	SpxSayBubble *blocking = fixture.add_bubble(Vector2(120, 180), 160, false);
	fixture.flush_layout();

	SpxSayBubbleOverlapManager manager;
	manager.request_promotion(source, 100);
	CHECK(manager.apply_requested_promotion(source));
	CHECK(source->get_index() > blocking->get_index());
}

TEST_CASE("[SceneTree][SPX] Overlap promotion ignores a zero-size active variant") {
	SayBubbleFixture fixture;
	SpxSayBubble *source = memnew(SpxSayBubble);
	source->add_child(memnew(Node));
	Control *zero_size_variant = memnew(Control);
	zero_size_variant->set_size(Size2(20, 0));
	source->add_child(zero_size_variant);
	fixture.viewport->add_child(source);
	SpxSayBubble *front = memnew(SpxSayBubble);
	Control *front_variant = memnew(Control);
	front_variant->set_size(Size2(20, 20));
	front->add_child(front_variant);
	fixture.viewport->add_child(front);

	SpxSayBubbleOverlapManager manager;
	manager.request_promotion(source, 1);
	CHECK_FALSE(manager.apply_requested_promotion(source));
	CHECK_FALSE(manager.apply_requested_promotion(source));

	zero_size_variant->set_size(Size2(0, 20));
	manager.request_promotion(source, 2);
	CHECK_FALSE(manager.apply_requested_promotion(source));
	CHECK_FALSE(manager.apply_requested_promotion(source));

	zero_size_variant->set_size(Size2(20, 20));
	manager.request_promotion(source, 3);
	CHECK_FALSE(manager.apply_requested_promotion(source));
	fixture.viewport->remove_child(source);
	CHECK_FALSE(manager.apply_requested_promotion(source));
	fixture.viewport->add_child(source);
}

} // namespace TestSpxSayBubble

#endif // TEST_SPX_SAY_BUBBLE_H
