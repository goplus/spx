#include "spx_ask_button.h"

#include "scene/gui/line_edit.h"
#include "scene/scene_string_names.h"

void SpxAskButton::_notification(int p_what) {
	if (p_what == NOTIFICATION_READY) {
		LineEdit *input = Object::cast_to<LineEdit>(get_parent());
		ERR_FAIL_NULL(input);
		input->connect(SceneStringName(text_submitted), callable_mp(this, &SpxAskButton::_on_text_submitted));
	}
}

void SpxAskButton::_on_text_submitted(const String &) {
	if (is_visible_in_tree() && !is_disabled()) {
		emit_signal(SceneStringName(pressed));
	}
}
