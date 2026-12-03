/**************************************************************************/
/*  spx_say_bubble.cpp                                                    */
/**************************************************************************/
/*                         This file is part of:                          */
/*                             GODOT ENGINE                               */
/**************************************************************************/
/* Copyright (c) 2014-present Godot Engine contributors (see AUTHORS.md). */
/* Copyright (c) 2007-2014 Juan Linietsky, Ariel Manzur.                  */
/*                                                                        */
/* Permission is hereby granted, free of charge, to any person obtaining  */
/* a copy of this software and associated documentation files (the        */
/* "Software"), to deal in the Software without restriction, including   */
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

#include "spx_say_bubble.h"

#include "scene/gui/label.h"
#include "scene/main/scene_tree.h"
#include "scene/main/viewport.h"

namespace {
// 给气泡和 viewport 边缘保留少量空隙，避免边框贴在裁剪边界上。
constexpr real_t VIEWPORT_INSET = 4.0;
constexpr real_t MINIMUM_TEXT_WIDTH = 1.0;
constexpr real_t DEFAULT_IDEAL_TEXT_WIDTH = 160.0;
constexpr real_t FULL_DISPLAY_RECOVERY_MARGIN = 4.0;
constexpr real_t PARTIAL_LAYOUT_GROW_HYSTERESIS = 8.0;
// Label::get_line_height() 会把 TextServer 的小数字形高度截断为 int；
// 每行补 1 像素，确保实际 ascent + descent 能完整放入 Label。
constexpr real_t LINE_HEIGHT_ROUNDING_GUARD = 1.0;
constexpr const char *VARIANT_PATHS[] = {
	"VL",
	"VR",
	"VLThink",
	"VRThink",
};

constexpr const char *VARIANT_LABEL_PATHS[] = {
	"VL/BG/Label",
	"VR/BG/Label",
	"VLThink/BG/MC/Label",
	"VRThink/BG/MC/Label",
};
constexpr int VARIANT_COUNT = static_cast<int>(
		sizeof(VARIANT_PATHS) / sizeof(*VARIANT_PATHS));
static_assert(VARIANT_COUNT == static_cast<int>(sizeof(VARIANT_LABEL_PATHS) / sizeof(*VARIANT_LABEL_PATHS)));

real_t get_text_height(Label *p_label, int p_line_count) {
	ERR_FAIL_NULL_V(p_label, 0.0);

	const int line_count = MIN(p_line_count, p_label->get_line_count());
	if (line_count <= 0) {
		return 0.0;
	}

	real_t height = 0.0;
	for (int line = 0; line < line_count; ++line) {
		height += MAX(1, p_label->get_line_height(line)) +
				LINE_HEIGHT_ROUNDING_GUARD;
	}
	height += MAX(0, line_count - 1) *
			p_label->get_theme_constant(SNAME("line_spacing"));
	if (line_count == p_label->get_line_count()) {
		height += p_label->get_text().count("\n") *
				p_label->get_theme_constant(SNAME("paragraph_spacing"));
	}
	return height;
}

int get_max_lines_that_fit(Label *p_label, real_t p_available_height) {
	ERR_FAIL_NULL_V(p_label, 0);

	const int line_count = p_label->get_line_count();
	if (line_count <= 0) {
		return 0;
	}

	int max_lines = 1;
	for (int lines = 2; lines <= line_count; ++lines) {
		if (get_text_height(p_label, lines) >
				p_available_height + CMP_EPSILON) {
			break;
		}
		max_lines = lines;
	}
	return max_lines;
}

bool is_anchor_inside_viewport(Control *p_bubble, Viewport *p_viewport) {
	ERR_FAIL_NULL_V(p_bubble, false);
	ERR_FAIL_NULL_V(p_viewport, false);

	// SpxSayBubble 根节点的局部原点就是气泡锚点。锚点在 Viewport 外时，
	// 改变文本尺寸无法满足“锚点不动且气泡不越界”这两个条件。
	const Vector2 anchor_InViewport =
			p_bubble->get_global_transform_with_canvas().xform(Vector2());
	return p_viewport->get_visible_rect().has_point(anchor_InViewport);
}
} // namespace

class SpxSayBubble::Internal {
public:
	explicit Internal(SpxSayBubble *p_owner) : owner(p_owner) {}

	void notification(int p_what);
	void set_label_text(SpxSayBubbleType p_type, const String &p_text);
	void set_fit_text_to_viewport(bool p_enabled);
	bool is_fit_text_to_viewport() const;
	void set_ideal_text_width(real_t p_width);
	real_t get_ideal_text_width() const;

