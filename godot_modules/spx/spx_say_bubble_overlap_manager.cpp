/**************************************************************************/
/*  spx_say_bubble_overlap_manager.cpp                                    */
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

#include "spx_say_bubble_overlap_manager.h"

#include "scene/gui/control.h"
#include "scene/main/node.h"

#include "spx_say_bubble.h"

namespace {
// Allow normal content reflow to settle without letting continuous updates
// keep an older promotion request pending forever.
constexpr int MAX_PENDING_CONTENT_LAYOUT_WAITS = 4;
}

void SpxSayBubbleOverlapManager::request_promotion(SpxSayBubble *p_bubble,
		int64_t p_speech_sequence) {
	requested_speech_sequence = p_speech_sequence;
	const bool request_was_pending = promotion_requested;
	promotion_requested = has_bubble_in_front(p_bubble);
	if (!promotion_requested) {
		wait_for_stable_layout = false;
		pending_content_layout_waits = 0;
	} else if (!request_was_pending) {
		wait_for_stable_layout = true;
		pending_content_layout_waits = 0;
	}
}

bool SpxSayBubbleOverlapManager::apply_requested_promotion(SpxSayBubble *p_bubble) {
	if (!promotion_requested) {
		return false;
	}

	if (p_bubble == nullptr) {
		promotion_requested = false;
		wait_for_stable_layout = false;
	}
	ERR_FAIL_NULL_V(p_bubble, false);
	if (!p_bubble->is_inside_tree() || !p_bubble->is_visible_in_tree()) {
		promotion_requested = false;
		wait_for_stable_layout = false;
		return false;
	}

	Node *parent = p_bubble->get_parent();
	Control *active_variant = find_visible_variant(p_bubble);
	if (active_variant == nullptr) {
		promotion_requested = false;
		wait_for_stable_layout = false;
		return false;
	}

	const Rect2 bubble_rect = active_variant->get_global_rect().abs();
	if (bubble_rect.size.x <= 0.0 || bubble_rect.size.y <= 0.0) {
		promotion_requested = false;
		wait_for_stable_layout = false;
		return false;
	}

	if (wait_for_stable_layout) {
		wait_for_stable_layout = false;
		return false;
	}
	if (pending_content_layout_waits < MAX_PENDING_CONTENT_LAYOUT_WAITS &&
			has_pending_content_layout_in_front(p_bubble)) {
		++pending_content_layout_waits;
		return false;
	}

	const int current_index = p_bubble->get_index();
	int highest_blocking_index = current_index;
	for (int index = current_index + 1; index < parent->get_child_count(); ++index) {
		SpxSayBubble *candidate = Object::cast_to<SpxSayBubble>(parent->get_child(index));
		if (candidate == nullptr || !candidate->is_visible_in_tree() ||
				candidate->get_z_index() != p_bubble->get_z_index()) {
			continue;
		}

		Control *candidate_variant = find_visible_variant(candidate);
		if (candidate_variant == nullptr) {
			continue;
		}
		const Rect2 candidate_rect = candidate_variant->get_global_rect().abs();
		if (bubble_rect.intersects(candidate_rect)) {
			// A deferred request must not overtake a bubble that spoke later.
			if (candidate->get_speech_sequence() > requested_speech_sequence) {
				break;
			}
			highest_blocking_index = index;
		}
	}

	if (highest_blocking_index == current_index) {
		promotion_requested = false;
		return false;
	}
	promotion_requested = false;
	parent->move_child(p_bubble, highest_blocking_index);
	return true;
}

bool SpxSayBubbleOverlapManager::is_promotion_pending() const {
	return promotion_requested;
}

bool SpxSayBubbleOverlapManager::has_bubble_in_front(SpxSayBubble *p_bubble) const {
	ERR_FAIL_NULL_V(p_bubble, false);
	Node *parent = p_bubble->get_parent();
	if (parent == nullptr) {
		return false;
	}
	for (int index = p_bubble->get_index() + 1; index < parent->get_child_count(); ++index) {
		if (Object::cast_to<SpxSayBubble>(parent->get_child(index)) != nullptr) {
			return true;
		}
	}
	return false;
}

bool SpxSayBubbleOverlapManager::has_pending_content_layout_in_front(
		SpxSayBubble *p_bubble) const {
	Node *parent = p_bubble->get_parent();
	if (parent == nullptr) { // GCOVR_EXCL_BR_LINE
		return false; // GCOVR_EXCL_LINE
	}
	for (int index = p_bubble->get_index() + 1; index < parent->get_child_count(); ++index) {
		SpxSayBubble *candidate = Object::cast_to<SpxSayBubble>(parent->get_child(index));
		if (candidate != nullptr && candidate->is_visible_in_tree() &&
				candidate->get_z_index() == p_bubble->get_z_index() &&
				candidate->has_pending_content_layout()) {
			if (find_visible_variant(candidate) != nullptr) {
				return true;
			}
		}
	}
	return false;
}

Control *SpxSayBubbleOverlapManager::find_visible_variant(SpxSayBubble *p_bubble) const {
	for (int index = 0; index < p_bubble->get_child_count(); ++index) {
		Control *child = Object::cast_to<Control>(p_bubble->get_child(index));
		if (child != nullptr && child->is_visible_in_tree()) {
			return child;
		}
	}
	return nullptr;
}
