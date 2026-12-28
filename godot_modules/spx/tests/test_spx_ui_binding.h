/**************************************************************************/
/*  test_spx_ui_binding.h                                                 */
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

#ifndef TEST_SPX_UI_BINDING_H
#define TEST_SPX_UI_BINDING_H

#include "../spx_ask_button.h"
#include "../spx_ui.h"
#include "../spx_ui_binding.h"
#include "scene/gui/button.h"
#include "scene/gui/line_edit.h"
#include "scene/main/window.h"
#include "scene/main/scene_tree.h"
#include "tests/test_macros.h"

namespace TestSpxUiBinding {

struct BindingListener : SpxUiBindingListener {
	Vector<int> events;
	GdObj clicked_gid = 0;
	GdObj destroyed_gid = 0;
	ObjectID clicked_binding_id;
	ObjectID destroyed_binding_id;

	void on_spx_ui_clicked(GdObj p_gid, ObjectID p_binding_id) override {
		events.push_back(1);
		clicked_gid = p_gid;
		clicked_binding_id = p_binding_id;
	}

	void on_spx_ui_destroyed(GdObj p_gid, ObjectID p_binding_id) override {
		events.push_back(3);
		destroyed_gid = p_gid;
		destroyed_binding_id = p_binding_id;
	}
};

struct PressedListener : Object {
	Vector<int> *events = nullptr;