	void connect_layout_signals();
	void queue_preferred_layout_refit();
	void queue_layout();
	void perform_layout();

private:
	struct FullDisplayRequirement {
		bool valid = false;
		ObjectID variant_id;
		ObjectID label_id;
		String text;
		real_t wrap_width = 0.0;
		Size2 outer_size;
	};

	struct LayoutContext {
		Rect2 bounds;
		Transform2D variantInViewport;
		Rect2 variant_rect_InViewport;
		real_t label_scale_x = 0.0;
		real_t label_scale_y = 0.0;
	};

	void invalidate_full_display_requirements();
	void remember_full_display_requirement(Control *p_variant, Label *p_label);
	bool get_layout_context(Control *p_variant, Label *p_label,
			LayoutContext &r_context) const;
	Control *find_active_variant(Label *&r_label) const;
	bool restore_preferred_layout(Control *p_variant, Label *p_label);
	bool fit_active_text(Control *p_variant, Label *p_label);
	Control *get_variant(SpxSayBubbleType p_type) const;
	Label *get_label(SpxSayBubbleType p_type) const;

	SpxSayBubble *owner = nullptr;
	bool layout_queued = false;
	bool layout_running = false;
	bool fit_text_to_viewport = true;
	bool preferred_layout_refit_requested = false;
	real_t ideal_text_width = DEFAULT_IDEAL_TEXT_WIDTH;
	bool text_is_truncated = false;
	bool ideal_requirement_probe_attempted = false;
	FullDisplayRequirement current_full_requirement;
	FullDisplayRequirement ideal_full_requirement;
};

SpxSayBubble::SpxSayBubble() : data(std::make_unique<Internal>(this)) {}

SpxSayBubble::~SpxSayBubble() {}

void SpxSayBubble::_bind_methods() {
	ClassDB::bind_method(D_METHOD("set_fit_text_to_viewport", "enabled"),
			&SpxSayBubble::set_fit_text_to_viewport);
	ClassDB::bind_method(D_METHOD("is_fit_text_to_viewport"),
			&SpxSayBubble::is_fit_text_to_viewport);
	ADD_PROPERTY(PropertyInfo(Variant::BOOL, "fit_text_to_viewport"),
			"set_fit_text_to_viewport", "is_fit_text_to_viewport");

	ClassDB::bind_method(D_METHOD("set_ideal_text_width", "width"),
			&SpxSayBubble::set_ideal_text_width);
	ClassDB::bind_method(D_METHOD("get_ideal_text_width"),
			&SpxSayBubble::get_ideal_text_width);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "ideal_text_width",
						 PROPERTY_HINT_RANGE,
						 "1,400,1,or_greater,suffix:px"),
			"set_ideal_text_width", "get_ideal_text_width");
}

void SpxSayBubble::_notification(int p_what) {
	data->notification(p_what);
}

void SpxSayBubble::queue_layout_callback() {
	data->queue_layout();
}

void SpxSayBubble::queue_preferred_layout_refit_callback() {
	data->queue_preferred_layout_refit();
}

void SpxSayBubble::perform_layout_callback() {
	data->perform_layout();
}

void SpxSayBubble::Internal::notification(int p_what) {
	switch (p_what) {
		case NOTIFICATION_ENTER_TREE:
			// 位置和缩放变化不会触发 Control::resized，因此单独打开变换通知。
			owner->set_notify_transform(true);
			break;
		case NOTIFICATION_READY:
			connect_layout_signals();
			queue_preferred_layout_refit();
			break;
		case NOTIFICATION_TRANSFORM_CHANGED:
			// 缓存门槛不满足时不会修改 Label，因此 Transform 变化可直接检查。
			queue_preferred_layout_refit();
			break;
		case NOTIFICATION_THEME_CHANGED:
			invalidate_full_display_requirements();
			queue_preferred_layout_refit();
			break;
		case NOTIFICATION_RESIZED:
		case NOTIFICATION_VISIBILITY_CHANGED:
			queue_preferred_layout_refit();
			break;
		default:
			break;
	}
}

void SpxSayBubble::set_fit_text_to_viewport(bool p_enabled) {
	data->set_fit_text_to_viewport(p_enabled);
}

bool SpxSayBubble::is_fit_text_to_viewport() const {
	return data->is_fit_text_to_viewport();
}

void SpxSayBubble::set_ideal_text_width(real_t p_width) {
	data->set_ideal_text_width(p_width);
}

real_t SpxSayBubble::get_ideal_text_width() const {
	return data->get_ideal_text_width();
}

