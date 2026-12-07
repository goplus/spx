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

struct BubbleGeometry {
	SpxSayBubble *bubble = nullptr;
	Rect2 rect;
	int original_index = 0;
};
}

Vector<int> spx_say_bubble_overlap::resolve_draw_order(
		const Vector<BubbleLayout> &p_bubbles, int p_speaker_key) {
	Vector<int> result;
	result.resize(p_bubbles.size());
	int speaker_index = -1;
	for (int index = 0; index < p_bubbles.size(); ++index) {
		result.write[index] = p_bubbles[index].key;
		if (p_bubbles[index].key == p_speaker_key) {
			speaker_index = index;
		}
	}
	if (speaker_index < 0 || p_bubbles[speaker_index].rect.size.x <= 0.0 ||
			p_bubbles[speaker_index].rect.size.y <= 0.0) {
		return result;
	}

	Vector<uint8_t> connected;
	connected.resize(p_bubbles.size());
	connected.fill(0);
	connected.write[speaker_index] = 1;
	bool component_changed = true;
	while (component_changed) {
		component_changed = false;
		for (int candidate = 0; candidate < p_bubbles.size(); ++candidate) {
			const BubbleLayout &candidate_layout = p_bubbles[candidate];
			if (connected[candidate] ||
					candidate_layout.layer != p_bubbles[speaker_index].layer ||
					candidate_layout.rect.size.x <= 0.0 ||
					candidate_layout.rect.size.y <= 0.0) {
				continue;
			}
			for (int member = 0; member < p_bubbles.size(); ++member) {
				if (connected[member] &&
						candidate_layout.rect.intersects(p_bubbles[member].rect)) {
					connected.write[candidate] = 1;
					component_changed = true;
					break;
				}
			}
		}
	}

	Vector<int> component;
	for (int index = 0; index < p_bubbles.size(); ++index) {
		if (connected[index]) {
			component.push_back(index);
		}
	}
	if (component.size() <= 1) {
		return result;
	}

	// Direct overlaps form ordering constraints; stable selection preserves all
	// other relative order.
	const int component_size = component.size();
	Vector<uint8_t> edges;
	edges.resize(component_size * component_size);
	edges.fill(0);
	Vector<int> indegrees;
	indegrees.resize(component_size);
	indegrees.fill(0);
	for (int left = 0; left < component_size; ++left) {
		for (int right = left + 1; right < component_size; ++right) {
			const BubbleLayout &left_layout = p_bubbles[component[left]];
			const BubbleLayout &right_layout = p_bubbles[component[right]];
			if (!left_layout.rect.intersects(right_layout.rect)) {
				continue;
			}

			int before = left;
			int after = right;
			if (left_layout.speech_sequence > right_layout.speech_sequence) {
				before = right;
				after = left;
			}
			edges.write[before * component_size + after] = 1;
			++indegrees.write[after];
		}
	}

	Vector<uint8_t> emitted;
	emitted.resize(component_size);
	emitted.fill(0);
	for (int output = 0; output < component_size; ++output) {
		int selected = -1;
		for (int candidate = 0; candidate < component_size; ++candidate) {
			if (!emitted[candidate] && indegrees[candidate] == 0) {
				selected = candidate;
				break;
			}
		}
		if (selected < 0) { // GCOVR_EXCL_START
			for (int candidate = 0; candidate < component_size; ++candidate) {
				if (!emitted[candidate]) {
					selected = candidate;
					break;
				}
			}
		} // GCOVR_EXCL_STOP

		emitted.write[selected] = 1;
		result.write[component[output]] = p_bubbles[component[selected]].key;
		for (int candidate = 0; candidate < component_size; ++candidate) {
			if (edges[selected * component_size + candidate]) {
				--indegrees.write[candidate];
			}
		}
	}

	return result;
}

void SpxSayBubbleOverlapManager::request_promotion(SpxSayBubble *p_bubble,
		int64_t p_speech_sequence) {
	requested_speech_sequence = p_speech_sequence;
	promotion_requested = has_bubble_in_front(p_bubble);
}

bool SpxSayBubbleOverlapManager::apply_requested_promotion(SpxSayBubble *p_bubble) {
	if (!promotion_requested) {
		return false;
	}

	if (p_bubble == nullptr) {
		promotion_requested = false;
	}
	ERR_FAIL_NULL_V(p_bubble, false);
	const bool order_changed = apply_order(p_bubble, requested_speech_sequence);
	promotion_requested = false;
	return order_changed;
}

bool SpxSayBubbleOverlapManager::reconcile_layout(SpxSayBubble *p_bubble) {
	ERR_FAIL_NULL_V(p_bubble, false);
	return apply_order(p_bubble, p_bubble->get_speech_sequence());
}

bool SpxSayBubbleOverlapManager::apply_order(SpxSayBubble *p_bubble,
		int64_t p_speech_sequence) {
	if (!p_bubble->is_inside_tree() || !p_bubble->is_visible_in_tree()) {
		return false;
	}

	Node *parent = p_bubble->get_parent();
	const Rect2 bubble_rect = p_bubble->get_target_global_rect();
	if (bubble_rect.size.x <= 0.0 || bubble_rect.size.y <= 0.0) {
		return false;
	}

	Vector<BubbleGeometry> geometries;
	for (int index = 0; index < parent->get_child_count(); ++index) {
		SpxSayBubble *candidate = Object::cast_to<SpxSayBubble>(parent->get_child(index));
		if (candidate == nullptr || !candidate->is_visible_in_tree() ||
				candidate->get_z_index() != p_bubble->get_z_index()) {
			continue;
		}

		const Rect2 candidate_rect = candidate->get_target_global_rect();
		if (candidate_rect.size.x <= 0.0 || candidate_rect.size.y <= 0.0) {
			continue;
		}

		BubbleGeometry geometry;
		geometry.bubble = candidate;
		geometry.rect = candidate_rect;
		geometry.original_index = index;
		geometries.push_back(geometry);
	}

	Vector<spx_say_bubble_overlap::BubbleLayout> layouts;
	int speaker_key = -1;
	for (const BubbleGeometry &geometry : geometries) {
		const int key = layouts.size();
		spx_say_bubble_overlap::BubbleLayout layout;
		layout.key = key;
		layout.rect = geometry.rect;
		layout.layer = geometry.bubble->get_z_index();
		layout.speech_sequence = geometry.bubble == p_bubble
				? p_speech_sequence
				: geometry.bubble->get_speech_sequence();
		layouts.push_back(layout);
		if (geometry.bubble == p_bubble) {
			speaker_key = key;
		}
	}
	const Vector<int> resolved_order =
		spx_say_bubble_overlap::resolve_draw_order(layouts, speaker_key);

	bool order_changed = false;
	for (int index = 0; index < resolved_order.size(); ++index) {
		SpxSayBubble *ordered_bubble =
			geometries[resolved_order[index]].bubble;
		const int target_index = geometries[index].original_index;
		if (ordered_bubble->get_index() != target_index) {
			parent->move_child(ordered_bubble, target_index);
			order_changed = true;
		}
	}
	return order_changed;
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
