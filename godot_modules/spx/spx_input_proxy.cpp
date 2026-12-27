/**************************************************************************/
/*  spx_input_proxy.cpp                                                   */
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

#include "spx_input_proxy.h"

#include "core/os/keyboard.h"
#include "scene/gui/line_edit.h"
#include "scene/gui/text_edit.h"
#include "scene/main/viewport.h"
#include "spx_engine.h"

// Prefer Unicode so shifted symbols such as '!' keep their character code.
static GdInt normalize_key_event_code(const Ref<InputEventKey> &p_event) {
	const char32_t unicode = p_event->get_unicode();
	if (unicode >= 0x20 && unicode != 0x7F) {
		return (GdInt)fix_keycode(unicode, p_event->get_keycode());
	}
	const Key label = p_event->get_key_label();
	if (label != Key::NONE) {
		return (GdInt)label;
	}
	const Key keycode = p_event->get_keycode();
	return (GdInt)(keycode != Key::NONE ? keycode : p_event->get_physical_keycode());
}

// Unicode and modifiers can change before release. Location distinguishes left/right modifiers.
static Vector2i key_identity(const Ref<InputEventKey> &p_event) {
	Key key = p_event->get_physical_keycode();
	if (key == Key::NONE) {
		key = p_event->get_keycode();
	}
	return Vector2i(int(key != Key::NONE ? key : p_event->get_key_label()), int(p_event->get_location()));
}

static bool text_input_has_focus(const SpxInputProxy *p_proxy) {
	Viewport *viewport = p_proxy->get_viewport();
	if (viewport == nullptr) {
		return false;
	}
	Control *focus_owner = viewport->gui_get_focus_owner();
	return Object::cast_to<LineEdit>(focus_owner) != nullptr ||
			Object::cast_to<TextEdit>(focus_owner) != nullptr;
}

bool SpxInputProxy::is_game_key_pressed(GdInt p_key) const {
	for (const auto &entry : keys_awaiting_release) {
		if (entry.value == p_key) {
			return true;
		}
	}
	return false;
}

void SpxInputProxy::release_key(const Vector2i &p_id) {
	const GdInt *key = keys_awaiting_release.getptr(p_id);
	if (!key) {
		return;
	}
	const GdInt code = *key;
	keys_awaiting_release.erase(p_id);
	// Go and the Web cache track the event code, not individual physical keys.
	if (SpxEngine::is_initialized() && !is_game_key_pressed(code)) {
		SPX_CALLBACK->func_on_key_released(code);
	}
}

void SpxInputProxy::_notification(int p_what) {
	if (p_what == NOTIFICATION_ENTER_TREE) {
		mouse_buttons_awaiting_release.clear();
		set_process_input(true);
		set_process_unhandled_input(true);
	} else if (p_what == NOTIFICATION_EXIT_TREE || p_what == NOTIFICATION_WM_WINDOW_FOCUS_OUT || p_what == NOTIFICATION_APPLICATION_FOCUS_OUT) {
		while (!keys_awaiting_release.is_empty()) {
			const Vector2i id = keys_awaiting_release.begin()->key;
			release_key(id);
		}
	}
}

void SpxInputProxy::input(const Ref<InputEvent> &p_event) {
	if (!SpxEngine::is_initialized()) {
		return;
	}
	Ref<InputEventKey> key_event = p_event;
	if (key_event.is_valid()) {
		if (!key_event->is_pressed()) {
			release_key(key_identity(key_event));
		}
		return;
	}

	Ref<InputEventMouseButton> mouse_event = p_event;
	if (mouse_event.is_null() || mouse_event->is_pressed()) {
		return;
	}

	const MouseButton button = mouse_event->get_button_index();
	const MouseButtonMask mask = mouse_button_to_mask(button);
	if (!mouse_buttons_awaiting_release.has_flag(mask)) {
		return;
	}
	// Release forwarded presses before GUI handling to avoid stuck buttons.
	mouse_buttons_awaiting_release.clear_flag(mask);
	SPX_CALLBACK->func_on_mouse_released((GdInt)button);
}

void SpxInputProxy::unhandled_input(const Ref<InputEvent> &p_event) {
	if (!SpxEngine::is_initialized()) {
		return;
	}
	Ref<InputEventKey> key_event = p_event;
	if (key_event.is_valid() && key_event->is_pressed()) {
		// Key events that the text control does not consume, including modifier
		// presses, still belong to the active text entry. Keep them out of game
		// scripts while a text control owns keyboard focus.
		if (text_input_has_focus(this)) {
			return;
		}
		const Vector2i id = key_identity(key_event);
		if (const GdInt *held = keys_awaiting_release.getptr(id)) {
			SPX_CALLBACK->func_on_key_pressed(*held);
		} else if (!key_event->is_echo()) {
			const GdInt code = normalize_key_event_code(key_event);
			keys_awaiting_release.insert(id, code);
			SPX_CALLBACK->func_on_key_pressed(code);
			// Text-only IME events have no physical key or matching key-up.
			if (id.x == int(Key::NONE)) {
				release_key(id);
			}
		}
		return;
	}

	Ref<InputEventMouseButton> mouse_event = p_event;
	if (mouse_event.is_null() || !mouse_event->is_pressed()) {
		return;
	}

	const MouseButton button = mouse_event->get_button_index();
	const MouseButtonMask mask = mouse_button_to_mask(button);
	if (mask == MouseButtonMask::NONE) {
		return;
	}
	mouse_buttons_awaiting_release.set_flag(mask);
	SPX_CALLBACK->func_on_mouse_pressed((GdInt)button);
}