void SpxSayBubble::Internal::set_fit_text_to_viewport(bool p_enabled) {
	if (fit_text_to_viewport == p_enabled) {
		return;
	}
	fit_text_to_viewport = p_enabled;
	if (p_enabled) {
		queue_preferred_layout_refit();
	}
}

bool SpxSayBubble::Internal::is_fit_text_to_viewport() const {
	return fit_text_to_viewport;
}

void SpxSayBubble::Internal::set_ideal_text_width(real_t p_width) {
	const real_t width = MAX(MINIMUM_TEXT_WIDTH, p_width);
	if (Math::is_equal_approx(ideal_text_width, width)) {
		return;
	}

	ideal_text_width = width;
	invalidate_full_display_requirements();
	queue_preferred_layout_refit();
}

real_t SpxSayBubble::Internal::get_ideal_text_width() const {
	return ideal_text_width;
}

void SpxSayBubble::Internal::invalidate_full_display_requirements() {
	text_is_truncated = false;
	ideal_requirement_probe_attempted = false;
	current_full_requirement = FullDisplayRequirement();
	ideal_full_requirement = FullDisplayRequirement();
}

void SpxSayBubble::Internal::remember_full_display_requirement(
		Control *p_variant, Label *p_label) {
	ERR_FAIL_NULL(p_variant);
	ERR_FAIL_NULL(p_label);

	if (p_label->get_autowrap_mode() != TextServer::AUTOWRAP_WORD_SMART) {
		return;
	}

	const int line_count = p_label->get_line_count();
	if (line_count <= 0) {
		return;
	}

	const Size2 minimum_size = p_label->get_custom_minimum_size();
	const real_t wrap_width = MAX(
			MINIMUM_TEXT_WIDTH,
			MAX(minimum_size.x, p_label->get_size().x));

	FullDisplayRequirement requirement;
	requirement.valid = true;
	requirement.variant_id = p_variant->get_instance_id();
	requirement.label_id = p_label->get_instance_id();
	requirement.text = p_label->get_text();
	requirement.wrap_width = wrap_width;
	requirement.outer_size = p_variant->get_size();

	const bool height_is_constrained =
			text_is_truncated || p_label->get_max_lines_visible() >= 0 ||
			!Math::is_zero_approx(minimum_size.y);
	if (height_is_constrained) {
		// 截断状态下 Label 当前高度不是完整文本高度。保留当前装饰尺寸，
		// 用完整行数重建 WORD_SMART 模式所需的文本高度。
		const Size2 decoration_size(
				MAX((real_t)0.0,
						p_variant->get_size().x - p_label->get_size().x),
				MAX((real_t)0.0,
						p_variant->get_size().y - p_label->get_size().y));
		const real_t full_text_height =
				get_text_height(p_label, line_count);
		requirement.outer_size =
				Size2(decoration_size.x + wrap_width,
						decoration_size.y + full_text_height);
	}

	current_full_requirement = requirement;
	if (Math::is_equal_approx(wrap_width, ideal_text_width)) {
		ideal_full_requirement = requirement;
		ideal_requirement_probe_attempted = true;
	}
}

bool SpxSayBubble::Internal::get_layout_context(
		Control *p_variant, Label *p_label, LayoutContext &r_context) const {
	ERR_FAIL_NULL_V(p_variant, false);
	ERR_FAIL_NULL_V(p_label, false);

	Viewport *viewport = owner->get_viewport();
	if (viewport == nullptr || !is_anchor_inside_viewport(owner, viewport)) {
		// 锚点尚未进入或已经离开 Viewport 时保持当前布局状态。
		return false;
	}

	r_context.bounds =
			viewport->get_visible_rect().grow(-VIEWPORT_INSET);
	if (r_context.bounds.size.x <= 0 || r_context.bounds.size.y <= 0) {
		return false;
	}

	r_context.variantInViewport =
			p_variant->get_global_transform_with_canvas();
	r_context.variant_rect_InViewport =
			r_context.variantInViewport.xform(
					Rect2(Vector2(), p_variant->get_size()));

	const Transform2D labelInViewport =
			p_label->get_global_transform_with_canvas();
	r_context.label_scale_x =
			labelInViewport.basis_xform(Vector2(1, 0)).length();
	r_context.label_scale_y =
			labelInViewport.basis_xform(Vector2(0, 1)).length();
	return r_context.label_scale_x > CMP_EPSILON &&
			r_context.label_scale_y > CMP_EPSILON;
}