	void on_pressed() {
		events->push_back(2);
	}
};

TEST_CASE("[SceneTree][SPX] Ask ignores submissions when the input is not its direct parent") {
	LineEdit *input = memnew(LineEdit);
	Control *container = memnew(Control);
	SpxAskButton *button = memnew(SpxAskButton);
	input->add_child(container);
	container->add_child(button);
	ERR_PRINT_OFF;
	SceneTree::get_singleton()->get_root()->add_child(input);
	ERR_PRINT_ON;
	CHECK_FALSE(input->has_connections(SNAME("text_submitted")));
	memdelete(input);
}

TEST_CASE("[SceneTree][SPX] Ask forwards only its own text submissions through the bound button") {
	Window *window = SceneTree::get_singleton()->get_root();
	LineEdit *input = memnew(LineEdit);
	LineEdit *other = memnew(LineEdit);
	window->add_child(input);
	window->add_child(other);

	auto submit = [window](Key p_code, bool p_echo = false) {
		Ref<InputEventKey> key;
		key.instantiate();
		key->set_keycode(p_code);
		key->set_pressed(true);
		key->set_echo(p_echo);
		window->push_input(key, true);
		key->set_pressed(false);
		key->set_echo(false);
		window->push_input(key, true);
	};

	// Recreate the button while the original input remains alive.
	for (Key code : { Key::ENTER, Key::KP_ENTER }) {
		BindingListener listener;
		SpxAskButton *button = memnew(SpxAskButton);
		input->add_child(button);
		SpxUiBinding *binding = memnew(SpxUiBinding);
		button->add_child(binding);
		REQUIRE(binding->attach(button, 42, &listener) == OK);

		other->grab_focus();
		submit(code);
		CHECK(listener.events.is_empty());
		input->grab_focus();
		input->edit();
		submit(code, true);
		CHECK(listener.events.is_empty());
		submit(code);
		CHECK_EQ(listener.events.size(), 1);
		CHECK_EQ(listener.clicked_gid, 42);

		button->hide();
		input->emit_signal(SNAME("text_submitted"), String());
		button->show();
		button->set_disabled(true);
		input->emit_signal(SNAME("text_submitted"), String());
		CHECK_EQ(listener.events.size(), 1);
		button->set_disabled(false);
		binding->detach();
		input->emit_signal(SNAME("text_submitted"), String());
		CHECK_EQ(listener.events.size(), 1);
		memdelete(button);
		CHECK_FALSE(input->has_connections(SNAME("text_submitted")));
	}
	memdelete(other);
	memdelete(input);
}

TEST_CASE("[SceneTree][SPX] Ask restores input focus when the panel is shown again") {
	Window *window = SceneTree::get_singleton()->get_root();
	LineEdit *input = memnew(LineEdit);
	LineEdit *other = memnew(LineEdit);
	window->add_child(other);
	other->grab_focus();
	input->hide();
	window->add_child(input);
	SpxAskButton *button = memnew(SpxAskButton);
	input->add_child(button);
	CHECK(other->has_focus());

	input->show();
	CHECK(input->has_focus());

	other->grab_focus();
	input->hide();
	input->show();
	CHECK(input->has_focus());

	memdelete(other);
	memdelete(input);
}

TEST_CASE("[SceneTree][SPX] UI binding preserves click order and observes destruction") {
	BindingListener binding_listener;
	PressedListener pressed_listener;
	pressed_listener.events = &binding_listener.events;
	Button *button = memnew(Button);
	button->connect(SNAME("pressed"), callable_mp(&pressed_listener, &PressedListener::on_pressed));

	SpxUiBinding *binding = memnew(SpxUiBinding);
	binding->set_name("_spx_ui_binding");
	button->add_child(binding, false, Node::INTERNAL_MODE_BACK);
	REQUIRE(binding->attach(button, 42, &binding_listener) == OK);
	const ObjectID binding_id = binding->get_instance_id();

	button->emit_signal(SNAME("pressed"));
	REQUIRE(binding_listener.events.size() == 2);
	CHECK(binding_listener.events[0] == 1);
	CHECK(binding_listener.events[1] == 2);
	CHECK(binding_listener.clicked_gid == 42);
	CHECK(binding_listener.clicked_binding_id == binding_id);

	memdelete(button);
	REQUIRE(binding_listener.events.size() == 3);
	CHECK(binding_listener.events[2] == 3);
	CHECK(binding_listener.destroyed_gid == 42);
	CHECK(binding_listener.destroyed_binding_id == binding_id);
}

TEST_CASE("[SceneTree][SPX] Detached UI binding does not call a stale listener") {
	BindingListener binding_listener;
	Button *button = memnew(Button);
	SpxUiBinding *binding = memnew(SpxUiBinding);
	button->add_child(binding, false, Node::INTERNAL_MODE_BACK);
	REQUIRE(binding->attach(button, 43, &binding_listener) == OK);

	binding->detach();
	button->emit_signal(SNAME("pressed"));
	memdelete(button);
	CHECK(binding_listener.events.is_empty());
}

TEST_CASE("[SceneTree][SPX] UI binding rejects invalid attachment without replacing its owner") {
	BindingListener listener;
	Button *first = memnew(Button);
	Button *second = memnew(Button);
	SpxUiBinding *binding = memnew(SpxUiBinding);
	first->add_child(binding, false, Node::INTERNAL_MODE_BACK);
	ERR_PRINT_OFF;
	CHECK(binding->attach(nullptr, 41, &listener) == ERR_INVALID_PARAMETER);
	ERR_PRINT_ON;
	CHECK(binding->get_control() == nullptr);
	CHECK(binding->get_gid() == 0);
	REQUIRE(binding->attach(first, 42, &listener) == OK);
	ERR_PRINT_OFF;
	CHECK(binding->attach(second, 43, &listener) == ERR_ALREADY_IN_USE);
	ERR_PRINT_ON;
	CHECK(binding->get_control() == first);
	CHECK(binding->get_gid() == 42);
	second->emit_signal(SNAME("pressed"));
	CHECK(listener.events.is_empty());
	first->emit_signal(SNAME("pressed"));
	CHECK(listener.clicked_gid == 42);
	REQUIRE(listener.events.size() == 1);

	binding->detach();
	binding->detach();
	CHECK(binding->get_control() == nullptr);
	CHECK(binding->get_gid() == 0);
	first->remove_child(binding);
	second->add_child(binding, false, Node::INTERNAL_MODE_BACK);
	REQUIRE(binding->attach(second, 43, &listener) == OK);
	first->emit_signal(SNAME("pressed"));
	CHECK(listener.events.size() == 1);
	second->emit_signal(SNAME("pressed"));
	CHECK(listener.clicked_gid == 43);
	CHECK(listener.events.size() == 2);
	memdelete(first);
	CHECK(listener.destroyed_gid == 0);
	memdelete(second);
	CHECK(listener.destroyed_gid == 43);
	CHECK(listener.events.size() == 3);
}

TEST_CASE("[SceneTree][SPX] UI binding preserves reference counted authored signal connections") {
	BindingListener listener;
	PressedListener authored;
	authored.events = &listener.events;
	Button *button = memnew(Button);
	const Callable pressed = callable_mp(&authored, &PressedListener::on_pressed);
	REQUIRE(button->connect(SNAME("pressed"), pressed, Object::CONNECT_REFERENCE_COUNTED) == OK);
	REQUIRE(button->connect(SNAME("pressed"), pressed, Object::CONNECT_REFERENCE_COUNTED) == OK);
	SpxUiBinding *binding = memnew(SpxUiBinding);
	button->add_child(binding, false, Node::INTERNAL_MODE_BACK);
	REQUIRE(binding->attach(button, 44, &listener) == OK);
	button->emit_signal(SNAME("pressed"));
	REQUIRE(listener.events.size() == 2);
	CHECK(listener.events[0] == 1);
	CHECK(listener.events[1] == 2);

	button->disconnect(SNAME("pressed"), pressed);
	CHECK(button->is_connected(SNAME("pressed"), pressed));
	listener.events.clear();
	button->emit_signal(SNAME("pressed"));
	REQUIRE(listener.events.size() == 2);
	CHECK(listener.events[0] == 1);
	CHECK(listener.events[1] == 2);
	button->disconnect(SNAME("pressed"), pressed);
	CHECK_FALSE(button->is_connected(SNAME("pressed"), pressed));
	listener.events.clear();
	button->emit_signal(SNAME("pressed"));
	REQUIRE(listener.events.size() == 1);
	CHECK(listener.events[0] == 1);
	memdelete(button);
	CHECK(listener.destroyed_gid == 44);
}

TEST_CASE("[SceneTree][SPX] UI binding supports absent listeners and externally removed signals") {
	Button *button = memnew(Button);
	SpxUiBinding *binding = memnew(SpxUiBinding);
	button->add_child(binding, false, Node::INTERNAL_MODE_BACK);
	REQUIRE(binding->attach(button, 45, nullptr) == OK);
	button->emit_signal(SNAME("pressed"));
	CHECK(binding->get_control() == button);
	CHECK(binding->get_gid() == 45);
	List<Object::Connection> connections;
	button->get_signal_connection_list(SNAME("pressed"), &connections);
	REQUIRE(connections.size() == 1);
	const Callable callback = connections.front()->get().callable;
	button->disconnect(SNAME("pressed"), callback);
	binding->detach();
	CHECK_FALSE(button->is_connected(SNAME("pressed"), callback));
	CHECK(binding->get_control() == nullptr);
	CHECK(binding->get_gid() == 0);
	memdelete(button);
}

TEST_CASE("[SceneTree][SPX] UI wrapper resolves controls by ObjectID and uses standard layout APIs") {
	SpxUi ui;
	ui.set_gid(7);
	ui.set_type((GdInt)ESpxUiType::Control);
	Control *parent = memnew(Control);
	Control *control = memnew(Control);
	parent->add_child(control);
	REQUIRE(ui.set_control_item(control, nullptr) == OK);

	ui.set_layout_mode((GdInt)Control::LAYOUT_MODE_ANCHORS);
	CHECK(ui.get_layout_mode() == (GdInt)Control::LAYOUT_MODE_ANCHORS);
	ui.set_anchors_preset((GdInt)Control::PRESET_FULL_RECT);
	CHECK(ui.get_anchors_preset() == (GdInt)Control::PRESET_FULL_RECT);

	memdelete(parent);
	CHECK(ui.get_control_item() == nullptr);
}

TEST_CASE("[SceneTree][SPX] Detaching a UI wrapper keeps the control and its inactive binding") {
	BindingListener listener;
	Button *button = memnew(Button);
	SpxUi ui;
	ui.set_gid(48);
	REQUIRE(ui.set_control_item(button, &listener) == OK);
	auto *binding = Object::cast_to<SpxUiBinding>(button->get_child(0, true));
	REQUIRE(binding != nullptr);
	const ObjectID id = binding->get_instance_id();
	ui.detach_control_binding();
	CHECK_FALSE(ui.owns_binding(id));
	CHECK(ui.get_control_item() == nullptr);
	CHECK(binding->get_control() == nullptr);
	CHECK(binding->get_gid() == 0);
	List<Object::Connection> connections;
	button->get_signal_connection_list(SNAME("pressed"), &connections);
	CHECK(connections.is_empty());
	button->emit_signal(SNAME("pressed"));
	SceneTree::get_singleton()->process(0);
	CHECK(ObjectDB::get_instance(id) == binding);
	memdelete(button);
	CHECK(ObjectDB::get_instance(id) == nullptr);
	CHECK(listener.events.is_empty());
}

TEST_CASE("[SceneTree][SPX] Rebinding a UI wrapper disconnects the previous control without destroying it") {
	BindingListener listener;
	SpxUi ui;
	ui.set_gid(46);
	ui.set_type((GdInt)ESpxUiType::Button);
	Button *first = memnew(Button);
	Button *second = memnew(Button);
	REQUIRE(ui.set_control_item(first, &listener) == OK);
	REQUIRE(first->get_child_count(true) > 0);
	if (!(first->get_child_count(true) > 0)) {
		memdelete(first);
		memdelete(second);
		return;
	}
	Node *first_binding_node = first->get_child(0, true);
	REQUIRE(first_binding_node != nullptr);
	if (!(first_binding_node != nullptr)) {
		memdelete(first);
		memdelete(second);
		return;
	}
	const ObjectID first_binding = first_binding_node->get_instance_id();
	CHECK(ui.owns_binding(first_binding));
	first->emit_signal(SNAME("pressed"));
	REQUIRE(listener.events.size() == 1);

	REQUIRE(ui.set_control_item(second, &listener) == OK);
	REQUIRE(second->get_child_count(true) > 0);
	if (!(second->get_child_count(true) > 0)) {
		memdelete(first);
		memdelete(second);
		return;
	}
	Node *second_binding_node = second->get_child(0, true);
	REQUIRE(second_binding_node != nullptr);
	if (!(second_binding_node != nullptr)) {
		memdelete(first);
		memdelete(second);
		return;
	}
	const ObjectID second_binding = second_binding_node->get_instance_id();
	CHECK_FALSE(ui.owns_binding(first_binding));
	CHECK(ui.owns_binding(second_binding));
	CHECK(ui.get_button() == second);
	CHECK_FALSE(first->is_queued_for_deletion());
	CHECK(first_binding_node->is_queued_for_deletion());
	first->emit_signal(SNAME("pressed"));
	CHECK(listener.events.size() == 1);
	SceneTree::get_singleton()->process(0);
	CHECK(ObjectDB::get_instance(first_binding) == nullptr);
	CHECK(first->get_child_count(true) == 0);
	memdelete(first);
	CHECK(listener.destroyed_gid == 0);
	CHECK(ui.get_button() == second);
	second->emit_signal(SNAME("pressed"));
	CHECK(listener.events.size() == 2);
	CHECK(listener.clicked_binding_id == second_binding);
	memdelete(second);
	CHECK(listener.destroyed_gid == 46);
	CHECK(listener.destroyed_binding_id == second_binding);
	CHECK(ui.get_control_item() == nullptr);
}

TEST_CASE("[SceneTree][SPX] Repeated UI rebinding releases obsolete bindings and preserves the control") {
	BindingListener listener;
	Button *button = memnew(Button);
	const ObjectID button_id = button->get_instance_id();
	ObjectID previous_binding;
	{
		SpxUi ui;
		ui.set_gid(47);
		ui.set_type((GdInt)ESpxUiType::Button);
		for (int i = 0; i < 3; i++) {
			REQUIRE(ui.set_control_item(button, &listener) == OK);
			SceneTree::get_singleton()->process(0);
			if (previous_binding.is_valid()) {
				CHECK(ObjectDB::get_instance(previous_binding) == nullptr);
			}
			CHECK(button->get_child_count(true) == 1);
			listener.events.clear();
			button->emit_signal(SNAME("pressed"));
			CHECK(listener.events.size() == 1);
			CHECK(ui.owns_binding(listener.clicked_binding_id));
			previous_binding = listener.clicked_binding_id;
		}
	}
	SceneTree::get_singleton()->process(0);
	CHECK(ObjectDB::get_instance(previous_binding) == nullptr);
	CHECK(ObjectDB::get_instance(button_id) == button);
	CHECK(button->get_child_count(true) == 0);
	CHECK(listener.destroyed_gid == 0);
	listener.events.clear();
	button->emit_signal(SNAME("pressed"));
	CHECK(listener.events.is_empty());
	memdelete(button);
}

TEST_CASE("[SceneTree][SPX] UI label wraps only when its natural width exceeds the limit") {
	SpxUi ui;
	ui.set_gid(8);
	ui.set_type((GdInt)ESpxUiType::Label);
	Label *label = memnew(Label);
	label->set_custom_minimum_size(Size2(7, 3));
	SceneTree::get_singleton()->get_root()->add_child(label);
	REQUIRE(ui.set_control_item(label, nullptr) == OK);

	const char *text = "spaces stay  intact and averylongtokenstillwraps";
	const GdFloat natural_width = ui.set_text_max_width((GdString)text, 10000);
	REQUIRE(natural_width > 1);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_OFF);
	CHECK(label->get_text() == text);

	const GdFloat max_width = natural_width / 2;
	CHECK(ui.set_text_max_width((GdString)text, max_width) == doctest::Approx(max_width));
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART);
	CHECK(label->get_custom_minimum_size().x == doctest::Approx(max_width));
	CHECK(label->get_text() == text);

	CHECK(ui.set_text_max_width((GdString) "short", 10000) < max_width);
	CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_OFF);
	CHECK(label->get_custom_minimum_size() == Size2(7, 3));
	for (GdFloat limit : { GdFloat(0), GdFloat(-1), GdFloat(INFINITY), GdFloat(NAN) }) {
		CHECK(ui.set_text_max_width((GdString)text, limit) == doctest::Approx(natural_width));
		CHECK(label->get_autowrap_mode() == TextServer::AUTOWRAP_OFF);
		CHECK(label->get_custom_minimum_size() == Size2(7, 3));
	}

	memdelete(label);
	CHECK(ui.get_control_item() == nullptr);
}

} // namespace TestSpxUiBinding

#endif // TEST_SPX_UI_BINDING_H
