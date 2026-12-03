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

#ifndef TEST_SPX_SAY_BUBBLE_H
#define TEST_SPX_SAY_BUBBLE_H

#include "../spx_say_bubble.h"
#include "scene/gui/box_container.h"
#include "scene/gui/label.h"
#include "scene/gui/margin_container.h"
#include "scene/gui/panel_container.h"
#include "scene/main/scene_tree.h"
#include "scene/main/viewport.h"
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

	SpxSayBubble *add_bubble(const Vector2 &p_position, real_t p_text_width,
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

	void flush_layout() {
		for (int i = 0; i < 12; ++i) {
			SceneTree::get_singleton()->process(0);
		}
	}
};

TEST_CASE("[SceneTree][SPX] Say bubble uses a boolean text fitting policy") {
	SpxSayBubble bubble;
	CHECK(bubble.is_fit_text_to_viewport());
	CHECK(bubble.is_auto_expand_to_fit());
	CHECK(bubble.get_max_auto_expand_width() == 0);
	CHECK(bubble.get_ideal_text_width() == 160);
	bubble.set_fit_text_to_viewport(false);
	bubble.set_auto_expand_to_fit(false);
	bubble.set_max_auto_expand_width(240);
	bubble.set_ideal_text_width(200);
	CHECK_FALSE(bubble.is_fit_text_to_viewport());
	CHECK_FALSE(bubble.is_auto_expand_to_fit());
	CHECK(bubble.get_max_auto_expand_width() == 240);
	CHECK(bubble.get_ideal_text_width() == 200);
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
			fixture.add_bubble(Vector2(300, 180), 180, true);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);
	const real_t original_width = label->get_custom_minimum_size().x;

	fixture.flush_layout();

	CHECK(label->get_custom_minimum_size().x < original_width);
	CHECK(label->get_custom_minimum_size().x >= 1);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
}

TEST_CASE("[SceneTree][SPX] Say bubble keeps one line when top space is insufficient") {
	SayBubbleFixture fixture;
	SpxSayBubble *bubble =
			fixture.add_bubble(Vector2(240, 10), 160, true);
	Label *label = SayBubbleFixture::label(bubble, SpxSayBubbleType::LeftSay);

	fixture.flush_layout();

	CHECK(label->get_max_lines_visible() == 1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_TRIM_ELLIPSIS);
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

	// Once the ideal width has enough vertical room again, the temporary
	// expansion is discarded and the preferred layout is restored.
	bubble->set_position(Vector2(60, 300));
	fixture.flush_layout();
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(60));
	CHECK(label->get_max_lines_visible() == -1);
	CHECK(label->get_text_overrun_behavior() == TextServer::OVERRUN_NO_TRIMMING);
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

} // namespace TestSpxSayBubble

#endif // TEST_SPX_SAY_BUBBLE_H