void SpxSayBubble::Internal::connect_layout_signals() {
	const Callable queue_layout_callable =
			callable_mp(owner, &SpxSayBubble::queue_layout_callback);
	const Callable queue_preferred_layout_refit_callable =
			callable_mp(owner, &SpxSayBubble::queue_preferred_layout_refit_callback);

	for (int index = 0; index < VARIANT_COUNT; ++index) {
		Control *variant = get_variant(static_cast<SpxSayBubbleType>(index));
		if (variant == nullptr) {
			continue;
		}

		variant->connect(SNAME("visibility_changed"),
				queue_preferred_layout_refit_callable);
		variant->connect(SNAME("resized"), queue_layout_callable);

		if (Label *label = get_label(static_cast<SpxSayBubbleType>(index))) {
			label->connect(SNAME("minimum_size_changed"), queue_layout_callable);
		}
	}

	if (Viewport *viewport = owner->get_viewport()) {
		viewport->connect(SNAME("size_changed"),
				queue_preferred_layout_refit_callable);
	}
}

void SpxSayBubble::Internal::queue_preferred_layout_refit() {
	preferred_layout_refit_requested = true;
	queue_layout();
}

void SpxSayBubble::Internal::queue_layout() {
	if (layout_queued || layout_running || !owner->is_inside_tree()) {
		return;
	}
	layout_queued = true;
	// Container 的最小尺寸传播也是延迟执行的。等到下一帧再推进一步布局，
	// 既能读取稳定尺寸，也能避免多个 call_deferred() 在同一消息队列中振荡。
	owner->get_tree()->connect(SNAME("process_frame"),
			callable_mp(owner, &SpxSayBubble::perform_layout_callback),
			CONNECT_ONE_SHOT);
}

void SpxSayBubble::Internal::perform_layout() {
	layout_queued = false;
	if (layout_running || !owner->is_inside_tree()) {
		return;
	}

	layout_running = true;
	bool layout_changed = false;
	Label *label = nullptr;
	Control *variant = find_active_variant(label);
	if (fit_text_to_viewport && variant != nullptr && label != nullptr) {
		if (preferred_layout_refit_requested) {
			preferred_layout_refit_requested = false;
			layout_changed = restore_preferred_layout(variant, label);
		} else {
			layout_changed = fit_active_text(variant, label);
		}
	}

	layout_running = false;

	if (layout_changed) {
		// 修改 Label 约束后 VBoxContainer 会在下一轮延迟排版中计算最终尺寸。
		queue_layout();
	}
}

