/**************************************************************************/
/*  test_spx_input_proxy.h                                                */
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

#ifndef TEST_SPX_INPUT_PROXY_H
#define TEST_SPX_INPUT_PROXY_H

#include "../spx_ask_button.h"
#include "../spx_engine.h"
#include "../spx_input_mgr.h"
#include "../spx_list_item.h"
#include "core/templates/vector.h"
#include "scene/gui/line_edit.h"
#include "scene/gui/slider.h"
#include "scene/gui/text_edit.h"
#include "scene/main/scene_tree.h"
#include "scene/main/window.h"
#include "tests/test_macros.h"

namespace TestSpxInputProxy {

static int mouse_presses[10];
static int mouse_releases[10];
static Vector<GdInt> key_presses;
static Vector<GdInt> key_releases;

struct InputFixture {
	Window *window = nullptr;
	Node *root = nullptr;
	SpxInputMgr *input = nullptr;

	InputFixture() {
		for (int i = 0; i < 10; i++) {
			mouse_presses[i] = 0;
			mouse_releases[i] = 0;
		}
		key_presses.clear();
		key_releases.clear();
		SpxCallbackInfo callbacks = {};
		callbacks.func_on_mouse_pressed = [](GdInt p_button) { mouse_presses[p_button]++; };
		callbacks.func_on_mouse_released = [](GdInt p_button) { mouse_releases[p_button]++; };
		callbacks.func_on_key_pressed = [](GdInt p_key) { key_presses.push_back(p_key); };
		callbacks.func_on_key_released = [](GdInt p_key) { key_releases.push_back(p_key); };
		SpxEngine::register_callbacks(&callbacks);
		SpxEngine *engine = SpxEngine::get_singleton();
		SceneTree *tree = SceneTree::get_singleton();
		window = tree->get_root();
		root = memnew(Node);
		window->add_child(root);
		engine->set_root_node(tree, root);
		input = engine->get_input();
		input->on_start();
	}

