/**************************************************************************/
/*  spx_ui_mgr.cpp                                                        */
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

#include "spx_ui_mgr.h"
#include "spx_abi.h"
#include "core/io/json.h"
#include "core/string/string_builder.h"

#include "scene/main/canvas_layer.h"
#include "scene/resources/packed_scene.h"
#include "scene/resources/theme.h"

#include "spx.h"
#include "spx_list_monitor.h"
#include "spx_object_access.h"
#include "spx_res_mgr.h"
#include "spx_say_bubble.h"
#include "spx_sprite_mgr.h"

#define SPX_CALLBACK SpxEngine::get_singleton()->get_callbacks()

// Checked main-thread lookup with each API's existing default return value.
#define SPX_REQUIRE_UI_VOID() \
	SPX_UI_LOOKUP_VOID(obj, __func__)

#define SPX_REQUIRE_UI_RETURN(VALUE) \
	SPX_UI_LOOKUP_RETURN(obj, __func__, VALUE)

Control *SpxUiMgr::create_control(GdString path) {
	const String path_str = SpxStr(path);
	if (path_str.is_empty()) {
		return nullptr;
	}
	Ref<PackedScene> scene = ResourceLoader::load(path_str);
	if (scene.is_null()) {
		print_error("Failed to load UI scene " + path_str);
		return nullptr;
	}
	Node *root = scene->instantiate();
	Control *control = Object::cast_to<Control>(root);
	if (control == nullptr) {
		if (root != nullptr) {
			memdelete(root);
		}
		print_error("UI scene root must be a Control: " + path_str);
	}
	return control;
}

void SpxUiMgr::_clear_nodes(bool emit_destroyed, bool queue_controls) {
	Vector<SpxUi *> nodes;
	for (const auto &entry : id_objects) {
		nodes.push_back(entry.value);
	}
	id_objects.clear();
	list_queues.clear();

	for (SpxUi *node : nodes) {
		if (node == nullptr) {
			continue;
		}

		if (emit_destroyed) {
			SPX_CALLBACK->func_on_ui_destroyed(node->get_gid());
		}

		Control *control = node->get_control_item();
		node->detach_control_binding();
		if (control != nullptr) {
			if (queue_controls) {
				control->queue_free();
			}
		}

		memdelete(node);
	}
}

void SpxUiMgr::_create_canvas_layer() {
	canvas_layer = memnew(CanvasLayer);
	canvas_layer->set_name("SpxUiMgr");
	get_spx_root()->add_child(canvas_layer);
}

void SpxUiMgr::_release_canvas_layer() {
	if (canvas_layer == nullptr) {
		return;
	}
	if (canvas_layer->get_parent() != nullptr) {
		canvas_layer->get_parent()->remove_child(canvas_layer);
	}
	canvas_layer->queue_free();
	canvas_layer = nullptr;
}

void SpxUiMgr::on_spx_ui_clicked(GdObj p_gid, ObjectID p_binding_id) {
	SpxUi *node = get_node(p_gid);
	if (node == nullptr || !node->owns_binding(p_binding_id)) {
		return;
	}
	SPX_CALLBACK->func_on_ui_clicked(p_gid);
}

void SpxUiMgr::on_spx_ui_destroyed(GdObj p_gid, ObjectID p_binding_id) {
	if (!Spx::is_initialized()) {
		return;
	}

	SpxUi *node = get_node(p_gid);
	if (node == nullptr || !node->owns_binding(p_binding_id)) {
		return;
	}

	const Array *pending = list_queues.getptr(p_gid);
	if (pending && pending->is_empty()) {
		list_queues.erase(p_gid);
	}
	if (id_objects.erase(p_gid)) {
		SPX_CALLBACK->func_on_ui_destroyed(p_gid);
	}
	node->detach_control_binding(p_binding_id);
	memdelete(node);
}

void SpxUiMgr::on_awake() {
	_create_canvas_layer();
}

void SpxUiMgr::on_destroy() {
	_clear_nodes(false, false);
	_release_canvas_layer();
}