bool SpxSayBubble::Internal::restore_preferred_layout(Control *p_variant,
		Label *p_label) {
	bool changed = false;
	bool needs_remeasure = false;

	LayoutContext context;
	if (!get_layout_context(p_variant, p_label, context)) {
		return false;
	}

	const Rect2 &bounds = context.bounds;
	const Transform2D &VariantInViewport = context.variantInViewport;
	const Rect2 &variant_rect_InViewport = context.variant_rect_InViewport;
	const real_t label_scale_x = context.label_scale_x;
	const real_t label_scale_y = context.label_scale_y;

	const auto get_available_extent = [](Control::GrowDirection p_grow,
											  real_t p_begin, real_t p_end,
											  real_t p_bound_begin,
											  real_t p_bound_end) {
		if (p_grow == Control::GROW_DIRECTION_BEGIN) {
			return p_end - p_bound_begin;
		}
		if (p_grow == Control::GROW_DIRECTION_END) {
			return p_bound_end - p_begin;
		}

		const real_t center = (p_begin + p_end) * 0.5;
		return (real_t)2.0 *
				MIN(center - p_bound_begin, p_bound_end - center);
	};

	// 从当前外框中扣除 Label 占用，得到主题边距、Think 云朵等固定装饰宽度。
	const real_t decoration_width_InViewport =
			MAX((real_t)0.0,
					variant_rect_InViewport.size.x - p_label->get_size().x * label_scale_x);
	const real_t available_outer_width_InViewport = get_available_extent(
			p_variant->get_h_grow_direction(),
			variant_rect_InViewport.position.x,
			variant_rect_InViewport.get_end().x,
			bounds.position.x, bounds.get_end().x);
	const real_t decoration_height_InViewport =
			MAX((real_t)0.0,
					variant_rect_InViewport.size.y - p_label->get_size().y * label_scale_y);
	const real_t available_outer_height_InViewport = get_available_extent(
			p_variant->get_v_grow_direction(),
			variant_rect_InViewport.position.y,
			variant_rect_InViewport.get_end().y,
			bounds.position.y, bounds.get_end().y);
	const real_t available_text_width =
			(available_outer_width_InViewport - decoration_width_InViewport) /
			label_scale_x;
	const real_t available_text_height =
			(available_outer_height_InViewport - decoration_height_InViewport) /
			label_scale_y;
	const Size2 minimum_size = p_label->get_custom_minimum_size();

	real_t target_width = CLAMP(Math::floor(available_text_width),
			MINIMUM_TEXT_WIDTH,
			ideal_text_width);
	if (text_is_truncated &&
			p_label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY) {
		const real_t current_width =
				MAX(MINIMUM_TEXT_WIDTH, minimum_size.x);
		const bool width_must_shrink =
				target_width < current_width - CMP_EPSILON;
		const bool width_can_grow =
				target_width >=
						current_width + PARTIAL_LAYOUT_GROW_HYSTERESIS ||
				Math::is_equal_approx(target_width, ideal_text_width);
		if (!width_must_shrink && !width_can_grow) {
			target_width = current_width;
		}

		if (!Math::is_equal_approx(current_width, target_width)) {
			// 截断时扩大宽度只会减少换行；这是对当前可用空间的确定性适配，
			// 不需要先尝试显示完整文本。高度和省略状态暂时保持不变。
			p_label->set_custom_minimum_size(
					Size2(target_width, minimum_size.y));
			p_label->update_minimum_size();
			preferred_layout_refit_requested = true;
			return true;
		}

		// 宽度稳定后按当前真实排版增加或减少可见行数。只有跨过完整一行的
		// 空间门槛时才改变高度，因此移动过程中不会逐像素抖动。
		const int partial_line_count = p_label->get_line_count();
		const int line_spacing =
				p_label->get_theme_constant(SNAME("line_spacing"));
		int partial_max_lines = 0;
		real_t partial_text_height = 0.0;
		for (int line = 0; line < partial_line_count; ++line) {
			const real_t next_height =
					partial_text_height +
					(line > 0 ? line_spacing : 0) +
					MAX(1, p_label->get_line_height(line)) +
					LINE_HEIGHT_ROUNDING_GUARD;
			if (line > 0 &&
					next_height > available_text_height + CMP_EPSILON) {
				break;
			}
			partial_text_height = next_height;
			++partial_max_lines;
		}
		partial_max_lines = CLAMP(partial_max_lines, 1,
				MAX(1, partial_line_count));

		bool partial_layout_changed = false;
		if (p_label->get_autowrap_mode() != TextServer::AUTOWRAP_ARBITRARY) {
			p_label->set_autowrap_mode(TextServer::AUTOWRAP_ARBITRARY);
			partial_layout_changed = true;
		}
		if (p_label->get_max_lines_visible() != partial_max_lines) {
			p_label->set_max_lines_visible(partial_max_lines);
			partial_layout_changed = true;
		}
		if (p_label->get_text_overrun_behavior() !=
				TextServer::OVERRUN_TRIM_ELLIPSIS) {
			p_label->set_text_overrun_behavior(
					TextServer::OVERRUN_TRIM_ELLIPSIS);
			partial_layout_changed = true;
		}
		if (!Math::is_equal_approx(minimum_size.y, partial_text_height)) {
			p_label->set_custom_minimum_size(
					Size2(target_width, partial_text_height));
			partial_layout_changed = true;
		}
		if (partial_layout_changed) {
			p_label->update_minimum_size();
			preferred_layout_refit_requested = true;
			return true;
		}

		const auto requirement_matches =
				[p_variant, p_label](const Internal::FullDisplayRequirement &p_requirement) {
					return p_requirement.valid &&
							p_requirement.variant_id == p_variant->get_instance_id() &&
							p_requirement.label_id == p_label->get_instance_id() &&
							p_requirement.text == p_label->get_text();
				};
		const auto requirement_fits =
				[&VariantInViewport, available_outer_width_InViewport,
						available_outer_height_InViewport](
						const Internal::FullDisplayRequirement &p_requirement,
						real_t p_horizontal_margin) {
					const Size2 required_size_InViewport =
							VariantInViewport
									.xform(Rect2(Vector2(), p_requirement.outer_size))
									.size;
					return available_outer_width_InViewport + CMP_EPSILON >=
							required_size_InViewport.x + p_horizontal_margin &&
							available_outer_height_InViewport + CMP_EPSILON >=
							required_size_InViewport.y + FULL_DISPLAY_RECOVERY_MARGIN;
				};

		const bool ideal_matches =
				requirement_matches(ideal_full_requirement);
		const bool current_matches =
				requirement_matches(current_full_requirement);
		const bool current_matches_target =
				current_matches &&
				Math::is_equal_approx(
						current_full_requirement.wrap_width, target_width);
		const Internal::FullDisplayRequirement *recovery_requirement = nullptr;

		// 优先恢复理想宽度；理想宽度放不下时，当前较窄宽度能完整显示也可以解除省略。
		if (ideal_matches &&
				requirement_fits(ideal_full_requirement,
						FULL_DISPLAY_RECOVERY_MARGIN)) {
			recovery_requirement = &ideal_full_requirement;
		} else if (current_matches_target &&
				requirement_fits(current_full_requirement, 0.0)) {
			recovery_requirement = &current_full_requirement;
		}

		if (recovery_requirement != nullptr) {
			target_width = recovery_requirement->wrap_width;
		} else if (!ideal_matches &&
				!ideal_requirement_probe_attempted &&
				available_text_width * label_scale_x >=
						ideal_text_width * label_scale_x +
								FULL_DISPLAY_RECOVERY_MARGIN) {
			// 当前文本还没有理想宽度的完整尺寸。横向空间首次足够时只探测一次，
			// 下一轮会缓存准确高度；若仍放不下，后续只比较缓存门槛。
			ideal_requirement_probe_attempted = true;
			target_width = ideal_text_width;
		} else if (partial_max_lines >= partial_line_count &&
				!current_matches_target) {
			// ARBITRARY 已能完整显示时，允许当前宽度做一次 WORD_SMART 探测。
			// 如果自然断词仍放不下，下一轮会缓存该宽度的准确门槛。
		} else if (ideal_matches || current_matches_target) {
			// 缓存门槛尚未满足，保持当前省略布局，不触发 Label 或 Container 重排。
			return false;
		} else if (current_matches) {
			// 缓存属于同一文本的旧宽度；当前宽度还不能显示全部 ARBITRARY 行，
			// 暂时保持部分显示，不对 WORD_SMART 做试排版。
			return false;
		} else {
			// 文本或可见变体绕过 SpxSayBubble 接口被外部修改，旧缓存已经失效。
			text_is_truncated = false;
			ideal_requirement_probe_attempted = false;
		}
	}

	// 先切回自然断词并应用当前位置实际允许的目标宽度，但暂时保留当前高度。
	// 等下一帧完成换行后，再依据新的完整行数决定是否恢复自然高度。
	if (p_label->get_autowrap_mode() != TextServer::AUTOWRAP_WORD_SMART) {
		p_label->set_autowrap_mode(TextServer::AUTOWRAP_WORD_SMART);
		changed = true;
		needs_remeasure = true;
	}

	if (!Math::is_equal_approx(minimum_size.x, target_width)) {
		p_label->set_custom_minimum_size(
				Size2(target_width, minimum_size.y));
		changed = true;
		needs_remeasure = true;
	}

	if (changed) {
		p_label->update_minimum_size();
	}

	if (needs_remeasure) {
		// 下一轮仍走首选布局阶段，届时 Label 已按 target_width 完成重新断行。
		preferred_layout_refit_requested = true;
		return true;
	}

	const int line_count = p_label->get_line_count();
	if (line_count <= 0) {
		return changed;
	}

	remember_full_display_requirement(p_variant, p_label);

	// 高度同样直接计算目标值，避免先恢复完整高度、下一帧再截断造成闪烁。
	const int max_lines =
			get_max_lines_that_fit(p_label, available_text_height);

	changed = false;
	if (max_lines >= line_count) {
		text_is_truncated = false;
		if (p_label->get_max_lines_visible() != -1) {
			p_label->set_max_lines_visible(-1);
			changed = true;
		}
		if (p_label->get_text_overrun_behavior() !=
				TextServer::OVERRUN_NO_TRIMMING) {
			p_label->set_text_overrun_behavior(TextServer::OVERRUN_NO_TRIMMING);
			changed = true;
		}
		const real_t full_text_height =
				get_text_height(p_label, line_count);
		if (!Math::is_equal_approx(minimum_size.y, full_text_height)) {
			// 保留明确的完整文本高度，避免 Container 延迟排版期间 Label
			// 暂时变成 0 高度，从上边界恢复时出现一帧空白气泡。
			p_label->set_custom_minimum_size(
					Size2(target_width, full_text_height));
			changed = true;
		}
	} else {
		text_is_truncated = true;
		if (p_label->get_autowrap_mode() != TextServer::AUTOWRAP_ARBITRARY) {
			p_label->set_autowrap_mode(TextServer::AUTOWRAP_ARBITRARY);
			changed = true;
		}
		if (p_label->get_max_lines_visible() != max_lines) {
			p_label->set_max_lines_visible(max_lines);
			changed = true;
		}
		if (p_label->get_text_overrun_behavior() !=
				TextServer::OVERRUN_TRIM_ELLIPSIS) {
			p_label->set_text_overrun_behavior(TextServer::OVERRUN_TRIM_ELLIPSIS);
			changed = true;
		}
		const real_t target_height = get_text_height(p_label, max_lines);
		if (!Math::is_equal_approx(minimum_size.y, target_height)) {
			p_label->set_custom_minimum_size(
					Size2(target_width, target_height));
			changed = true;
		}
	}

	if (changed) {
		p_label->update_minimum_size();
	}
	return changed;
}

