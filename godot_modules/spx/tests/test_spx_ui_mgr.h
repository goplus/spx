/**************************************************************************/
/*  test_spx_ui_mgr.h                                                     */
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

#ifndef TEST_SPX_UI_MGR_H
#define TEST_SPX_UI_MGR_H

#include "core/io/json.h"
#include "../spx_list_monitor.h"
#include "../spx_list_body.h"
#include "../spx_list_item.h"
#include "scene/gui/line_edit.h"
#include "scene/resources/style_box_flat.h"
#include "../spx_res_mgr.h"
#include "../spx_say_bubble.h"
#include "../spx_ui_mgr.h"
#include "scene/gui/box_container.h"
#include "scene/gui/label.h"
#include "scene/gui/panel_container.h"
#include "scene/resources/packed_scene.h"
#include "scene/resources/theme.h"
#include "spx_test_data.h"
#include "spx_test_fixtures.h"

#include <thread>

namespace TestSpxUiMgr {

static int orphan_node_count() {
	static int count;
	count = 0;
	ObjectDB::debug_objects([](Object *object) {
		Node *node = Object::cast_to<Node>(object);
		if (node != nullptr && !node->is_inside_tree()) {
			count++;
		}
	});
	return count;
}

TEST_CASE("[SceneTree][SPX] UI manager creates typed controls and preserves text") {
	TestSpx::EngineScene scene;
	SpxUiMgr *ui = scene.engine->get_ui();
	const GdObj ids[] = {
		ui->create_label("", "label"),
		ui->create_button("", "button"),
		ui->create_input("", "input"),
		ui->create_toggle("", true),
	};
	const ESpxUiType types[] = { ESpxUiType::Label, ESpxUiType::Button, ESpxUiType::Input, ESpxUiType::Toggle };
	const char *texts[] = { "label", "button", "input", "" };
	for (int i = 0; i < 4; i++) {
		REQUIRE(ids[i] != NULL_OBJECT_ID);
		CHECK(ui->get_type(ids[i]) == (int)types[i]);
		CHECK(TestSpx::take_string(ui->get_text(ids[i])) == texts[i]);
		ui->set_text(ids[i], "你好 SPX");
		CHECK(TestSpx::take_string(ui->get_text(ids[i])) == String::utf8("你好 SPX"));
		CHECK(ui->get_node_type(ui->get_node(ids[i])->get_control()) == types[i]);
	}
	CHECK(ui->get_node(ids[3])->get_toggle()->is_pressed());
	const GdObj unchecked = ui->create_toggle("", false);
	CHECK_FALSE(ui->get_node(unchecked)->get_toggle()->is_pressed());
	CHECK(ui->get_node_type(nullptr) == ESpxUiType::None);
	CHECK(ui->get_node_type(scene.root) == ESpxUiType::None);
	CHECK(ui->set_text_max_width(ids[0], "wide label", 10000) > 0);
	ui->on_reset(0);
	for (GdObj id : ids) {
		CHECK(ui->get_node(id) == nullptr);
	}
}

TEST_CASE("[SceneTree][SPX] UI manager configures a say bubble through its root node") {
	TestSpx::EngineScene scene;
	SpxUiMgr *ui = scene.engine->get_ui();
	SpxSayBubble *bubble = memnew(SpxSayBubble);
	VBoxContainer *variant = memnew(VBoxContainer);
	variant->set_name("VL");
	bubble->add_child(variant);
	PanelContainer *background = memnew(PanelContainer);
	background->set_name("BG");
	variant->add_child(background);
	Label *label = memnew(Label);
	label->set_name("Label");
	background->add_child(label);

	SpxUi *wrapper = ui->on_create_node(bubble, (GdInt)ESpxUiType::Control);
	REQUIRE(wrapper != nullptr);
	const GdObj id = wrapper->get_gid();
	CHECK(ui->get_node_type(bubble) == ESpxUiType::Control);
	ui->set_say_bubble_text(id, 0, "  exact text  ", 1);
	CHECK(bubble->is_fit_text_to_viewport());
	CHECK(label->get_text() == "  exact text  ");

	const GdObj non_bubble = ui->create_label("", "unchanged");
	ERR_PRINT_OFF;
	ui->set_say_bubble_text(NULL_OBJECT_ID, 0, "ignored", 2);
	ui->set_say_bubble_text(id, -1, "ignored", 3);
	ui->set_say_bubble_text(id, 4, "ignored", 4);
	ui->set_say_bubble_text(non_bubble, 0, "ignored", 5);
	ERR_PRINT_ON;
	CHECK(label->get_text() == "  exact text  ");
	CHECK(TestSpx::take_string(ui->get_text(non_bubble)) == "unchanged");
}

TEST_CASE("[SceneTree][SPX] UI transforms styling and image flips reach the control") {
	TestSpx::EngineScene scene;
	SpxUiMgr *ui = scene.engine->get_ui();
	const GdObj id = ui->create_image("");
	REQUIRE(id != NULL_OBJECT_ID);
	Control *control = ui->get_node(id)->get_control();
	REQUIRE(control != nullptr);
	Node *canvas = control->get_parent();
	Control *parent = memnew(Control);
	canvas->add_child(parent);
	canvas->remove_child(control);
	parent->add_child(control);
	CHECK(ui->get_node_type(control) == ESpxUiType::Image);
	ui->set_rect(id, Rect2(10, 20, 100, 80));
	CHECK(Rect2(ui->get_rect(id)) == Rect2(10, 20, 100, 80));
	CHECK(control->get_rect() == Rect2(10, 20, 100, 80));
	ui->set_size(id, Vector2(200, 100));
	CHECK(Vector2(ui->get_size(id)) == Vector2(200, 100));
	ui->set_position(id, Vector2(15, 25));
	CHECK(Vector2(ui->get_position(id)) == Vector2(15, 25));
	ui->set_global_position(id, Vector2(30, 40));
	CHECK(Vector2(ui->get_global_position(id)) == Vector2(30, 40));
	ui->set_scale(id, Vector2(2, 3));
	CHECK(Vector2(ui->get_scale(id)) == Vector2(2, 3));
	CHECK(Vector2(ui->get_canvas_scale(id)) == Vector2(2, 3));
	ui->set_rotation(id, 0.5);
	CHECK(ui->get_rotation(id) == doctest::Approx(0.5));
	CHECK(control->get_rotation() == doctest::Approx(0.5));
	const Color tint(0.25, 0.5, 0.75, 0.5);
	ui->set_color(id, tint);
	CHECK(Color(ui->get_color(id)) == tint);
	CHECK(control->get_self_modulate() == tint);
	ui->set_font_size(id, 24);
	CHECK(ui->get_font_size(id) == 24);
	for (bool visible : { false, true }) {
		ui->set_visible(id, visible);
		CHECK(ui->get_visible(id) == visible);
		CHECK(control->is_visible() == visible);
	}
	ui->set_layout_direction(id, Control::LAYOUT_DIRECTION_RTL);
	CHECK(ui->get_layout_direction(id) == Control::LAYOUT_DIRECTION_RTL);
	ui->set_layout_mode(id, Control::LAYOUT_MODE_ANCHORS);
	CHECK(ui->get_layout_mode(id) == Control::LAYOUT_MODE_ANCHORS);
	ui->set_anchors_preset(id, Control::PRESET_FULL_RECT);
	CHECK(ui->get_anchors_preset(id) == Control::PRESET_FULL_RECT);
	for (bool horizontal : { true, false }) {
		for (bool flip : { true, false }) {
			ui->set_flip(id, horizontal, flip);
			CHECK(ui->get_flip(id, horizontal) == flip);
		}
	}
	CHECK(ui->get_texture(id) == nullptr);
	CHECK(ui->destroy_node(id));
	CHECK(control->is_queued_for_deletion());
}

static void set_monitor_fonts(SpxUiMgr *ui, GdObj id, Vector<GdString> families) {
	GdArrayInfo preferences = {};
	preferences.type = GD_ARRAY_TYPE_STRING;
	preferences.size = families.size();
	preferences.data = families.ptrw();
	ui->set_font_preferences(id, &preferences);
}

TEST_CASE("[SceneTree][SPX] Monitor font preferences are inherited by labels and scoped to the selected monitor") {
	TestSpx::EngineScene scene;
	SpxUiMgr *ui = scene.engine->get_ui();
	SpxResMgr *resources = scene.engine->get_res();
	const CharString arabic_path = TestSpxData::get_path("fonts/noto_complex_scripts/NotoSansArabic-Subset.ttf").utf8();
	resources->set_default_font(arabic_path.get_data());
	const CharString path = TestSpxData::get_path("fonts/noto_sans_clusters/NotoSans-Medium.ttf").utf8();
	resources->register_font_face(path.get_data(), "Project");
	Vector<GdString> project_families = { "Project", "default" };
	GdArrayInfo project_preferences = {};
	project_preferences.type = GD_ARRAY_TYPE_STRING;
	project_preferences.size = project_families.size();
	project_preferences.data = project_families.ptrw();
	resources->set_font_preferences(&project_preferences);

	Ref<Theme> shared_theme;
	shared_theme.instantiate();
	shared_theme->set_font_size("font_size", "Label", 26);
	Control *scalar = memnew(Control);
	const GdObj scalar_id = ui->on_create_node(scalar, (int)ESpxUiType::Control)->get_gid();
	scalar->set_theme(shared_theme);
	Label *value = memnew(Label);
	scalar->add_child(value);
	// The value label in the default monitor prefab has its own empty theme.
	Ref<Theme> value_theme;
	value_theme.instantiate();
	value->set_theme(value_theme);
	SpxListMonitor *list = memnew(SpxListMonitor);
	const GdObj list_id = ui->on_create_node(list, (int)ESpxUiType::Control)->get_gid();
	list->set_theme(shared_theme);
	const Ref<Font> inherited_font = list->get_theme_font("font", "Label");
	REQUIRE(inherited_font->has_char(U'\u0633'));
	REQUIRE(inherited_font->has_char(U'A'));

	set_monitor_fonts(ui, scalar_id, { "pRoJeCt" });
	const Ref<FontVariation> selected = value->get_theme_font("font");
	REQUIRE(selected.is_valid());
	const Ref<Font> project_font = selected->get_base_font();
	REQUIRE(project_font.is_valid());
	CHECK(project_font->has_char(U'A'));
	CHECK_FALSE(project_font->has_char(U'\u0633'));
	CHECK(selected->has_char(U'A'));
	CHECK_FALSE(selected->has_char(U'\u0633'));
	CHECK(selected->get_fallbacks().is_empty());
	CHECK(project_font->get_fallbacks().is_empty());
	CHECK(value->get_theme_font_size("font_size") == 26);
	CHECK(list->get_theme_font("font", "Label") == inherited_font);
	set_monitor_fonts(ui, scalar_id, { "default" });
	const Ref<FontVariation> replaced = value->get_theme_font("font");
	REQUIRE(replaced.is_valid());
	const Ref<Font> default_font = replaced->get_base_font();
	// "default" selects the bundled face, not the entire project chain.
	CHECK(replaced->has_char(U'\u0633'));
	CHECK_FALSE(replaced->has_char(U'A'));

	set_monitor_fonts(ui, list_id, { "missing", "pRoJeCt", "default" });
	const Ref<FontVariation> list_font = list->get_theme_font("font", "Label");
	REQUIRE(list_font.is_valid());
	CHECK(list_font->get_base_font() == project_font);
	REQUIRE(list_font->get_fallbacks().size() == 1);
	CHECK(Ref<Font>(list_font->get_fallbacks()[0]) == default_font);
	CHECK(list_font->has_char(U'\u0633'));
	set_monitor_fonts(ui, list_id, { "default", "Project" });
	const Ref<FontVariation> reversed = list->get_theme_font("font", "Label");
	REQUIRE(reversed.is_valid());
	CHECK(reversed->get_base_font() == default_font);
	REQUIRE(reversed->get_fallbacks().size() == 1);
	CHECK(Ref<Font>(reversed->get_fallbacks()[0]) == project_font);
	for (const Vector<GdString> &families : { Vector<GdString>{}, Vector<GdString>{ "missing" } }) {
		set_monitor_fonts(ui, list_id, families);
		const Ref<FontFile> empty = list->get_theme_font("font", "Label");
		REQUIRE(empty.is_valid());
		CHECK_FALSE(empty->is_allow_system_fallback());
		CHECK_FALSE(empty->has_char(U'A'));
		CHECK_FALSE(empty->has_char(U'\u0633'));
	}
	CHECK(value->get_theme_font("font") == replaced);
	CHECK(shared_theme->get_default_font().is_null());
}

TEST_CASE("[SceneTree][SPX] Monitor font creates a theme and rejects malformed preferences") {
	TestSpx::EngineScene scene;
	SpxResMgr *resources = scene.engine->get_res();
	const CharString path = TestSpxData::get_path("fonts/noto_sans_clusters/NotoSans-Medium.ttf").utf8();
	resources->register_font_face(path.get_data(), "Project");

	SpxUiMgr *ui = scene.engine->get_ui();
	const GdObj id = ui->create_label("", "A");
	REQUIRE(id != NULL_OBJECT_ID);
	Label *label = ui->get_node(id)->get_label();
	REQUIRE(label->get_theme().is_null());
	set_monitor_fonts(ui, id, { "Project" });

	REQUIRE(label->get_theme().is_valid());
	const Ref<FontVariation> selected = label->get_theme_font("font");
	REQUIRE(selected.is_valid());
	CHECK(selected->get_fallbacks().is_empty());
	CHECK(selected->has_char(U'A'));
	const Ref<Theme> theme = label->get_theme();
	ERR_PRINT_OFF;
	ui->set_font_preferences(id, nullptr);
	ERR_PRINT_ON;
	CHECK(label->get_theme() == theme);
}

struct RangeListener : Object {
	int changes = 0;
	void changed(double) { changes++; }
};

TEST_CASE("[SceneTree][SPX] UI range updates clamp and snap without user input signals") {
	TestSpx::EngineScene scene;
	SpxUiMgr *ui = scene.engine->get_ui();
	const GdObj id = ui->create_slider("", 10);
	REQUIRE(id != NULL_OBJECT_ID);
	HSlider *slider = ui->get_node(id)->get_slider();
	REQUIRE(slider != nullptr);
	CHECK(ui->get_range_value(id) == 10);
	CHECK(ui->get_node_type(slider) == ESpxUiType::Slider);
	RangeListener listener;
	slider->connect("value_changed", callable_mp(&listener, &RangeListener::changed));
	ui->set_range(id, -5, 5, 0.5, 2.3);
	CHECK(slider->get_min() == -5);
	CHECK(slider->get_max() == 5);
	CHECK(slider->get_step() == 0.5);
	CHECK(ui->get_range_value(id) == 2.5);
	CHECK_FALSE(slider->is_blocking_signals());
	ui->set_range(id, -5, 5, 0.5, 100);
	CHECK(ui->get_range_value(id) == 5);
	slider->set_block_signals(true);
	ui->set_range(id, -5, 5, 0.5, -100);
	CHECK(ui->get_range_value(id) == -5);
	CHECK(slider->is_blocking_signals());
	CHECK(listener.changes == 0);
	slider->set_block_signals(false);
	slider->set_value(0);
	CHECK(listener.changes == 1);
}

TEST_CASE("[SceneTree][SPX] UI binding preserves an authored child and rejects invalid paths") {
	TestSpx::EngineScene scene;
	SpxUiMgr *ui = scene.engine->get_ui();
	Control *parent = memnew(Control);
	SpxUi *wrapper = ui->on_create_node(parent, (int)ESpxUiType::Control);
	REQUIRE(wrapper != nullptr);
	CheckButton *child = memnew(CheckButton);
	child->set_name("Choice");
	parent->add_child(child);
	const GdObj id = ui->bind_node(wrapper->get_gid(), "Choice");
	REQUIRE(id != NULL_OBJECT_ID);
	CHECK(ui->get_type(id) == (int)ESpxUiType::Toggle);
	CHECK(ui->get_node(id)->get_control() == child);
	CHECK(child->get_parent() == parent);
	CHECK(ui->bind_node(wrapper->get_gid(), "missing") == NULL_OBJECT_ID);
	CHECK(ui->bind_node(0, "Choice") == NULL_OBJECT_ID);
	Node *non_control = memnew(Node);
	non_control->set_name("NotAControl");
	parent->add_child(non_control);
	CHECK(ui->bind_node(wrapper->get_gid(), "NotAControl") == NULL_OBJECT_ID);
	CHECK(ui->on_create_node(nullptr, (int)ESpxUiType::Control) == nullptr);
	ERR_PRINT_OFF;
	CHECK_FALSE(ui->destroy_node(0));
	CHECK_FALSE(ui->get_visible(0));
	CHECK(ui->get_type(0) == 0);
	CHECK(ui->get_text(0) == nullptr);
	ERR_PRINT_ON;
	const GdObj parent_id = wrapper->get_gid();
	memdelete(parent);
	CHECK(ui->bind_node(parent_id, "Choice") == NULL_OBJECT_ID);
}

static SpxListItem *list_row(SpxListBody *body, int index) {
	auto rows = body->find_children("*", "SpxListItem", true, false);
	for (int i = 0; i < rows.size(); ++i) {
		auto *row = Object::cast_to<SpxListItem>((Object *)rows[i]);
		if (row->get_item_index() == index) {
			return row;
		}
	}
	return nullptr;
}

static LineEdit *list_editor(SpxListItem *row) {
	return Object::cast_to<LineEdit>(row->get_child(1)->get_child(2));
}

static void list_mouse(Control *target, MouseButton button = MouseButton::LEFT, float x_ratio = 0.5f) {
	const Vector2 position = target->get_global_transform_with_canvas().xform(target->get_size() * Vector2(x_ratio, 0.5f));
	auto *hit = target->get_viewport()->gui_find_control(position);
	CHECK_MESSAGE(hit == target, target->get_path(), " hit ", hit ? hit->get_path() : NodePath());
	for (bool pressed : { true, false }) {
		Ref<InputEventMouseButton> event;
		event.instantiate();
		event->set_position(position);
		event->set_global_position(position);
		event->set_button_index(button);
		event->set_pressed(pressed);
		if (pressed && button == MouseButton::LEFT) {
			event->set_button_mask(MouseButtonMask::LEFT);
		}
		target->get_viewport()->push_input(event, true);
	}
}

static void list_delete(SpxListItem *row) {
	list_mouse(Object::cast_to<Control>(row->get_child(1)->get_child(1)));
}

struct ListQueueAccess {
	static GdString fail_copy(SpxUiMgr *ui, GdObj id) {
		return ui->drain_list_operations(id, [](const String &) -> GdString { return nullptr; });
	}
};

TEST_CASE("[SceneTree][SPX] List monitor preserves the batch after rejected or failed reads") {
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *ui = scene.engine->get_ui();
	auto *monitor = memnew(SpxListMonitor);
	auto *wrapper = ui->on_create_node(monitor, (int)ESpxUiType::Control);
	REQUIRE(wrapper);
	const GdObj id = wrapper->get_gid();
	ui->set_list_state(id, "items", nullptr, Color(), true);
	auto *body = Object::cast_to<SpxListBody>(monitor->get_child(0)->get_child(1));
	body->append_item("retry");

	GdString rejected = nullptr;
	ERR_PRINT_OFF;
	std::thread worker([&]() { rejected = ui->take_list_operations(id, true); });
	worker.join();
	ERR_PRINT_ON;
	CHECK(rejected == nullptr);
	CHECK(ListQueueAccess::fail_copy(ui, id) == nullptr);
	auto raw = ui->take_list_operations(id, true);
	REQUIRE(raw);
	if (raw) {
		Array batch = JSON::parse_string(SpxStr(raw));
		SpxAbi::free_return_cstr(raw);
		REQUIRE(batch.size() == 1);
		Dictionary op = batch[0];
		CHECK(String(op["text"]) == "retry");
	}
	memdelete(monitor);
	CHECK(ui->get_node(id) == nullptr);
	CHECK(ui->take_list_operations(id, false) == nullptr);
}

class ListItem : public SpxListItem {
public:
	using SpxListItem::gui_input;
	using SpxListItem::on_editor_input;
};

TEST_CASE("[SceneTree][SPX] List item ignores late input and preserves an active draft") {
	TestSpx::EngineScene scene;
	auto *row = memnew(ListItem);
	SIGNAL_WATCH(row, "select_requested");
	SIGNAL_WATCH(row, "delete_requested");
	SIGNAL_WATCH(row, "finish_requested");
	auto *editor = list_editor(row);
	Ref<InputEventMouseButton> mouse;
	mouse.instantiate();
	mouse->set_pressed(true);
	mouse->set_button_index(MouseButton::LEFT);
	row->unbind_item();
	row->gui_input(mouse);
	row->on_delete_pressed();
	row->begin_edit();
	CHECK_FALSE(editor->is_visible());

	row->bind_item(0, "initial");
	mouse->set_button_index(MouseButton::RIGHT);
	row->gui_input(mouse);
	Ref<InputEventKey> key;
	key.instantiate();
	key->set_keycode(Key::ESCAPE);
	key->set_pressed(true);
	row->gui_input(key);
	row->on_editor_input(key);
	row->begin_edit();
	editor->set_text("draft");
	row->begin_edit();
	key->set_pressed(false);
	row->on_editor_input(key);
	row->on_editor_input(mouse);
	CHECK(editor->is_visible());
	CHECK(row->get_edit_text() == "draft");
	SIGNAL_CHECK_FALSE("select_requested");
	SIGNAL_CHECK_FALSE("delete_requested");
	SIGNAL_CHECK_FALSE("finish_requested");
	SIGNAL_UNWATCH(row, "select_requested");
	SIGNAL_UNWATCH(row, "delete_requested");
	SIGNAL_UNWATCH(row, "finish_requested");
	memdelete(row);
}

class ListBody : public SpxListBody {
public:
	using SpxListBody::input;
};

TEST_CASE("[SceneTree][SPX] List monitor validates requests and tracks selection across deletion") {
	TestSpx::EngineScene scene;
	auto *body = memnew(ListBody);
	scene.root->add_child(body);
	body->set_size(Size2(200, 96));
	PackedStringArray items;
	for (int i = 0; i < 12; ++i) {
		items.push_back(itos(i));
	}
	body->reset_items(items, Color(), true);
	auto *row = list_row(body, 2);
	REQUIRE(row);
	for (int index : { -1, 12 }) {
		row->emit_signal("select_requested", index);
		row->emit_signal("delete_requested", index);
	}
	row->emit_signal("finish_requested", 2, true);
	row->emit_signal("select_requested", 11);
	CHECK_FALSE(row->is_selected());
	row->emit_signal("select_requested", 2);
	list_editor(row)->set_text("draft");
	row->emit_signal("select_requested", 2);
	row->emit_signal("finish_requested", 1, true);
	CHECK(list_editor(row)->is_visible());
	CHECK(body->pending_operations(false).is_empty());
	row->emit_signal("delete_requested", 0);
	CHECK(list_row(body, 1)->is_selected());
	row->emit_signal("delete_requested", 3);
	CHECK(list_row(body, 1)->is_selected());
	Array ops = body->pending_operations(false);
	REQUIRE(ops.size() == 3);
	Dictionary edit = ops[0];
	CHECK(String(edit["text"]) == "draft");
	CHECK(int(edit["index"]) == 2);

	Ref<InputEventMouseButton> click;
	click.instantiate();
	click->set_button_index(MouseButton::LEFT);
	click->set_pressed(true);
	click->set_position(Vector2(-20, -20));
	body->hide();
	body->input(click);
	CHECK(list_row(body, 1)->is_selected());
	body->show();
	body->input(click);
	CHECK_FALSE(list_row(body, 1)->is_selected());
}

TEST_CASE("[SceneTree][SPX] List monitor discards commits from invalidated bindings") {
	TestSpx::EngineScene scene;
	auto *body = memnew(SpxListBody);
	scene.root->add_child(body);
	body->set_size(Size2(200, 96));
	PackedStringArray items;
	items.push_back("original");
	body->reset_items(items, Color(), true);
	auto *row = list_row(body, 0);
	REQUIRE(row);
	row->emit_signal("select_requested", 0);
	row->unbind_item();
	CHECK(body->pending_operations(true).is_empty());
	row->bind_item(0, "original");
	row->emit_signal("select_requested", 0);
	row->bind_item(1, "stale");
	CHECK(body->pending_operations(true).is_empty());
}

TEST_CASE("[SceneTree][SPX] List monitor trims a large pool and handles partial row scrolling") {
	TestSpx::EngineScene scene;
	auto *body = memnew(SpxListBody);
	scene.root->add_child(body);
	auto *scroll = Object::cast_to<VScrollBar>(body->get_child(1));
	REQUIRE(scroll);
	scroll->emit_signal("value_changed", 0.0);
	body->set_size(Size2(200, 960));
	PackedStringArray items;
	for (int i = 0; i < 80; ++i) {
		items.push_back(itos(i));
	}
	body->reset_items(items, Color(), true);
	auto *first = list_row(body, 0);
	REQUIRE(first);
	scroll->set_value(7);
	CHECK(list_row(body, 0) == first);
	CHECK(first->get_parent_control()->get_position().y == -7);
	first->emit_signal("select_requested", 0);
	list_editor(first)->set_text("before resize");
	// A layout pass can follow a silent scrollbar adjustment.
	scroll->set_value_no_signal(48);
	body->set_size(Size2(200, 96));
	CHECK(body->find_children("*", "SpxListItem", true, false).size() == 30);
	CHECK(list_row(body, 0) == nullptr);
	CHECK(list_row(body, 2) != nullptr);
	CHECK(body->pending_operations(false).size() == 1);
}

TEST_CASE("[SceneTree][SPX] List monitor drains user changes in order and resets stale drafts") {
	TestSpx::EngineScene scene;
	auto *ui = scene.engine->get_ui();
	auto *root = memnew(Control);
	auto *monitor = memnew(SpxListMonitor);
	monitor->set_name("ScratchList");
	root->add_child(monitor);
	auto *wrapper = ui->on_create_node(root, (int)ESpxUiType::Control);
	REQUIRE(wrapper);
	const GdObj id = ui->bind_node(wrapper->get_gid(), "ScratchList");
	REQUIRE(id != 0);
	monitor->set_size(Size2(220, 160));
	MessageQueue::get_singleton()->flush();
	auto *body = Object::cast_to<SpxListBody>(monitor->get_child(0)->get_child(1));
	REQUIRE(body);
	GdString values[] = { "1", "two" };
	GdArrayInfo items = { 2, GD_ARRAY_TYPE_STRING, values };
	ui->set_list_state(id, "items", &items, Color(), true);
	auto *first = list_row(body, 0);
	REQUIRE(first);
	first->emit_signal("select_requested", 0);
	CHECK(ui->take_list_operations(id, true) == nullptr);
	first->emit_signal("select_requested", 0);
	list_editor(first)->set_text("ignored");
	ui->set_list_state(id, "items", &items, Color(), true);
	CHECK_FALSE(list_editor(first)->is_visible());
	CHECK_FALSE(first->is_selected());
	CHECK(ui->take_list_operations(id, true) == nullptr);
	body->append_item("");
	const String text = String::utf8("测试🙂\"\\v\\u001b\\\v\x1b\x1f\t");
	list_editor(list_row(body, 2))->set_text(text);
	first->emit_signal("select_requested", 0);
	first->on_delete_pressed();
	auto raw = ui->take_list_operations(id, false);
	REQUIRE(raw);
	if (!raw) { return; }
	const String payload = SpxStr(raw);
	// A literal backslash-v must survive next to a real vertical tab.
	CHECK(payload.contains(R"(\\v\\u001b\\\u000b\u001b\u001f\t)"));
	Array batch = JSON::parse_string(payload);
	SpxAbi::free_return_cstr(raw);
	REQUIRE(batch.size() == 3);
	if (batch.size() != 3) { return; }
	Dictionary add = batch[0], edit = batch[1], remove = batch[2];
	CHECK(String(add["op"]) == "append");
	CHECK(int(add["index"]) == 2);
	CHECK(String(edit["op"]) == "set");
	CHECK(int(edit["index"]) == 2);
	CHECK(String(edit["text"]) == text);
	CHECK(String(remove["op"]) == "delete");
	CHECK(int(remove["index"]) == 0);
	CHECK(ui->take_list_operations(id, false) == nullptr);
	body->append_item("");
	ui->set_list_state(id, "items", &items, Color(), false);
	first->emit_signal("select_requested", 0);
	body->append_item("");
	first->on_delete_pressed();
	CHECK_FALSE(first->is_selected());
	CHECK(list_row(body, 1) != nullptr);
	CHECK(list_row(body, 2) == nullptr);
	CHECK(ui->take_list_operations(id, true) == nullptr);
}

TEST_CASE("[SceneTree][SPX] List monitor retains the last draft until Go drains a destroyed node") {
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *ui = scene.engine->get_ui();
	auto *monitor = memnew(SpxListMonitor);
	auto *wrapper = ui->on_create_node(monitor, (int)ESpxUiType::Control);
	REQUIRE(wrapper);
	const GdObj id = wrapper->get_gid();
	monitor->set_size(Size2(220, 160));
	MessageQueue::get_singleton()->flush();
	ui->set_list_state(id, "items", nullptr, Color(), true);
	auto *body = Object::cast_to<SpxListBody>(monitor->get_child(0)->get_child(1));
	body->append_item("");
	auto *editor = list_editor(list_row(body, 0));
	editor->set_text("last draft");
	memdelete(monitor);
	CHECK(ui->get_node(id) == nullptr);
	auto raw = ui->take_list_operations(id, true);
	REQUIRE(raw);
	if (!raw) { return; }
	Array batch = JSON::parse_string(SpxStr(raw));
	SpxAbi::free_return_cstr(raw);
	REQUIRE(batch.size() == 2);
	if (batch.size() == 2) {
		Dictionary last = batch[1];
		CHECK(String(last["text"]) == "last draft");
	}
	CHECK(ui->take_list_operations(id, true) == nullptr);
}

TEST_CASE("[SceneTree][SPX] List monitor respects its width and keeps the delete button clickable") {
	TestSpx::EngineScene scene;
	auto *viewport = memnew(SubViewport);
	viewport->set_size(Size2i(480, 360));
	scene.root->add_child(viewport);
	auto *monitor = memnew(SpxListMonitor);
	viewport->add_child(monitor);
	auto *body = Object::cast_to<SpxListBody>(monitor->get_child(0)->get_child(1));
	REQUIRE(body);
	auto *length = Object::cast_to<Label>(monitor->get_child(0)->get_child(2)->get_child(1));
	REQUIRE(length);
	for (int width : { 100, 120, 220 }) {
		CAPTURE(width);
		monitor->set_size(Size2(width, 160));
		for (int count : { 0, 1, 100, 10000 }) {
			CAPTURE(count);
			PackedStringArray items;
			items.resize(count);
			monitor->set_list_state("items", items, Color(), true);
			MessageQueue::get_singleton()->flush();
			CHECK(monitor->get_size().x == width);
			CHECK(length->get_text().ends_with(itos(count)));
			if (width == 220) {
				CHECK(length->get_text() == "length: " + itos(count));
			}
		}
		auto *row = list_row(body, 0);
		REQUIRE(row);
		list_mouse(row);
		MessageQueue::get_singleton()->flush();
		auto *editor = list_editor(row);
		auto *remove = Object::cast_to<Control>(row->get_child(1)->get_child(1));
		REQUIRE(editor->has_focus());
		CHECK(editor->get_rect().get_end().x <= remove->get_position().x);
		CHECK(editor->get_size().y <= SpxListItem::ROW_HEIGHT - 2);
		list_mouse(remove, MouseButton::LEFT, 0.05f);
		CHECK(length->get_text().ends_with("9999"));
	}
	memdelete(viewport);
}

TEST_CASE("[SceneTree][SPX] List monitor edits and removes rows through its controls") {
	TestSpx::EngineScene scene;
	auto *monitor = memnew(SpxListMonitor);
	auto *viewport = memnew(SubViewport);
	viewport->set_size(Size2i(480, 360));
	scene.root->add_child(viewport);
	viewport->add_child(monitor);
	monitor->set_size(Size2(220, 160));
	MessageQueue::get_singleton()->flush();
	auto *layout = monitor->get_child(0);
	auto *body = Object::cast_to<SpxListBody>(layout->get_child(1));
	auto *footer = layout->get_child(2);
	auto *length = Object::cast_to<Label>(footer->get_child(1));
	REQUIRE(body);
	REQUIRE(length);
	monitor->set_list_state("items", PackedStringArray(), Color(), true);
	auto add = [&]() { list_mouse(Object::cast_to<Control>(footer->get_child(0))); };
	auto press = [&](Key code) {
		Ref<InputEventKey> key;
		key.instantiate();
		key->set_keycode(code);
		key->set_pressed(true);
		monitor->get_viewport()->push_input(key, true);
	};
	add();
	auto *first = list_row(body, 0);
	REQUIRE(first);
	if (!first) { return; }
	CHECK(first->is_selected());
	CHECK(length->get_text() == "length: 1");
	auto *editor = list_editor(first);
	REQUIRE(editor);
	REQUIRE(editor->has_focus());
	editor->set_text("one");
	press(Key::ENTER);
	Array pending = monitor->pending_operations(false);
	CHECK(pending.size() == 2); // Append and submit, without a duplicate blur.
	pending.clear();
	CHECK_FALSE(editor->is_visible());
	CHECK(first->is_selected());
	auto *remove = Object::cast_to<Control>(first->get_child(1)->get_child(1));
	auto *blank = Object::cast_to<Control>(body->get_child(0));
	CHECK(remove->is_visible());
	list_mouse(blank);
	CHECK_FALSE(first->is_selected());
	CHECK_FALSE(remove->is_visible());
	list_mouse(first);
	CHECK(editor->get_text() == "one");
	editor->set_text("edited");
	list_mouse(editor);
	CHECK(editor->has_focus());
	CHECK(first->is_selected());
	list_mouse(blank);
	CHECK_FALSE(editor->is_visible());
	CHECK_FALSE(first->is_selected());
	CHECK_FALSE(remove->is_visible());
	list_mouse(first);
	CHECK(editor->get_text() == "edited");
	CHECK(pending.size() == 1);
	pending.clear();
	editor->set_text("discard");
	press(Key::ESCAPE);
	CHECK(pending.is_empty());
	CHECK_FALSE(editor->is_visible());
	list_mouse(first);
	CHECK(editor->get_text() == "edited");
	editor->set_text("saved");
	editor->release_focus();
	CHECK_FALSE(editor->is_visible());
	add();
	auto *second = list_row(body, 1);
	REQUIRE(second);
	CHECK_FALSE(first->is_selected());
	CHECK(list_editor(second)->has_focus());
	list_editor(second)->set_text("two");
	add();
	REQUIRE(list_row(body, 2));
	list_delete(list_row(body, 2));
	CHECK(length->get_text() == "length: 2");
	CHECK_FALSE(second->is_selected());
	list_mouse(first);
	CHECK(editor->get_text() == "saved");
	list_delete(first);
	CHECK(length->get_text() == "length: 1");
	REQUIRE(list_row(body, 0));
	CHECK(Object::cast_to<Label>(list_row(body, 0)->get_child(0))->get_text() == "1");
	list_row(body, 0)->emit_signal("select_requested", 0);
	CHECK(list_editor(list_row(body, 0))->get_text() == "two");
	list_delete(list_row(body, 0));
	CHECK(length->get_text() == "length: 0");
	CHECK(list_row(body, 0) == nullptr);
}

TEST_CASE("[SceneTree][SPX] List monitor keeps the focused editor during resize and wheel input") {
	TestSpx::EngineScene scene;
	auto *body = memnew(SpxListBody);
	auto *viewport = memnew(SubViewport);
	viewport->set_size(Size2i(480, 360));
	scene.root->add_child(viewport);
	viewport->add_child(body);
	body->set_size(Size2(220, 120));
	PackedStringArray items;
	for (int i = 0; i < 50; ++i) {
		items.push_back(itos(i));
	}
	items.set(0, "one\r\ntwo\nthree\rfour");
	body->set_items(items);
	auto *scroll = Object::cast_to<VScrollBar>(body->get_child(1));
	REQUIRE(scroll);
	auto *first = list_row(body, 0);
	REQUIRE(first);
	list_mouse(first);
	auto *editor = list_editor(first);
	REQUIRE(editor->has_focus());
	CHECK(editor->get_text() == "onetwothreefour");
	auto *outside = memnew(LineEdit);
	viewport->add_child(outside);
	outside->set_position(Vector2(300, 20));
	outside->set_size(Size2(100, 32));
	list_mouse(outside);
	CHECK(outside->has_focus());
	CHECK_FALSE(editor->is_visible());
	CHECK_FALSE(first->is_selected());
	list_mouse(first);
	// Identical data should preserve the reopened editor after an unmodified blur.
	body->set_items(items);
	CHECK(first->is_selected());
	CHECK(editor->has_focus());
	editor->set_text("ONEtwothreefour");
	auto *other = list_row(body, 3);
	REQUIRE(other);
	list_mouse(other);
	CHECK_FALSE(editor->is_visible());
	auto *active = list_editor(other);
	REQUIRE(active->has_focus());
	active->set_text("draft");
	active->set_caret_column(2);
	list_mouse(active, MouseButton::WHEEL_DOWN);
	REQUIRE(scroll->get_value() == 72);
	for (auto size : { Size2(260, 120), Size2(260, 72), Size2(210, 192) }) {
		body->set_size(size);
		MessageQueue::get_singleton()->flush();
		CHECK(list_row(body, 3) == other);
		CHECK(active->has_focus());
		CHECK(active->get_caret_column() == 2);
		CHECK(active->get_text() == "draft");
	}
	list_mouse(active, MouseButton::WHEEL_DOWN);
	CHECK(scroll->get_value() == 144);
	CHECK_FALSE(active->is_visible());
	scroll->set_value(0);
	list_mouse(list_row(body, 0));
	CHECK(list_editor(list_row(body, 0))->get_text() == "ONEtwothreefour");
	list_mouse(list_row(body, 3));
	CHECK(list_editor(list_row(body, 3))->get_text() == "draft");
	list_editor(list_row(body, 3))->set_text("shrunk");
	body->set_size(Size2(220, 48));
	CHECK(list_row(body, 3) == nullptr);
	body->set_size(Size2(220, 120));
	list_mouse(list_row(body, 3));
	CHECK(list_editor(list_row(body, 3))->get_text() == "shrunk");

	scroll->set_value(scroll->get_max());
	auto *last = list_row(body, 49);
	REQUIRE(last);
	list_mouse(last);
	list_editor(last)->set_text("last");
	body->set_size(Size2(220, 240));
	CHECK(scroll->get_value() == 960);
	CHECK(list_row(body, 49) == last);
	CHECK(list_editor(last)->has_focus());
	CHECK(list_editor(last)->get_text() == "last");
}

TEST_CASE("[SceneTree][SPX] List monitor preserves drafts and color across ring reuse") {
	TestSpx::EngineScene scene;
	auto *body = memnew(SpxListBody);
	scene.root->add_child(body);
	body->set_size(Size2(200, 96));
	PackedStringArray items;
	for (int i = 0; i < 25; ++i) {
		items.push_back(itos(i));
	}
	body->set_items(items);
	auto *scroll = Object::cast_to<VScrollBar>(body->get_child(1));
	REQUIRE(scroll);
	auto *row = list_row(body, 1);
	REQUIRE(row);
	row->emit_signal("select_requested", 1);
	auto *editor = list_editor(row);
	editor->set_text("draft");
	const Color green(0, 1, 0);
	body->set_items(items, green);
	body->set_items(items, green);
	scroll->set_value(24);
	CHECK(editor->is_visible());
	CHECK(editor->get_text() == "draft");
	scroll->set_value(48);
	CHECK_FALSE(editor->is_visible());
	CHECK(row->get_item_index() == 6);
	CHECK_FALSE(row->is_selected());
	auto *panel = Object::cast_to<Control>(row->get_child(1));
	Ref<StyleBoxFlat> style = panel->get_theme_stylebox("panel");
	REQUIRE(style.is_valid());
	CHECK(style->get_bg_color() == green);
	row->emit_signal("select_requested", 6);
	CHECK(editor->get_text() == "6");
	scroll->set_value(0);
	REQUIRE(list_row(body, 1));
	list_row(body, 1)->emit_signal("select_requested", 1);
	CHECK(list_editor(list_row(body, 1))->get_text() == "draft");
	body->append_item("");
	CHECK(scroll->get_value() == scroll->get_max() - scroll->get_page());
	REQUIRE(list_row(body, 25));
	CHECK(list_editor(list_row(body, 25))->has_focus());
	list_row(body, 25)->on_delete_pressed();
	CHECK(scroll->get_max() == 600);
	CHECK(scroll->get_value() == 504);
}

class ListMonitor : public SpxListMonitor {
public:
	using SpxListMonitor::gui_input;
};

TEST_CASE("[SceneTree][SPX] List monitor scrolls long lists and clears stale content") {
	TestSpx::EngineScene scene;
	SpxUiMgr *ui = scene.engine->get_ui();
	ListMonitor *monitor = memnew(ListMonitor);
	SpxUi *wrapper = ui->on_create_node(monitor, (int)ESpxUiType::Control);
	REQUIRE(wrapper != nullptr);
	monitor->set_size(Size2(200, 144));
	auto bars = monitor->find_children("*", "VScrollBar", true, false);
	REQUIRE(bars.size() == 1);
	if (bars.size() != 1) {
		return;
	}
	VScrollBar *scroll = Object::cast_to<VScrollBar>((Object *)bars[0]);
	auto *body = scroll ? Object::cast_to<SpxListBody>(scroll->get_parent()) : nullptr;
	REQUIRE(body != nullptr);
	if (!body) {
		return;
	}
	ui->set_list_items(wrapper->get_gid(), "", nullptr, Color());
	MessageQueue::get_singleton()->flush();
	const float header_height = body->get_position().y;
	CHECK(header_height >= 22);
	GdString values[10] = { "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten" };
	GdArrayInfo array = {};
	array.type = GD_ARRAY_TYPE_STRING;
	array.size = 10;
	array.data = values;
	ui->set_list_items(wrapper->get_gid(), "items", &array, Color(1, 0, 0));
	MessageQueue::get_singleton()->flush();
	CHECK(scroll->is_visible());
	CHECK(scroll->get_max() == 240);
	const double page = scroll->get_page();
	CHECK(page == body->get_size().y);
	CHECK(page > 0);
	monitor->set_size(Size2(100, 144));
	ui->set_list_items(wrapper->get_gid(), "items discovered in a long list", &array, Color(1, 0, 0));
	MessageQueue::get_singleton()->flush();
	CHECK(body->get_position().y > header_height);
	CHECK(scroll->get_page() < page);
	// The headless theme can give the scrollbar a zero minimum height.
	scroll->set_custom_minimum_size(Size2(0, 20));
	const float min_height = scroll->get_combined_minimum_size().y;
	for (float height : { min_height - 1, min_height, 0.0f }) {
		body->set_size(Size2(100, height));
		CHECK(scroll->get_page() == height);
		CHECK_FALSE(scroll->is_visible());
	}
	monitor->set_size(Size2(200, 144));
	ui->set_list_items(wrapper->get_gid(), "items", &array, Color(1, 0, 0));
	ui->set_list_items(wrapper->get_gid(), "items", &array, Color(1, 0, 0));
	MessageQueue::get_singleton()->flush();
	// Malformed bridge arrays must leave the current list intact.
	for (GdArrayInfo invalid : { GdArrayInfo{ 10, GD_ARRAY_TYPE_INT64, values },
				 GdArrayInfo{ -1, GD_ARRAY_TYPE_STRING, values },
				 GdArrayInfo{ 10, GD_ARRAY_TYPE_STRING, nullptr } }) {
		ERR_PRINT_OFF;
		ui->set_list_items(wrapper->get_gid(), "invalid", &invalid, Color());
		ERR_PRINT_ON;
		CHECK(scroll->is_visible());
		CHECK(scroll->get_max() == 240);
	}
	MessageQueue::get_singleton()->flush();
	Ref<InputEventMouseButton> wheel;
	wheel.instantiate();
	wheel->set_button_index(MouseButton::WHEEL_DOWN);
	wheel->set_pressed(true);
	body->gui_input(wheel);
	CHECK(scroll->get_value() == 72);
	wheel->set_pressed(false);
	body->gui_input(wheel);
	wheel->set_button_index(MouseButton::LEFT);
	wheel->set_pressed(true);
	body->gui_input(wheel);
	MessageQueue::get_singleton()->flush();
	wheel->set_button_index(MouseButton::WHEEL_UP);
	body->gui_input(wheel);
	CHECK(scroll->get_value() == 0);
	Ref<InputEventPanGesture> pan;
	pan.instantiate();
	pan->set_delta(Vector2(0, 1));
	body->gui_input(pan);
	CHECK(scroll->get_value() == 24);
	Ref<InputEventScreenDrag> drag;
	drag.instantiate();
	drag->set_relative(Vector2(0, 8));
	body->gui_input(drag);
	CHECK(scroll->get_value() == 16);
	GdArrayInfo empty = {};
	empty.type = GD_ARRAY_TYPE_STRING;
	ui->set_list_items(wrapper->get_gid(), "empty array", &empty, Color(0, 1, 0));
	CHECK_FALSE(scroll->is_visible());
	CHECK(scroll->get_value() == 0);
	CHECK(scroll->get_max() == scroll->get_page());
	ui->set_list_items(wrapper->get_gid(), "items", &array, Color(1, 0, 0));
	CHECK(scroll->is_visible());
	ui->set_list_items(wrapper->get_gid(), "empty", nullptr, Color(0, 1, 0));
	CHECK_FALSE(scroll->is_visible());
	CHECK(scroll->get_value() == 0);
	CHECK(scroll->get_max() == scroll->get_page());
	MessageQueue::get_singleton()->flush();
}

TEST_CASE("[SceneTree][SPX] Authored UI scenes forward clicks and invalidate destroyed bindings") {
	TestSpx::TempDirectory files("spx_authored_ui");
	files.write("button.tscn", "[gd_scene format=3]\n[node name=\"Button\" type=\"Button\"]\ntext = \"Authored\"\n");
	files.write("control.tscn", "[gd_scene format=3]\n[node name=\"Root\" type=\"Control\"]\n");
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *ui = scene.engine->get_ui();
	static GdObj clicked, destroyed;
	clicked = 0;
	destroyed = 0;
	scene.engine->get_callbacks()->func_on_ui_clicked = [](GdObj id) { clicked = id; };
	scene.engine->get_callbacks()->func_on_ui_destroyed = [](GdObj id) { destroyed = id; };
	const auto path = files.file("button.tscn").utf8();
	GdObj id = ui->create_node(path.get_data());
	REQUIRE(id != 0);
	auto *button = ui->get_node(id)->get_button();
	REQUIRE(button);
	CHECK(button->get_text() == "Authored");
	button->emit_signal("pressed");
	CHECK(clicked == id);
	memdelete(button);
	CHECK(destroyed == id);
	CHECK(ui->get_node(id) == nullptr);
	const auto control_path = files.file("control.tscn").utf8();
	GdObj control = ui->create_node(control_path.get_data());
	REQUIRE(control != 0);
	CHECK(ui->get_type(control) == (GdInt)ESpxUiType::Control);
	CHECK(ui->create_node("") == 0);
}

struct BindingExitProbe : Object {
	bool exited = false;