void SpxUiMgr::on_reset(int reset_code) {
	_clear_nodes(true, true);
	_release_canvas_layer();
	_create_canvas_layer();
}

SpxUi *SpxUiMgr::on_create_node(Control *control, GdInt type, bool is_attach) {
	if (control == nullptr) {
		return nullptr;
	}
	SpxUi *node = memnew(SpxUi);
	if (is_attach) {
		canvas_layer->add_child(control);
	}
	node->set_type(type);
	node->set_gid(get_unique_id());
	if (node->set_control_item(control, this) != OK) {
		if (is_attach) {
			canvas_layer->remove_child(control);
			memdelete(control);
		}
		memdelete(node);
		return nullptr;
	}
	id_objects[node->get_gid()] = node;
	if (auto *monitor = Object::cast_to<SpxListMonitor>(control)) {
		list_queues.insert(node->get_gid(), monitor->pending_operations(false));
	}
	SPX_CALLBACK->func_on_ui_ready(node->get_gid());
	return node;
}

SpxUi *SpxUiMgr::get_node(GdObj obj) {
	if (id_objects.has(obj)) {
		return id_objects[obj];
	}
	return nullptr;
}

ESpxUiType SpxUiMgr::get_node_type(Node *obj) {
	if (obj == nullptr) {
		return ESpxUiType::None;
	}

	if (Object::cast_to<SpxLabel>(obj)) {
		return ESpxUiType::Label;
	}

	// CheckButton derives from Button, so identify the more specific type first.
	if (Object::cast_to<SpxToggle>(obj)) {
		return ESpxUiType::Toggle;
	}

	if (Object::cast_to<SpxImage>(obj)) {
		return ESpxUiType::Image;
	}

	if (Object::cast_to<SpxButton>(obj)) {
		return ESpxUiType::Button;
	}

	if (Object::cast_to<SpxInput>(obj)) {
		return ESpxUiType::Input;
	}

	if (Object::cast_to<SpxSlider>(obj)) {
		return ESpxUiType::Slider;
	}

	if (Object::cast_to<SpxSayBubble>(obj)) {
		return ESpxUiType::Control;
	}

	if (Object::cast_to<SpxControl>(obj)) {
		return ESpxUiType::Control;
	}
	return ESpxUiType::None;
}

GdObj SpxUiMgr::bind_node(GdObj obj, GdString rel_path) {
	auto parent_node = get_node(obj);
	if (parent_node == nullptr) {
		print_line("bind_node error :can not find a node ", obj);
		return NULL_OBJECT_ID;
	}

	Control *parent_control = parent_node->get_control_item();
	if (parent_control == nullptr) {
		print_line("bind_node error : parent node was destroyed ", obj);
		return NULL_OBJECT_ID;
	}

	auto path = SpxStr(rel_path);
	if (!parent_control->has_node(path)) {
		print_line("bind_node error :can not find a child node ", obj, path);
		return NULL_OBJECT_ID;
	}

	auto child = parent_control->get_node(path);
	auto type = get_node_type(child);
	if (type == ESpxUiType::None) {
		print_line("bind_node error : unknown type ", obj, path);
		return NULL_OBJECT_ID;
	}

	auto node = on_create_node((Control *)child, (GdInt)type, false);
	if (node == nullptr) {
		return NULL_OBJECT_ID;
	}
	return node->get_gid();
}

