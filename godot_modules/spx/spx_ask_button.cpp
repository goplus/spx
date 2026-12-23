/**************************************************************************/
/*  spx_ask_button.cpp                                                    */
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

#include "spx_ask_button.h"

#include "scene/gui/line_edit.h"
#include "scene/scene_string_names.h"

static void focus_ask_input(Node *p_button) {
	LineEdit *input = Object::cast_to<LineEdit>(p_button->get_parent());
	if (input == nullptr || !input->is_visible_in_tree()) {
		return;
	}
	input->grab_focus();
}

void SpxAskButton::_notification(int p_what) {
	if (p_what == NOTIFICATION_READY) {
		LineEdit *input = Object::cast_to<LineEdit>(get_parent());
		ERR_FAIL_NULL(input);
		input->connect(SceneStringName(text_submitted), callable_mp(this, &SpxAskButton::_on_text_submitted));
		focus_ask_input(this);
	} else if (p_what == NOTIFICATION_VISIBILITY_CHANGED && is_visible_in_tree()) {
		// The ask panel is reused across prompts. Restore the Scratch-style
		// auto-focus every time it becomes visible.
		focus_ask_input(this);
	}
}

void SpxAskButton::_on_text_submitted(const String &) {
	if (is_visible_in_tree() && !is_disabled()) {
		emit_signal(SceneStringName(pressed));
	}
}
