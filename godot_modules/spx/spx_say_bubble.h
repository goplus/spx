/**************************************************************************/
/*  spx_say_bubble.h                                                      */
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

#ifndef SPX_SAY_BUBBLE_H
#define SPX_SAY_BUBBLE_H

#include "scene/gui/control.h"

#include <cstdint>
#include <memory>

class SpxSprite;

enum class SpxSayBubbleType {
	LeftSay,
	RightSay,
	LeftThink,
	RightThink,
};

class SpxSayBubble : public Control {
	GDCLASS(SpxSayBubble, Control);

public:
	SpxSayBubble();
	~SpxSayBubble();

	void set_speech(SpxSprite *p_sprite, bool p_think, const String &p_text, int64_t p_sequence);
	void set_adaptive_placement_enabled(bool p_enabled);
	bool is_adaptive_placement_enabled() const;

	void set_label_text(SpxSayBubbleType type, const String &text, int64_t speech_sequence);
	int64_t get_speech_sequence() const;

	void set_fit_text_to_viewport(bool p_enabled);
	bool is_fit_text_to_viewport() const;

	void set_auto_expand_to_fit(bool p_enabled);
	bool is_auto_expand_to_fit() const;

	void set_max_auto_expand_width(real_t p_width);
	real_t get_max_auto_expand_width() const;

	void set_ideal_text_width(real_t p_width);
	real_t get_ideal_text_width() const;

	Rect2 get_target_global_rect() const;

private:
	friend class SpxSayBubbleOverlapManager;

	void _notification(int p_what);
	void queue_layout_callback();
	void queue_preferred_layout_refit_callback();

protected:
	static void _bind_methods();

	class Internal;
	std::unique_ptr<Internal> data;
};

#endif // SPX_SAY_BUBBLE_H