#define CREATE_UI_NODE(TYPE)                                      \
	Control *loaded = create_control(path);                       \
	Spx##TYPE *control = Object::cast_to<Spx##TYPE>(loaded);      \
	if (control == nullptr) {                                     \
		if (loaded != nullptr) {                                  \
			memdelete(loaded);                                    \
		}                                                         \
		control = memnew(Spx##TYPE);                              \
	}                                                             \
	auto node = on_create_node(control, (GdInt)ESpxUiType::TYPE); \
	if (node == nullptr) {                                        \
		return NULL_OBJECT_ID;                                    \
	}

GdObj SpxUiMgr::create_node(GdString path) {
	auto control = create_control(path);
	if (control == nullptr) {
		print_error("Failed to create node " + SpxStr(path));
		return NULL_OBJECT_ID;
	}
	auto type = get_node_type(control);
	auto node = on_create_node(control, (GdInt)type);
	if (node == nullptr) {
		return NULL_OBJECT_ID;
	}
	return node->get_gid();
}

GdObj SpxUiMgr::create_button(GdString path, GdString text) {
	CREATE_UI_NODE(Button)
	control->set_text(SpxStr(text));
	return node->get_gid();
}

GdObj SpxUiMgr::create_label(GdString path, GdString text) {
	CREATE_UI_NODE(Label)
	control->set_text(SpxStr(text));
	return node->get_gid();
}

GdObj SpxUiMgr::create_image(GdString path) {
	CREATE_UI_NODE(Image)
	return node->get_gid();
}

GdObj SpxUiMgr::create_toggle(GdString path, GdBool value) {
	CREATE_UI_NODE(Toggle)
	control->set_pressed_no_signal(value);
	return node->get_gid();
}

GdObj SpxUiMgr::create_slider(GdString path, GdFloat value) {
	CREATE_UI_NODE(Slider)
	control->set_value(value);
	return node->get_gid();
}

GdObj SpxUiMgr::create_input(GdString path, GdString text) {
	CREATE_UI_NODE(Input)
	control->set_text(SpxStr(text));
	return node->get_gid();
}

GdBool SpxUiMgr::destroy_node(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(false)
	node->queue_free();
	return true;
}

GdInt SpxUiMgr::get_type(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(0)
	return node->get_type();
}

void SpxUiMgr::set_text(GdObj obj, GdString text) {
	SPX_REQUIRE_UI_VOID()
	node->set_text(text);
}

GdFloat SpxUiMgr::set_text_max_width(GdObj obj, GdString text, GdFloat max_width) {
	SPX_REQUIRE_UI_RETURN(0)
	return node->set_text_max_width(text, max_width);
}

void SpxUiMgr::set_say_bubble_text(GdObj obj, GdObj speaker, GdInt style, GdString text,
		GdInt speech_sequence) {
	SPX_REQUIRE_UI_VOID()
	ERR_FAIL_COND(style != 1 && style != 2);
	SpxSprite *sprite = SpxEngine::get_singleton()->get_sprite()->get_sprite(speaker);
	ERR_FAIL_NULL(sprite);
	SpxSayBubble *bubble = Object::cast_to<SpxSayBubble>(node->get_control_item());
	ERR_FAIL_NULL_MSG(bubble, "The UI node is not an SpxSayBubble.");
	bubble->set_speech(sprite, style == 2, SpxStr(text), speech_sequence);
}

static void update_list(SpxListMonitor *monitor, GdString label, GdArray items, GdColor color, bool reset, bool editable) {
	ERR_FAIL_NULL(monitor);
	PackedStringArray values;
	if (items != nullptr) {
		ERR_FAIL_COND(items->type != GD_ARRAY_TYPE_STRING || items->size < 0);
		ERR_FAIL_COND(items->size > 0 && items->data == nullptr);
		values.resize(items->size);
		for (int i = 0; i < items->size; i++) {
			values.set(i, SpxStr(*SpxAbi::get_array<GdString>(items, i)));
		}
	}
	if (reset) {
		monitor->set_list_state(SpxStr(label), values, color, editable);
	} else {
		monitor->set_items(SpxStr(label), values, color);
	}
}

void SpxUiMgr::set_list_items(GdObj obj, GdString label, GdArray items, GdColor color) {
	SPX_REQUIRE_UI_VOID();
	update_list(Object::cast_to<SpxListMonitor>(node->get_control()), label, items, color, false, false);
}

void SpxUiMgr::set_list_state(GdObj obj, GdString label, GdArray items, GdColor color, GdBool editable) {
	SPX_REQUIRE_UI_VOID();
	update_list(Object::cast_to<SpxListMonitor>(node->get_control()), label, items, color, true, editable);
}

GdString SpxUiMgr::take_list_operations(GdObj obj, GdBool finish_edit) {
	ERR_FAIL_COND_V(!Thread::is_main_thread(), nullptr);
	// On reset the editor is still live. On shutdown the scene may have
	// already exited, leaving only the operations committed during tree exit.
	if (finish_edit) {
		SpxUi *node = get_node(obj);
		if (node) {
			if (auto *monitor = Object::cast_to<SpxListMonitor>(node->get_control())) {
				monitor->pending_operations(true);
			}
		}
	}
	return drain_list_operations(obj, SpxAbi::to_return_cstr);
}

// Godot emits \v and some unescaped C0 characters which Go's JSON decoder
// rejects. Skip complete escape pairs so literal backslashes stay literal.
static String stringify_list_operations(const Array &operations) {
	const String json = JSON::stringify(operations);
	StringBuilder out;
	int start = 0;
	for (int i = 0; i < json.length(); ++i) {
		const int pos = i;
		char32_t c = json[i];
		if (c == '\\') {
			if (json[++i] != 'v') {
				continue;
			}
			c = '\v';
		} else if (c >= 0x20) {
			continue;
		}
		out += json.substr(start, pos - start);
		out += "\\u";
		out += String::num_int64(c, 16).lpad(4, "0");
		start = i + 1;
	}
	if (start == 0) {
		return json;
	}
	out += json.substr(start);
	return out.as_string();
}

GdString SpxUiMgr::drain_list_operations(GdObj obj, GdString (*copy_payload)(const String &)) {
	Array *pending = list_queues.getptr(obj);
	if (!pending || pending->is_empty()) {
		return nullptr;
	}
	String payload = stringify_list_operations(*pending);
#ifdef WEB_ENABLED
	// An invalid batch requests a full refresh instead of a silent Web truncation.
	if (payload.utf8().length() >= 256 * 1024 * 1024) {
		return SpxReturnStr(String("!"));
	}
#endif
	GdString result = copy_payload(payload);
	if (result) {
		pending->clear();
		if (!get_node(obj)) {
			list_queues.erase(obj);
		}
	}
	return result;
}

// Range updates from game state must not emit user-input signals.
void SpxUiMgr::set_range(GdObj obj, GdFloat minimum, GdFloat maximum, GdFloat step, GdFloat value) {
	SPX_REQUIRE_UI_VOID();
	auto range = Object::cast_to<Range>(node->get_control());
	ERR_FAIL_NULL(range);
	const bool blocked = range->is_blocking_signals();
	range->set_block_signals(true);
	range->set_min(minimum);
	range->set_max(maximum);
	range->set_step(step);
	range->set_value_no_signal(value);
	range->set_block_signals(blocked);
}

GdFloat SpxUiMgr::get_range_value(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(0);
	auto range = Object::cast_to<Range>(node->get_control());
	ERR_FAIL_NULL_V(range, 0);
	return range->get_value();
}

GdString SpxUiMgr::get_text(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdString())
	return node->get_text();
}