Control *SpxSayBubble::Internal::find_active_variant(Label *&r_label) const {
	r_label = nullptr;
	for (int index = 0; index < VARIANT_COUNT; ++index) {
		Control *variant = get_variant(static_cast<SpxSayBubbleType>(index));
		if (variant == nullptr || !variant->is_visible()) {
			continue;
		}

		Label *label = get_label(static_cast<SpxSayBubbleType>(index));
		if (label != nullptr) {
			r_label = label;
			return variant;
		}
	}
	return nullptr;
}

bool SpxSayBubble::Internal::fit_active_text(Control *p_variant, Label *p_label) {
	LayoutContext context;
	if (!get_layout_context(p_variant, p_label, context)) {
		return false;
	}

	// 这个变换包含根节点、CanvasLayer 以及 viewport 的画布变换，结果可以直接
	// 与 viewport 的逻辑像素矩形比较；窗口 override 的物理尺寸不会混进来。
	const Rect2 &bounds = context.bounds;
	const Rect2 &variant_rect_InViewport = context.variant_rect_InViewport;
	const real_t left_overflow =
			MAX((real_t)0.0, bounds.position.x - variant_rect_InViewport.position.x);
	const real_t right_overflow =
			MAX((real_t)0.0, variant_rect_InViewport.get_end().x - bounds.get_end().x);
	const auto get_correctable_overflow =
			[](Control::GrowDirection p_grow, real_t p_begin_overflow,
					real_t p_end_overflow) {
				if (p_grow == Control::GROW_DIRECTION_BEGIN) {
					return p_begin_overflow;
				}
				if (p_grow == Control::GROW_DIRECTION_END) {
					return p_end_overflow;
				}

				// BOTH 以中心为锚点，尺寸减少 delta 时两侧各收回 delta / 2。
				return (real_t)2.0 * MAX(p_begin_overflow, p_end_overflow);
			};
	// 锚点越过非生长侧边界时，改变尺寸无法修正该侧溢出。继续收窄只会
	// 让文本反复重排，因此仅处理当前 GrowDirection 真正能修正的方向。
	const real_t horizontal_overflow = get_correctable_overflow(
			p_variant->get_h_grow_direction(), left_overflow, right_overflow);

	// overflow 是 viewport 像素，Label 尺寸是本地坐标，先按真实画布缩放换算。
	const real_t label_scale_x = context.label_scale_x;
	const real_t label_scale_y = context.label_scale_y;

	// 先处理宽度约束，Label 的换行宽度和最小尺寸会影响 VBoxContainer 的最终尺寸。
	if (horizontal_overflow > CMP_EPSILON) {
		const real_t current_width =
				MAX(p_label->get_size().x, p_label->get_combined_minimum_size().x);
		const real_t target_width =
				MAX(MINIMUM_TEXT_WIDTH,
						Math::floor(current_width - horizontal_overflow / label_scale_x));
		const Size2 minimum_size = p_label->get_custom_minimum_size();
		if (target_width < current_width - CMP_EPSILON &&
				!Math::is_equal_approx(minimum_size.x, target_width)) {
			// 已截断的文本继续收窄时保持 ARBITRARY。若在边界附近每次都切回
			// WORD_SMART 更新缓存，下一帧又会切回 ARBITRARY，造成可见闪烁。
			if (!text_is_truncated) {
				p_label->set_autowrap_mode(TextServer::AUTOWRAP_WORD_SMART);
			}
			p_label->set_custom_minimum_size(Size2(target_width, minimum_size.y));
			p_label->update_minimum_size();
			return true;
		}
	}

	if (p_label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART) {
		remember_full_display_requirement(p_variant, p_label);
		if (text_is_truncated) {
			// 收窄宽度后先用 WORD_SMART 更新完整显示门槛，再回到截断时使用的
			// ARBITRARY 模式；当前最大可见行数和高度保持不变。
			p_label->set_autowrap_mode(TextServer::AUTOWRAP_ARBITRARY);
			p_label->update_minimum_size();
			return true;
		}
	}

	// 宽度已经受限后，换行可能使气泡向锚点上方增长。锚点不能移动，因此超高时
	// 改为按任意字符边界换行，尽量填满每个可见行。
	const real_t top_overflow =
			MAX((real_t)0.0, bounds.position.y - variant_rect_InViewport.position.y);
	const real_t bottom_overflow =
			MAX((real_t)0.0, variant_rect_InViewport.get_end().y - bounds.get_end().y);
	const real_t vertical_overflow = get_correctable_overflow(
			p_variant->get_v_grow_direction(), top_overflow, bottom_overflow);
	if (vertical_overflow <= CMP_EPSILON) {
		return false;
	}

	if (p_label->get_autowrap_mode() != TextServer::AUTOWRAP_ARBITRARY) {
		// 使用当前 WORD_SMART 排版先给出保守的可见行数，切换模式的这一帧也
		// 保持省略状态；下一轮再按 ARBITRARY 的真实行数精确修正。
		const int line_count = MAX(1, p_label->get_line_count());
		const int line_height = MAX(1, p_label->get_line_height());
		const real_t target_height = MAX(
				(real_t)line_height,
				Math::floor(p_label->get_size().y -
						vertical_overflow / label_scale_y));
		const int max_lines =
				get_max_lines_that_fit(p_label, target_height);
		p_label->set_autowrap_mode(TextServer::AUTOWRAP_ARBITRARY);
		p_label->set_max_lines_visible(max_lines);
		p_label->set_text_overrun_behavior(
				TextServer::OVERRUN_TRIM_ELLIPSIS);
		const Size2 minimum_size = p_label->get_custom_minimum_size();
		p_label->set_custom_minimum_size(
				Size2(minimum_size.x, get_text_height(p_label, max_lines)));
		text_is_truncated = max_lines < line_count;
		p_label->update_minimum_size();
		return true;
	}

	const int line_count = p_label->get_line_count();
	const int line_height = MAX(1, p_label->get_line_height());
	const real_t target_height = MAX(
			(real_t)line_height,
			Math::floor(p_label->get_size().y -
					vertical_overflow / label_scale_y));
	const int max_lines =
			get_max_lines_that_fit(p_label, target_height);
	if (line_count <= 1 || max_lines >= line_count ||
			p_label->get_max_lines_visible() == max_lines) {
		return false;
	}

	const Size2 minimum_size = p_label->get_custom_minimum_size();
	p_label->set_max_lines_visible(max_lines);
	p_label->set_text_overrun_behavior(TextServer::OVERRUN_TRIM_ELLIPSIS);
	p_label->set_custom_minimum_size(
			Size2(minimum_size.x, get_text_height(p_label, max_lines)));
	text_is_truncated = true;
	p_label->update_minimum_size();
	return true;
}

