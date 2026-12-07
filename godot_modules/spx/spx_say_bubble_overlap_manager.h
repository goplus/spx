/**************************************************************************/
/*  spx_say_bubble_overlap_manager.h                                      */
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

#ifndef SPX_SAY_BUBBLE_OVERLAP_MANAGER_H
#define SPX_SAY_BUBBLE_OVERLAP_MANAGER_H

#include "core/math/rect2.h"
#include "core/templates/vector.h"

#include <cstdint>

class Control;
class SpxSayBubble;

namespace spx_say_bubble_overlap {

struct BubbleLayout {
	int key = 0;
	Rect2 rect;
	int layer = 0;
	int64_t speech_sequence = 0;
};

Vector<int> resolve_draw_order(
		const Vector<BubbleLayout> &p_bubbles, int p_speaker_key);

} // namespace spx_say_bubble_overlap

class SpxSayBubbleOverlapManager {
public:
	void request_promotion(SpxSayBubble *p_bubble, int64_t p_speech_sequence);
	bool apply_requested_promotion(SpxSayBubble *p_bubble,
			bool p_source_layout_pending = false);
	bool is_promotion_pending() const;

private:
	bool has_bubble_in_front(SpxSayBubble *p_bubble) const;
	Control *find_visible_variant(SpxSayBubble *p_bubble) const;
	bool promotion_requested = false;
	bool wait_for_stable_layout = false;
	int64_t requested_speech_sequence = 0;
};

#endif // SPX_SAY_BUBBLE_OVERLAP_MANAGER_H