void SpxUiMgr::set_texture(GdObj obj, GdString path) {
	SPX_REQUIRE_UI_VOID()
	node->set_texture(path);
}

GdString SpxUiMgr::get_texture(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(nullptr)
	return node->get_texture();
}

void SpxUiMgr::set_color(GdObj obj, GdColor color) {
	SPX_REQUIRE_UI_VOID()
	node->set_color(color);
}

GdColor SpxUiMgr::get_color(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdColor())
	return node->get_color();
}

void SpxUiMgr::set_font_size(GdObj obj, GdInt size) {
	SPX_REQUIRE_UI_VOID()
	node->set_font_size(size);
}

GdInt SpxUiMgr::get_font_size(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(0)
	return node->get_font_size();
}

void SpxUiMgr::set_visible(GdObj obj, GdBool visible) {
	SPX_REQUIRE_UI_VOID()
	node->set_visible(visible);
}

GdBool SpxUiMgr::get_visible(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(false)
	return node->get_visible();
}

void SpxUiMgr::set_interactable(GdObj obj, GdBool interactable) {
	SPX_REQUIRE_UI_VOID()
	node->set_interactable(interactable);
}

GdBool SpxUiMgr::get_interactable(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(false)
	return node->is_interactable();
}

void SpxUiMgr::set_rect(GdObj obj, GdRect2 rect) {
	SPX_REQUIRE_UI_VOID()
	node->set_rect(rect);
}