	void on_exit(Node *p_binding) {
		exited = true;
		CHECK_FALSE(p_binding->is_queued_for_deletion());
	}
};

TEST_CASE("[SceneTree][SPX] UI deletion notifies once without queuing the dying binding") {
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *ui = scene.engine->get_ui();
	const GdObj id = ui->create_button("", "Delete");
	Button *button = ui->get_node(id)->get_button();
	Node *binding = button->get_child(0, true);
	REQUIRE(Object::cast_to<SpxUiBinding>(binding) != nullptr);
	const ObjectID binding_id = binding->get_instance_id();
	const ObjectID button_id = button->get_instance_id();
	static int notifications;
	notifications = 0;
	scene.engine->get_callbacks()->func_on_ui_destroyed = [](GdObj) { ++notifications; };
	BindingExitProbe probe;
	binding->connect(SNAME("tree_exiting"), callable_mp(&probe, &BindingExitProbe::on_exit).bind(binding));

	SUBCASE("Binding alone") {
		memdelete(binding);
		CHECK(ObjectDB::get_instance(button_id) == button);
		CHECK_FALSE(button->is_queued_for_deletion());
	}
	SUBCASE("Control through destroy_node") {
		CHECK(ui->destroy_node(id));
		CHECK(button->is_queued_for_deletion());
		CHECK_FALSE(binding->is_queued_for_deletion());
		SceneTree::get_singleton()->process(0);
		CHECK(ObjectDB::get_instance(button_id) == nullptr);
	}
	CHECK(probe.exited);
	CHECK(ObjectDB::get_instance(binding_id) == nullptr);
	CHECK(ui->get_node(id) == nullptr);
	CHECK(notifications == 1);
}

TEST_CASE("[SceneTree][SPX] UI reset reclaims nested and repeated bindings through the old canvas") {
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *ui = scene.engine->get_ui();
	scene.engine->restart();
	static GdObj notified[3];
	static int count;
	scene.engine->get_callbacks()->func_on_ui_destroyed = [](GdObj p_id) {
		if (count < 3) {
			notified[count] = p_id;
		}
		++count;
	};

	for (int cycle = 0; cycle < 3; ++cycle) {
		count = 0;
		Control *parent = memnew(Control);
		SpxUi *wrapper = ui->on_create_node(parent, (int)ESpxUiType::Control);
		REQUIRE(wrapper != nullptr);
		Node *canvas = parent->get_parent();
		Node *panel = memnew(Control);
		panel->set_name("Panel");
		parent->add_child(panel);
		Button *button = memnew(Button);
		button->set_name("Choice");
		panel->add_child(button);
		const GdObj root = wrapper->get_gid();
		const GdObj first = ui->bind_node(root, "Panel/Choice");
		const GdObj second = ui->bind_node(root, "Panel/Choice");
		REQUIRE(first != NULL_OBJECT_ID);
		REQUIRE(second != NULL_OBJECT_ID);
		REQUIRE(button->get_child_count(true) == 2);
		Node *bindings[] = { parent->get_child(-1, true), button->get_child(0, true), button->get_child(1, true) };
		Vector<ObjectID> old_ids;
		for (Node *binding : bindings) {
			REQUIRE(Object::cast_to<SpxUiBinding>(binding) != nullptr);
			old_ids.push_back(binding->get_instance_id());
		}
		old_ids.push_back(canvas->get_instance_id());
		old_ids.push_back(parent->get_instance_id());
		old_ids.push_back(panel->get_instance_id());
		old_ids.push_back(button->get_instance_id());

		scene.engine->on_reset(73);
		REQUIRE(count == 3);
		CHECK(notified[0] == root);
		CHECK(notified[1] == first);
		CHECK(notified[2] == second);
		for (GdObj id : notified) {
			CHECK(ui->get_node(id) == nullptr);
		}
		CHECK(canvas->get_parent() == nullptr);
		CHECK(canvas->is_queued_for_deletion());
		CHECK_FALSE(parent->is_queued_for_deletion());
		CHECK_FALSE(button->is_queued_for_deletion());
		for (Node *binding : bindings) {
			CHECK_FALSE(binding->is_queued_for_deletion());
		}
		scene.engine->restart();
		SceneTree::get_singleton()->process(0.0);
		for (ObjectID id : old_ids) {
			CHECK(ObjectDB::get_instance(id) == nullptr);
		}
		CHECK(count == 3);
	}
}

TEST_CASE("[SceneTree][SPX] UI reset tolerates control deletion from its destruction callback") {
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *ui = scene.engine->get_ui();
	const GdObj id = ui->create_button("", "Before reset");
	SpxUi *wrapper = ui->get_node(id);
	REQUIRE(wrapper != nullptr);
	if (wrapper == nullptr) {
		return;
	}
	static Button *reset_button;
	reset_button = wrapper->get_button();
	REQUIRE(reset_button != nullptr);
	if (reset_button == nullptr) {
		return;
	}
	const ObjectID button_id = reset_button->get_instance_id();
	static int clicks, destructions;
	static GdObj destroyed;
	clicks = destructions = 0;
	destroyed = 0;
	scene.engine->get_callbacks()->func_on_ui_clicked = [](GdObj) { clicks++; };
	scene.engine->get_callbacks()->func_on_ui_destroyed = [](GdObj p_id) {
		destructions++;
		destroyed = p_id;
		if (reset_button != nullptr) {
			Button *button = reset_button;
			reset_button = nullptr;
			// User cleanup can emit a final signal and free the control.
			button->emit_signal("pressed");
			memdelete(button);
		}
	};
	ui->on_reset(0);
	CHECK(destructions == 1);
	CHECK(destroyed == id);
	CHECK(clicks == 0);
	CHECK(ui->get_node(id) == nullptr);
	CHECK(ObjectDB::get_instance(button_id) == nullptr);

	const GdObj replacement = ui->create_button("", "After reset");
	SpxUi *new_wrapper = ui->get_node(replacement);
	REQUIRE(new_wrapper != nullptr);
	if (new_wrapper == nullptr) {
		return;
	}
	Button *new_button = new_wrapper->get_button();
	REQUIRE(new_button != nullptr);
	if (new_button == nullptr) {
		return;
	}
	new_button->emit_signal("pressed");
	CHECK(clicks == 1);
	CHECK(destructions == 1);
}

TEST_CASE("[SceneTree][SPX] UI scene creation releases incompatible roots and preserves typed defaults") {
	TestSpx::TempDirectory files("spx_ui_scene_types");
	files.write("node.tscn", "[gd_scene format=3]\n[node name=\"Root\" type=\"Node\"]\n[node name=\"Child\" type=\"Node\" parent=\".\"]\n");
	files.write("label.tscn", "[gd_scene format=3]\n[node name=\"Root\" type=\"Label\"]\ntext = \"Authored\"\n");
	files.write("toggle.tscn", "[gd_scene format=3]\n[node name=\"Root\" type=\"CheckButton\"]\nbutton_pressed = true\ntext = \"Choice\"\n");
	TestSpx::EngineScene scene;
	auto *ui = scene.engine->get_ui();
	const int orphans = orphan_node_count();
	const auto node_path = files.file("node.tscn").utf8();
	CHECK(ui->create_node(node_path.get_data()) == NULL_OBJECT_ID);
	CHECK(orphan_node_count() == orphans);

	const auto label_path = files.file("label.tscn").utf8();
	const GdObj button = ui->create_button(label_path.get_data(), "Fallback");
	REQUIRE(button != NULL_OBJECT_ID);
	CHECK(ui->get_node(button)->get_button() != nullptr);
	CHECK(TestSpx::take_string(ui->get_text(button)) == "Fallback");
	CHECK(orphan_node_count() == orphans);

	const GdObj label = ui->create_label(label_path.get_data(), "Updated");
	REQUIRE(label != NULL_OBJECT_ID);
	CHECK(ui->get_node(label)->get_label()->get_name() == "Root");
	CHECK(TestSpx::take_string(ui->get_text(label)) == "Updated");
	const auto toggle_path = files.file("toggle.tscn").utf8();
	const GdObj toggle = ui->create_toggle(toggle_path.get_data(), false);
	REQUIRE(toggle != NULL_OBJECT_ID);
	CHECK_FALSE(ui->get_node(toggle)->get_toggle()->is_pressed());
	CHECK(TestSpx::take_string(ui->get_text(toggle)) == "Choice");

	const auto missing_path = files.file("missing.tscn").utf8();
	ERR_PRINT_OFF;
	CHECK(ui->create_node(missing_path.get_data()) == NULL_OBJECT_ID);
	ERR_PRINT_ON;
	CHECK(orphan_node_count() == orphans);

	// A valid resource can still contain no scene root to instantiate.
	Ref<PackedScene> empty_scene;
	empty_scene.instantiate();
	const String empty_path = "res://spx_empty_ui_scene.tscn";
	empty_scene->set_path(empty_path);
	const auto encoded_empty_path = empty_path.utf8();
	const int children = scene.root->get_child_count(true);
	ERR_PRINT_OFF;
	CHECK(ui->create_node(encoded_empty_path.get_data()) == NULL_OBJECT_ID);
	ERR_PRINT_ON;
	CHECK(orphan_node_count() == orphans);
	CHECK(scene.root->get_child_count(true) == children);
	CHECK(TestSpx::take_string(ui->get_text(button)) == "Fallback");
}

TEST_CASE("[SceneTree][SPX] UI texture bindings share resources across images buttons and toggles") {
	TestSpx::EngineScene scene;
	auto *ui = scene.engine->get_ui();
	auto image = Image::create_empty(4, 4, false, Image::FORMAT_RGBA8);
	image->fill(Color(1, 0, 0));
	Ref<ImageTexture> texture = ImageTexture::create_from_image(image);
	const String path = "res://spx_ui_texture_test.tres";
	texture->set_path(path);
	texture->set_name("icon");
	const auto text = path.utf8();
	GdObj ids[] = { ui->create_image(""), ui->create_button("", ""), ui->create_toggle("", false) };
	for (GdObj id : ids) {
		ui->set_texture(id, text.get_data());
		CHECK(TestSpx::take_string(ui->get_texture(id)) == "icon");
	}
	CHECK(ui->get_node(ids[0])->get_image()->get_texture() == texture);
	CHECK(ui->get_node(ids[1])->get_button()->get_button_icon() == texture);
	CHECK(ui->get_node(ids[2])->get_toggle()->get_button_icon() == texture);
	ERR_PRINT_OFF;
	ui->set_texture(ids[0], "res://spx_missing_icon.png");
	ui->set_text(ids[0], "unsupported");
	CHECK(TestSpx::take_string(ui->get_text(ids[0])).is_empty());
	const GdObj label = ui->create_label("", "keep text");
	ui->set_texture(label, text.get_data());
	CHECK(ui->get_texture(label) == nullptr);
	ERR_PRINT_ON;
	CHECK(ui->get_node(ids[0])->get_image()->get_texture() == texture);
	CHECK(TestSpx::take_string(ui->get_text(label)) == "keep text");
}

TEST_CASE("[SceneTree][SPX] Stale UI handles cannot mutate surviving controls") {
	TestSpx::EngineScene scene(TestSpx::EngineScene::FULL_RUNTIME);
	auto *ui = scene.engine->get_ui();
	const GdObj stale = ui->create_label("", "removed");
	Control *removed = ui->get_node(stale)->get_control();
	REQUIRE(ui->destroy_node(stale));
	memdelete(removed);
	REQUIRE(ui->get_node(stale) == nullptr);
	const GdObj live = ui->create_label("", "unchanged");
	ui->set_position(live, Vector2(12, 34));
	ui->set_color(live, Color(0.2, 0.4, 0.6));
	ERR_PRINT_OFF;
	ui->set_text(stale, "changed");
	ui->set_texture(stale, "missing.png");
	ui->set_rect(stale, Rect2(1, 2, 3, 4));
	ui->set_color(stale, Color(1, 0, 0));
	ui->set_font_size(stale, 72);
	set_monitor_fonts(ui, stale, { "default" });
	ui->set_visible(stale, false);
	ui->set_interactable(stale, false);
	ui->set_layout_direction(stale, Control::LAYOUT_DIRECTION_RTL);
	ui->set_layout_mode(stale, Control::LAYOUT_MODE_ANCHORS);
	ui->set_anchors_preset(stale, Control::PRESET_FULL_RECT);
	ui->set_scale(stale, Vector2(3, 4));
	ui->set_position(stale, Vector2(50, 60));
	ui->set_size(stale, Vector2(70, 80));
	ui->set_global_position(stale, Vector2(90, 100));
	ui->set_rotation(stale, 2);
	ui->set_flip(stale, true, true);
	ui->set_range(stale, 0, 100, 1, 50);
	ui->set_list_items(stale, "items", nullptr, Color());
	ui->set_list_state(stale, "items", nullptr, Color(), true);
	CHECK(ui->take_list_operations(live, true) == nullptr);
	CHECK(ui->get_type(stale) == 0);
	CHECK(ui->get_text(stale) == nullptr);
	CHECK(ui->get_texture(stale) == nullptr);
	CHECK(ui->set_text_max_width(stale, "wrapped", 100) == 0);
	CHECK(Rect2(ui->get_rect(stale)) == Rect2());
	CHECK(Color(ui->get_color(stale)) == Color(GdColor()));
	CHECK(ui->get_font_size(stale) == 0);
	CHECK_FALSE(ui->get_visible(stale));
	CHECK_FALSE(ui->get_interactable(stale));
	CHECK(ui->get_layout_direction(stale) == 0);
	CHECK(ui->get_layout_mode(stale) == 0);
	CHECK(ui->get_anchors_preset(stale) == 0);
	CHECK(Vector2(ui->get_scale(stale)) == Vector2());
	CHECK(Vector2(ui->get_canvas_scale(stale)) == Vector2());
	CHECK(Vector2(ui->get_position(stale)) == Vector2());
	CHECK(Vector2(ui->get_size(stale)) == Vector2());
	CHECK(Vector2(ui->get_global_position(stale)) == Vector2());
	CHECK(ui->get_rotation(stale) == 0);
	CHECK_FALSE(ui->get_flip(stale, false));
	CHECK(ui->get_range_value(stale) == 0);
	ui->set_list_items(live, "wrong type", nullptr, Color());
	ui->set_range(live, 0, 100, 1, 50);
	CHECK(ui->get_range_value(live) == 0);
	ui->set_flip(live, true, true);
	CHECK_FALSE(ui->get_flip(live, true));
	CHECK(ui->set_text_max_width(ui->create_image(""), "wrong type", 100) == 0);
	ERR_PRINT_ON;
	CHECK(TestSpx::take_string(ui->get_text(live)) == "unchanged");
	CHECK(Vector2(ui->get_position(live)) == Vector2(12, 34));
	CHECK(Color(ui->get_color(live)) == Color(0.2, 0.4, 0.6));
	CHECK(ui->get_visible(live));
}

TEST_CASE("[SceneTree][SPX] Detached UI wrappers reject property access and mismatched types") {
	TestSpx::EngineScene scene;
	auto *ui = scene.engine->get_ui();
	const GdObj id = ui->create_button("", "keep");
	SpxUi *wrapper = ui->get_node(id);
	Control *button = wrapper->get_control();
	const Ref<Theme> theme = button->get_theme();
	wrapper->detach_control_binding();
	ERR_PRINT_OFF;
	set_monitor_fonts(ui, id, { "default" });
	wrapper->queue_free();
	wrapper->set_rect(Rect2(1, 2, 3, 4));
	wrapper->set_color(Color(1, 0, 0));
	wrapper->set_font_size(24);
	wrapper->set_visible(true);
	wrapper->set_layout_mode(Control::LAYOUT_MODE_ANCHORS);
	CHECK(Rect2(wrapper->get_rect()) == Rect2());
	CHECK(Color(wrapper->get_color()) == Color(GdColor()));
	CHECK(wrapper->get_font_size() == 0);
	CHECK_FALSE(wrapper->get_visible());
	CHECK(wrapper->get_layout_mode() == 0);
	CHECK(wrapper->get_anchors_preset() == 0);
	CHECK(wrapper->set_control_item(nullptr, nullptr) == ERR_INVALID_PARAMETER);
	CHECK(wrapper->get_label() == nullptr);
	CHECK(wrapper->get_image() == nullptr);
	CHECK(wrapper->get_toggle() == nullptr);
	CHECK(wrapper->get_input() == nullptr);
	CHECK(wrapper->get_slider() == nullptr);
	wrapper->set_type((int)ESpxUiType::Label);
	CHECK(wrapper->get_button() == nullptr);
	CHECK(wrapper->set_text_max_width("detached", 100) == 0);
	ERR_PRINT_ON;
	CHECK(button->get_theme() == theme);
	CHECK_FALSE(wrapper->owns_binding(ObjectID()));
}

TEST_CASE("[SceneTree][SPX] UI teardown tolerates a detached canvas and repeated shutdown") {
	TestSpx::EngineScene scene;
	auto *ui = scene.engine->get_ui();
	const GdObj id = ui->create_button("", "kept until canvas deletion");
	Control *button = ui->get_node(id)->get_control();
	Node *canvas = button->get_parent();
	REQUIRE(canvas != nullptr);
	const ObjectID button_id = button->get_instance_id();
	canvas->get_parent()->remove_child(canvas);
	ui->on_destroy();
	CHECK(ui->get_node(id) == nullptr);
	CHECK_FALSE(canvas->is_queued_for_deletion());
	CHECK(button->get_parent() == canvas);
	CHECK_FALSE(button->is_queued_for_deletion());
	ui->on_destroy();
	CHECK(ui->get_node(id) == nullptr);
	memdelete(canvas);
	CHECK(ObjectDB::get_instance(button_id) == nullptr);
}

} // namespace TestSpxUiMgr

#endif // TEST_SPX_UI_MGR_H