void SpxSayBubble::set_label_text(SpxSayBubbleType p_type, const String &p_text) {
	data->set_label_text(p_type, p_text);
}

void SpxSayBubble::Internal::set_label_text(SpxSayBubbleType p_type,
		const String &p_text) {
	Label *label = get_label(p_type);
	ERR_FAIL_NULL_MSG(label, "The selected SpxSayBubble variant has no Label node.");

	invalidate_full_display_requirements();
	for (int index = 0; index < VARIANT_COUNT; ++index) {
		if (Control *variant = get_variant(static_cast<SpxSayBubbleType>(index))) {
			variant->set_visible(index == static_cast<int>(p_type));
		}
	}

	label->set_text(p_text);
	// 新文本必须从理想宽度和完整高度重新测量，不能继承上一段文本的收窄或省略状态。
	queue_preferred_layout_refit();
}

Control *SpxSayBubble::Internal::get_variant(SpxSayBubbleType p_type) const {
	const int index = static_cast<int>(p_type);
	ERR_FAIL_INDEX_V(index, VARIANT_COUNT, nullptr);
	return Object::cast_to<Control>(
			owner->get_node_or_null(NodePath(VARIANT_PATHS[index])));
}

Label *SpxSayBubble::Internal::get_label(SpxSayBubbleType p_type) const {
	const int index = static_cast<int>(p_type);
	ERR_FAIL_INDEX_V(index, VARIANT_COUNT, nullptr);
	return Object::cast_to<Label>(
			owner->get_node_or_null(NodePath(VARIANT_LABEL_PATHS[index])));
}