GdRect2 SpxUiMgr::get_rect(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdRect2())
	return node->get_rect();
}

GdInt SpxUiMgr::get_layout_direction(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(0)
	return node->get_layout_direction();
}

void SpxUiMgr::set_layout_direction(GdObj obj, GdInt value) {
	SPX_REQUIRE_UI_VOID()
	node->set_layout_direction(value);
}

GdInt SpxUiMgr::get_layout_mode(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(0)
	return node->get_layout_mode();
}

void SpxUiMgr::set_layout_mode(GdObj obj, GdInt value) {
	SPX_REQUIRE_UI_VOID()
	node->set_layout_mode(value);
}

GdInt SpxUiMgr::get_anchors_preset(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(0)
	return node->get_anchors_preset();
}

void SpxUiMgr::set_anchors_preset(GdObj obj, GdInt value) {
	SPX_REQUIRE_UI_VOID()
	node->set_anchors_preset(value);
}

GdVec2 SpxUiMgr::get_scale(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdVec2())
	return node->get_scale();
}

GdVec2 SpxUiMgr::get_canvas_scale(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdVec2())
	return node->get_canvas_scale();
}

void SpxUiMgr::set_scale(GdObj obj, GdVec2 value) {
	SPX_REQUIRE_UI_VOID()
	node->set_scale(value);
}

GdVec2 SpxUiMgr::get_position(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdVec2())
	return node->get_position();
}

void SpxUiMgr::set_position(GdObj obj, GdVec2 value) {
	SPX_REQUIRE_UI_VOID()
	node->set_position(value);
}

GdVec2 SpxUiMgr::get_size(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdVec2())
	return node->get_size();
}

void SpxUiMgr::set_size(GdObj obj, GdVec2 value) {
	SPX_REQUIRE_UI_VOID()
	node->set_size(value);
}

GdVec2 SpxUiMgr::get_global_position(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdVec2())
	return node->get_global_position();
}

void SpxUiMgr::set_global_position(GdObj obj, GdVec2 value) {
	SPX_REQUIRE_UI_VOID()
	node->set_global_position(value);
}

GdFloat SpxUiMgr::get_rotation(GdObj obj) {
	SPX_REQUIRE_UI_RETURN(GdFloat())
	return node->get_rotation();
}

void SpxUiMgr::set_rotation(GdObj obj, GdFloat value) {
	SPX_REQUIRE_UI_VOID()
	node->set_rotation(value);
}

GdBool SpxUiMgr::get_flip(GdObj obj, GdBool horizontal) {
	SPX_REQUIRE_UI_RETURN(GdBool())
	return node->get_flip(horizontal);
}

void SpxUiMgr::set_flip(GdObj obj, GdBool horizontal, GdBool is_flip) {
	SPX_REQUIRE_UI_VOID()
	node->set_flip(horizontal, is_flip);
}

void SpxUiMgr::set_font_preferences(GdObj obj, GdArray preferences) {
	SPX_REQUIRE_UI_VOID()
	Control *control = node->get_control();
	ERR_FAIL_NULL(control);
	const Ref<Font> font = SpxEngine::get_singleton()->get_res()->get_monitor_font(preferences);
	if (font.is_null()) {
		return;
	}

	// Theme resources in the monitor prefab may be shared between instances.
	Ref<Theme> theme = control->get_theme();
	if (theme.is_valid()) {
		theme = theme->duplicate();
	} else {
		theme.instantiate();
	}
	theme->set_default_font(font);
	control->set_theme(theme);
}