	~InputFixture() {
		if (root) {
			input->on_destroy();
			SpxEngine::shutdown();
			memdelete(root);
		}
		key_presses.clear();
		key_releases.clear();
	}
};

static void push_mouse_button(
		Window *p_window,
		MouseButton p_button,
		bool p_pressed,
		BitField<MouseButtonMask> p_button_mask,
		const Vector2 &p_position) {
	Ref<InputEventMouseButton> event;
	event.instantiate();
	event->set_button_index(p_button);
	event->set_pressed(p_pressed);
	event->set_button_mask(p_button_mask);
	event->set_position(p_position);
	event->set_global_position(p_position);
	p_window->push_input(event, true);
}

TEST_CASE("[SceneTree][SPX] Ask keeps focus only for clicks on its LineEdit and routes Enter by focus") {
	InputFixture fixture;
	LineEdit *edit = memnew(LineEdit);
	edit->set_size(Vector2(200, 40));
	fixture.root->add_child(edit);
	SpxAskButton *button = memnew(SpxAskButton);
	button->set_position(Vector2(160, 0));
	button->set_size(Vector2(40, 40));
	edit->add_child(button);
	button->connect(SNAME("pressed"), callable_mp(edit, &LineEdit::clear));
	Control *panel = memnew(Control);
	panel->set_mouse_filter(Control::MOUSE_FILTER_PASS);
	panel->set_position(Vector2(0, 50));
	panel->set_size(Vector2(200, 40));
	fixture.root->add_child(panel);

	auto click = [&](Vector2 p_pos) {
		push_mouse_button(fixture.window, MouseButton::LEFT, true, MouseButtonMask::LEFT, p_pos);
		push_mouse_button(fixture.window, MouseButton::LEFT, false, MouseButtonMask::NONE, p_pos);
	};
	auto press_key = [&](Key p_key, char32_t p_unicode = 0) {
		Ref<InputEventKey> key;
		key.instantiate();
		key->set_keycode(p_key);
		key->set_unicode(p_unicode);
		key->set_pressed(true);
		fixture.window->push_input(key, true);
		key->set_pressed(false);
		fixture.window->push_input(key, true);
	};

	CHECK(edit->has_focus());
	edit->set_text("answer");
	Array once;
	once.push_back(Array());

	SUBCASE("Text and caret clicks preserve focus") {
		SIGNAL_WATCH(edit, "focus_exited");
		click(Vector2(24, 20)); // Inside the text.
		CHECK(edit->has_focus());
		edit->set_caret_column(0);
		click(Vector2(edit->get_theme_stylebox("normal")->get_margin(SIDE_LEFT), 20));
		CHECK(edit->has_focus());
		CHECK_EQ(edit->get_caret_column(), 0);
		SIGNAL_CHECK_FALSE("focus_exited");
		SIGNAL_UNWATCH(edit, "focus_exited");
	}

	SUBCASE("Right clicks outside the input preserve focus") {
		push_mouse_button(fixture.window, MouseButton::RIGHT, true, MouseButtonMask::RIGHT, Vector2(300, 120));
		CHECK(edit->has_focus());
		push_mouse_button(fixture.window, MouseButton::RIGHT, false, MouseButtonMask::NONE, Vector2(300, 120));
		CHECK(edit->has_focus());
	}

	SUBCASE("Late clicks after focus loss or reparenting leave the current editor alone") {
		auto *other = memnew(LineEdit);
		other->set_position(Vector2(220, 0));
		fixture.root->add_child(other);
		other->grab_focus();
		// Focus loss normally disables input. Simulate a press already in dispatch.
		button->set_process_input(true);
		click(Vector2(300, 120));
		CHECK(other->has_focus());

		button->reparent(panel, false);
		click(Vector2(300, 120));
		CHECK(other->has_focus());
	}

	SUBCASE("Panel and stage clicks release focus and route Enter") {
		// Cover both a passing panel and a GUI control that consumes the press.
		for (Control::MouseFilter filter : { Control::MOUSE_FILTER_PASS, Control::MOUSE_FILTER_STOP }) {
			panel->set_mouse_filter(filter);
			edit->grab_focus();
			click(Vector2(10, 60));
			CHECK_FALSE(edit->has_focus());
			CHECK_FALSE(button->is_processing_input());
		}

		edit->grab_focus();
		click(Vector2(300, 120));
		CHECK_FALSE(edit->has_focus());
		press_key(Key::X, U'x');
		press_key(Key::ENTER);
		CHECK_EQ(edit->get_text(), "answer");
		CHECK_EQ(key_presses.size(), 2);

		edit->grab_focus();
		press_key(Key::ENTER);
		CHECK(edit->get_text().is_empty());
		CHECK_EQ(key_presses.size(), 2);
	}

	const Vector2 confirm(180, 10);

	SUBCASE("Confirm submits once on release") {
		SIGNAL_WATCH(button, "pressed");
		push_mouse_button(fixture.window, MouseButton::LEFT, true, MouseButtonMask::LEFT, confirm);
		CHECK_FALSE(edit->has_focus());
		SIGNAL_CHECK_FALSE("pressed");
		push_mouse_button(fixture.window, MouseButton::LEFT, false, MouseButtonMask::NONE, confirm);
		SIGNAL_CHECK("pressed", once);
		CHECK(edit->get_text().is_empty());

		SIGNAL_UNWATCH(button, "pressed");
	}

	SUBCASE("Dragging off confirm cancels submission") {
		SIGNAL_WATCH(button, "pressed");
		push_mouse_button(fixture.window, MouseButton::LEFT, true, MouseButtonMask::LEFT, confirm);
		Ref<InputEventMouseMotion> motion;
		motion.instantiate();
		motion->set_button_mask(MouseButtonMask::LEFT);
		motion->set_position(Vector2(120, 10));
		motion->set_global_position(motion->get_position());
		fixture.window->push_input(motion, true);
		push_mouse_button(fixture.window, MouseButton::LEFT, false, MouseButtonMask::NONE, motion->get_position());
		SIGNAL_CHECK_FALSE("pressed");
		SIGNAL_UNWATCH(button, "pressed");
	}

	SUBCASE("List Monitor editor and delete button receive clicks") {
		auto *row = memnew(SpxListItem);
		row->set_position(Vector2(0, 100));
		row->set_size(Vector2(200, SpxListItem::ROW_HEIGHT));
		fixture.root->add_child(row);
		row->bind_item(3, "draft");
		row->set_selected(true);
		row->begin_edit();
		auto *editor = Object::cast_to<LineEdit>(fixture.window->gui_get_focus_owner());
		REQUIRE(editor != nullptr);
		REQUIRE(row->is_ancestor_of(editor));
		edit->grab_focus();
		click(editor->get_global_rect().get_center());
		CHECK_FALSE(edit->has_focus());
		CHECK(editor->has_focus());

		edit->grab_focus();
		SIGNAL_WATCH(row, "delete_requested");
		auto *remove = Object::cast_to<Button>(row->get_child(1)->get_child(1));
		REQUIRE(remove != nullptr);
		click(remove->get_global_rect().get_center());
		CHECK_FALSE(edit->has_focus());
		Array args;
		args.push_back(3);
		Array deletion;
		deletion.push_back(args);
		SIGNAL_CHECK("delete_requested", deletion);
		SIGNAL_UNWATCH(row, "delete_requested");
	}

	SUBCASE("Other buttons receive clicks") {
		auto *other = memnew(Button);
		other->set_position(Vector2(220, 0));
		other->set_size(Vector2(60, 40));
		fixture.root->add_child(other);
		SIGNAL_WATCH(other, "pressed");
		click(other->get_global_rect().get_center());
		CHECK_FALSE(edit->has_focus());
		SIGNAL_CHECK("pressed", once);
		SIGNAL_UNWATCH(other, "pressed");
	}
}

TEST_CASE("[SceneTree][SPX] Input proxy defers mouse presses and pairs forwarded releases") {
	REQUIRE_FALSE(SpxEngine::is_initialized());
	InputFixture fixture;
	Window *window = fixture.window;
	Node *root = fixture.root;
	Control *monitor = memnew(Control);
	monitor->set_mouse_filter(Control::MOUSE_FILTER_IGNORE);
	root->add_child(monitor);
	HSlider *slider = memnew(HSlider);
	slider->set_size(Size2(50, 50));
	monitor->add_child(slider);
	Control *decoration = memnew(Control);
	decoration->set_position(Vector2(75, 75));
	decoration->set_size(Size2(50, 50));
	decoration->set_mouse_filter(Control::MOUSE_FILTER_IGNORE);
	root->add_child(decoration);
	Control *display_monitor = memnew(Control);
	display_monitor->set_position(Vector2(150, 0));
	display_monitor->set_size(Size2(50, 50));
	display_monitor->set_mouse_filter(Control::MOUSE_FILTER_STOP);
	root->add_child(display_monitor);
	Control *display_content = memnew(Control);
	display_content->set_size(Size2(50, 50));
	display_content->set_mouse_filter(Control::MOUSE_FILTER_IGNORE);
	display_monitor->add_child(display_content);
	CHECK_EQ(window->gui_find_control(Vector2(10, 10)), slider);
	CHECK_FALSE(window->gui_find_control(Vector2(100, 100)));
	CHECK_EQ(window->gui_find_control(Vector2(175, 25)), display_monitor);

	// Readout contents ignore mouse input, but their panel still blocks stage clicks.
	push_mouse_button(window, MouseButton::LEFT, true, MouseButtonMask::LEFT, Vector2(175, 25));
	push_mouse_button(window, MouseButton::LEFT, false, MouseButtonMask::NONE, Vector2(175, 25));
	CHECK_EQ(mouse_presses[(int)MouseButton::LEFT], 0);
	CHECK_EQ(mouse_releases[(int)MouseButton::LEFT], 0);

	push_mouse_button(window, MouseButton::LEFT, true, MouseButtonMask::LEFT, Vector2(10, 10));
	push_mouse_button(window, MouseButton::LEFT, false, MouseButtonMask::NONE, Vector2(10, 10));
	CHECK_EQ(mouse_presses[(int)MouseButton::LEFT], 0);
	CHECK_EQ(mouse_releases[(int)MouseButton::LEFT], 0);

	push_mouse_button(window, MouseButton::LEFT, true, MouseButtonMask::LEFT, Vector2(100, 100));
	CHECK_EQ(mouse_presses[(int)MouseButton::LEFT], 1);

	// A second button gives the slider mouse focus, so it consumes the first
	// button's release even though that press started on the stage.
	push_mouse_button(window, MouseButton::RIGHT, true, (int)MouseButtonMask::LEFT | (int)MouseButtonMask::RIGHT, Vector2(10, 10));
	push_mouse_button(window, MouseButton::LEFT, false, MouseButtonMask::RIGHT, Vector2(10, 10));
	push_mouse_button(window, MouseButton::RIGHT, false, MouseButtonMask::NONE, Vector2(10, 10));
	CHECK_EQ(mouse_presses[(int)MouseButton::RIGHT], 0);
	CHECK_EQ(mouse_releases[(int)MouseButton::LEFT], 1);
	CHECK_EQ(mouse_releases[(int)MouseButton::RIGHT], 0);
}

TEST_CASE("[SceneTree][SPX] Input proxy normalizes key codes in priority order") {
	REQUIRE_FALSE(SpxEngine::is_initialized());
	InputFixture fixture;
	Window *window = fixture.window;
	const struct KeyCase {
		const char *name;
		char32_t unicode;
		Key label;
		Key logical;
		Key physical;
		Key expected;
	} key_cases[] = {
		{ "unicode", U'!', Key::B, Key::A, Key::C, Key::EXCLAM },
		{ "label", 0, Key::B, Key::A, Key::C, Key::B },
		{ "logical", 0, Key::NONE, Key::A, Key::C, Key::A },
		{ "physical", 0, Key::NONE, Key::NONE, Key::C, Key::C },
	};
	for (const KeyCase &test_case : key_cases) {
		INFO(test_case.name);
		key_presses.clear();
		key_releases.clear();
		Ref<InputEventKey> key;
		key.instantiate();
		key->set_unicode(test_case.unicode);
		key->set_key_label(test_case.label);
		key->set_keycode(test_case.logical);
		key->set_physical_keycode(test_case.physical);
		key->set_pressed(true);
		window->push_input(key, true);
		REQUIRE_EQ(key_presses.size(), 1);
		CHECK_EQ(key_presses[0], (GdInt)test_case.expected);
		CHECK(fixture.input->get_key(key_presses[0]));
		CHECK(key_releases.is_empty());

		key->set_pressed(false);
		window->push_input(key, true);
		CHECK_EQ(key_presses.size(), 1);
		REQUIRE_EQ(key_releases.size(), 1);
		CHECK_EQ(key_releases[0], (GdInt)test_case.expected);
		CHECK_FALSE(fixture.input->get_key(key_releases[0]));
	}
}

TEST_CASE("[SceneTree][SPX] Input proxy pairs keys without a viewport and filters focused TextEdit presses") {
	struct TestProxy : SpxInputProxy {
		using SpxInputProxy::input;
		using SpxInputProxy::unhandled_input;
	};
	InputFixture fixture;
	TestProxy *proxy = memnew(TestProxy);
	Ref<InputEventKey> shift;
	shift.instantiate();
	shift->set_keycode(Key::SHIFT);
	shift->set_pressed(true);
	proxy->unhandled_input(shift);
	CHECK(proxy->is_game_key_pressed(int(Key::SHIFT)));
	CHECK_EQ(key_presses.size(), 1);
	shift->set_pressed(false);
	proxy->input(shift);
	CHECK_FALSE(proxy->has_game_keys());
	CHECK_EQ(key_releases.size(), 1);

	fixture.root->add_child(proxy);
	TextEdit *edit = memnew(TextEdit);
	fixture.root->add_child(edit);
	edit->grab_focus();
	CHECK(edit->has_focus());
	// Exercise the fallback even if the GUI consumes Shift on this platform.
	shift->set_pressed(true);
	proxy->unhandled_input(shift);
	CHECK_FALSE(proxy->has_game_keys());
	shift->set_pressed(false);
	proxy->input(shift);
	CHECK_EQ(key_presses.size(), 1);
	CHECK_EQ(key_releases.size(), 1);
	memdelete(proxy);
}

TEST_CASE("[SceneTree][SPX] Input proxy filters GUI presses and pairs releases across focus changes") {
	InputFixture fixture;
	LineEdit *edit = memnew(LineEdit);
	fixture.root->add_child(edit);
	Ref<InputEventKey> shift;
	shift.instantiate();
	shift->set_keycode(Key::SHIFT);
	shift->set_physical_keycode(Key::SHIFT);
	shift->set_pressed(true);
	edit->grab_focus();
	fixture.window->push_input(shift, true);
	CHECK(key_presses.is_empty());
	shift->set_pressed(false);
	fixture.window->push_input(shift, true);
	CHECK(key_releases.is_empty());

	Ref<InputEventKey> key;
	key.instantiate();
	key->set_keycode(Key::A);
	key->set_unicode(U'a');
	key->set_pressed(true);
	fixture.window->push_input(key, true);
	CHECK_EQ(edit->get_text(), "a");
	CHECK_FALSE(fixture.input->get_key(-1));
	CHECK_FALSE(fixture.input->get_key(int(Key::A)));
	edit->release_focus();
	key->set_echo(true);
	fixture.window->push_input(key, true);
	key->set_echo(false);
	key->set_pressed(false);
	fixture.window->push_input(key, true);
	CHECK(key_presses.is_empty());
	CHECK(key_releases.is_empty());

	key->set_pressed(true);
	fixture.window->push_input(key, true);
	key->set_echo(true);
	fixture.window->push_input(key, true);
	CHECK_EQ(key_presses.size(), 2);
	CHECK(fixture.input->get_key(-1));
	CHECK(fixture.input->get_key(int(Key::A)));
	edit->grab_focus();
	key->set_echo(false);
	key->set_pressed(false);
	fixture.window->push_input(key, true);
	CHECK_EQ(key_releases.size(), 1);
	CHECK_FALSE(fixture.input->get_key(-1));
}

TEST_CASE("[SceneTree][SPX] Input proxy preserves shifted symbols and shared modifier codes") {
	InputFixture fixture;
	Ref<InputEventKey> key;
	key.instantiate();
	key->set_physical_keycode(Key::KEY_1);
	key->set_keycode(Key::KEY_1);
	key->set_shift_pressed(true);
	key->set_unicode(U'!');
	key->set_pressed(true);
	fixture.window->push_input(key, true);
	CHECK_FALSE(fixture.input->get_key(int(Key::KEY_1)));
	CHECK(fixture.input->get_key(int(Key::EXCLAM)));
	key->set_pressed(false);
	key->set_shift_pressed(false);
	key->set_unicode(0);
	fixture.window->push_input(key, true);
	REQUIRE_EQ(key_releases.size(), 1);
	CHECK_EQ(key_releases[0], int(Key::EXCLAM));
	CHECK_FALSE(fixture.input->get_key(-1));

	key->set_physical_keycode(Key::SHIFT);
	key->set_keycode(Key::SHIFT);
	key->set_pressed(true);
	key->set_location(KeyLocation::LEFT);
	fixture.window->push_input(key, true);
	key->set_location(KeyLocation::RIGHT);
	fixture.window->push_input(key, true);
	key->set_pressed(false);
	fixture.window->push_input(key, true);
	CHECK(fixture.input->get_key(int(Key::SHIFT)));
	CHECK_EQ(key_releases.size(), 1);
	key->set_location(KeyLocation::LEFT);
	fixture.window->push_input(key, true);
	CHECK_EQ(key_releases.size(), 2);
	CHECK_FALSE(fixture.input->get_key(-1));
}

TEST_CASE("[SceneTree][SPX] Input proxy does not latch text-only IME input") {
	InputFixture fixture;
	Ref<InputEventKey> key;
	key.instantiate();
	key->set_pressed(true);
	key->set_unicode(U'中');
	fixture.window->push_input(key, true);
	REQUIRE_EQ(key_presses.size(), 1);
	REQUIRE_EQ(key_releases.size(), 1);
	CHECK_EQ(key_presses[0], key_releases[0]);
	CHECK_FALSE(fixture.input->get_key(-1));
}

TEST_CASE("[SceneTree][SPX] Input proxy releases keys on focus loss and reset") {
	InputFixture fixture;
	Ref<InputEventKey> key;
	key.instantiate();
	key->set_pressed(true);
	key->set_keycode(Key::A);
	fixture.window->push_input(key, true);
	SUBCASE("Window loses focus") {
		fixture.root->propagate_notification(Node::NOTIFICATION_WM_WINDOW_FOCUS_OUT);
	}
	SUBCASE("Application loses focus") {
		fixture.root->propagate_notification(Node::NOTIFICATION_APPLICATION_FOCUS_OUT);
	}
	CHECK_FALSE(fixture.input->get_key(-1));
	CHECK_EQ(key_releases.size(), 1);
	fixture.window->push_input(key, true);
	fixture.input->on_reset(0);
	CHECK_FALSE(fixture.input->get_key(-1));
	CHECK_EQ(key_releases.size(), 2);
	fixture.input->on_start();
	CHECK_FALSE(fixture.input->get_key(-1));
}

TEST_CASE("[SceneTree][SPX] Input proxy with a held key stays silent after engine shutdown") {
	InputFixture fixture;
	Ref<InputEventKey> key;
	key.instantiate();
	key->set_pressed(true);
	key->set_keycode(Key::A);
	fixture.window->push_input(key, true);
	REQUIRE(fixture.input->get_key(-1));
	fixture.input->on_destroy();
	CHECK_FALSE(fixture.input->get_key(-1));
	CHECK(key_releases.is_empty());
	SpxEngine::shutdown();
	const ObjectID proxy_id = fixture.root->get_node(NodePath("input_proxy"))->get_instance_id();
	SUBCASE("Window loses focus after shutdown") {
		fixture.root->propagate_notification(Node::NOTIFICATION_WM_WINDOW_FOCUS_OUT);
		fixture.window->push_input(key, true);
	}
	SUBCASE("Parent exits with a held key") {}
	memdelete(fixture.root);
	fixture.root = nullptr;
	CHECK_EQ(key_presses.size(), 1);
	CHECK(key_releases.is_empty());
	CHECK(ObjectDB::get_instance(proxy_id) == nullptr);
}

TEST_CASE("[SceneTree][SPX] Input proxy reuses its node across reset and releases it on destroy") {
	REQUIRE_FALSE(SpxEngine::is_initialized());
	InputFixture fixture;
	Window *window = fixture.window;
	Node *root = fixture.root;
	SpxInputMgr *input = fixture.input;
	Node *old_proxy = root->get_node_or_null(NodePath("input_proxy"));
	REQUIRE(old_proxy != nullptr);
	push_mouse_button(window, MouseButton::LEFT, true, MouseButtonMask::LEFT, Vector2(100, 100));
	CHECK_EQ(mouse_presses[(int)MouseButton::LEFT], 1);

	// Do not advance a frame: reset must stop input immediately without freeing the node.
	input->on_reset(0);
	CHECK_FALSE(old_proxy->is_queued_for_deletion());
	CHECK_FALSE(old_proxy->is_inside_tree());
	push_mouse_button(window, MouseButton::RIGHT, true, (int)MouseButtonMask::LEFT | (int)MouseButtonMask::RIGHT, Vector2(100, 100));
	push_mouse_button(window, MouseButton::RIGHT, false, MouseButtonMask::LEFT, Vector2(100, 100));
	Ref<InputEventKey> key;
	key.instantiate();
	key->set_keycode(Key::A);
	key->set_pressed(true);
	window->push_input(key, true);
	key->set_pressed(false);
	window->push_input(key, true);
	CHECK_EQ(mouse_presses[(int)MouseButton::RIGHT], 0);
	CHECK_EQ(mouse_releases[(int)MouseButton::RIGHT], 0);
	CHECK(key_presses.is_empty());
	CHECK(key_releases.is_empty());

	input->on_start();
	CHECK(root->get_node_or_null(NodePath("input_proxy")) == old_proxy);
	CHECK(old_proxy->is_inside_tree());
	// Reusing the node must not preserve the previous session's pending mouse release.
	push_mouse_button(window, MouseButton::LEFT, false, MouseButtonMask::NONE, Vector2(100, 100));
	CHECK_EQ(mouse_releases[(int)MouseButton::LEFT], 0);
	push_mouse_button(window, MouseButton::LEFT, true, MouseButtonMask::LEFT, Vector2(100, 100));
	// Starting an active proxy again must neither duplicate it nor clear a pending press.
	input->on_start();
	CHECK_EQ(root->get_child_count(), 1);
	CHECK(root->get_node_or_null(NodePath("input_proxy")) == old_proxy);
	push_mouse_button(window, MouseButton::LEFT, false, MouseButtonMask::NONE, Vector2(100, 100));
	CHECK_EQ(mouse_presses[(int)MouseButton::LEFT], 2);
	CHECK_EQ(mouse_releases[(int)MouseButton::LEFT], 1);
	key->set_pressed(true);
	window->push_input(key, true);
	key->set_pressed(false);
	window->push_input(key, true);
	REQUIRE_EQ(key_presses.size(), 1);
	REQUIRE_EQ(key_releases.size(), 1);
	CHECK_EQ(key_presses[0], (GdInt)Key::A);
	CHECK_EQ(key_releases[0], (GdInt)Key::A);

	const ObjectID id = old_proxy->get_instance_id();
	input->on_reset(0);
	input->on_destroy();
	CHECK(ObjectDB::get_instance(id) == nullptr);
}

} // namespace TestSpxInputProxy

#endif // TEST_SPX_INPUT_PROXY_H
