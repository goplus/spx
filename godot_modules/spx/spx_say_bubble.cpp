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
#include "spx_say_bubble_overlap_manager.h"

#include "scene/gui/label.h"
#include "scene/main/scene_tree.h"
#include "scene/main/viewport.h"
#include "scene/resources/text_paragraph.h"

namespace spx_say_bubble_detail
{
	namespace config
	{
		constexpr real_t VIEWPORT_INSET = 4.0;
		constexpr real_t MINIMUM_TEXT_WIDTH = 1.0;
		constexpr real_t DEFAULT_IDEAL_TEXT_WIDTH = 160.0;
		constexpr real_t FULL_DISPLAY_RECOVERY_MARGIN = 4.0;
		constexpr real_t PARTIAL_LAYOUT_GROW_HYSTERESIS = 8.0;
		// Account for Label's integer line-height rounding.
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
		constexpr int VARIANT_COUNT =
			static_cast<int>(sizeof(VARIANT_PATHS) / sizeof(*VARIANT_PATHS));
		static_assert(VARIANT_COUNT ==
					  static_cast<int>(sizeof(VARIANT_LABEL_PATHS) / sizeof(*VARIANT_LABEL_PATHS)));

	} // namespace config

	namespace text_layout
	{
		struct Measurement
		{
			int line_count = 1;
			real_t text_height = 0.0;
			real_t non_wrapped_width = 0.0;
		};

		class TextMeasurer
		{
		public:
			static int get_effective_line_spacing(Label *p_label)
			{
				ERR_FAIL_NULL_V(p_label, 0); // GCOVR_EXCL_BR_LINE
				const Ref<LabelSettings> settings = p_label->get_label_settings();
				return settings.is_valid()
						? static_cast<int>(settings->get_line_spacing())
						: p_label->get_theme_constant(SNAME("line_spacing")); // GCOVR_EXCL_BR_LINE
			}

			static int get_effective_paragraph_spacing(Label *p_label)
			{
				ERR_FAIL_NULL_V(p_label, 0); // GCOVR_EXCL_BR_LINE
				const Ref<LabelSettings> settings = p_label->get_label_settings();
				return settings.is_valid()
						? static_cast<int>(settings->get_paragraph_spacing())
						: p_label->get_theme_constant(SNAME("paragraph_spacing")); // GCOVR_EXCL_BR_LINE
			}

			explicit TextMeasurer(Label *p_label)
			{
				ERR_FAIL_NULL(p_label); // GCOVR_EXCL_BR_LINE

				const Ref<LabelSettings> settings = p_label->get_label_settings();
				font = settings.is_valid() && settings->get_font().is_valid() // GCOVR_EXCL_BR_LINE
						   ? settings->get_font()
						   : p_label->get_theme_font(SNAME("font")); // GCOVR_EXCL_BR_LINE
				if (font.is_null()) // GCOVR_EXCL_BR_LINE
				{
					return; // GCOVR_EXCL_LINE
				}

				font_size = settings.is_valid() ? settings->get_font_size()
											: p_label->get_theme_font_size(SNAME("font_size")); // GCOVR_EXCL_BR_LINE
				line_spacing = get_effective_line_spacing(p_label);
				paragraph_spacing = get_effective_paragraph_spacing(p_label);

				const Ref<StyleBox> normal_style = p_label->get_theme_stylebox(SNAME("normal")); // GCOVR_EXCL_BR_LINE
				if (normal_style.is_valid()) // GCOVR_EXCL_BR_LINE
				{
					style_size = normal_style->get_minimum_size();
				}

				TextServer::Direction direction;
				if (p_label->get_text_direction() == Control::TEXT_DIRECTION_INHERITED)
				{
					direction = p_label->is_layout_rtl() ? TextServer::DIRECTION_RTL
														 : TextServer::DIRECTION_LTR;
				}
				else
				{
					direction = static_cast<TextServer::Direction>(p_label->get_text_direction());
				}

				String text = p_label->atr(p_label->get_text());
				if (p_label->is_uppercase())
				{
					text = TS->string_to_upper(text, p_label->get_language());
				}

				const String separator = p_label->get_paragraph_separator().c_unescape();
				const PackedStringArray source_paragraphs = text.split(separator);
				BitField<TextServer::LineBreakFlag> break_flags =
					TextServer::BREAK_MANDATORY;
				if (p_label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY)
				{
					break_flags.set_flag(TextServer::BREAK_GRAPHEME_BOUND);
				}
				else
				{
					break_flags.set_flag(TextServer::BREAK_WORD_BOUND);
					break_flags.set_flag(TextServer::BREAK_ADAPTIVE);
				}
				break_flags.set_flag(TextServer::BREAK_TRIM_EDGE_SPACES);
				for (const String &paragraph_text : source_paragraphs)
				{
					Ref<TextParagraph> paragraph;
					paragraph.instantiate();
					paragraph->set_direction(direction);
					paragraph->set_alignment(p_label->get_horizontal_alignment());
					paragraph->set_justification_flags(p_label->get_justification_flags());
					paragraph->set_break_flags(break_flags);
					paragraph->set_line_spacing(line_spacing);
					paragraph->add_string(paragraph_text, font, font_size, p_label->get_language());
					paragraphs.push_back(paragraph);
				}
			} // GCOVR_EXCL_BR_LINE

			bool is_valid() const { return font.is_valid() && !paragraphs.is_empty(); } // GCOVR_EXCL_BR_LINE

			Measurement measure(real_t p_label_width)
			{
				Measurement result;
				if (!is_valid()) // GCOVR_EXCL_BR_LINE
				{
					return result; // GCOVR_EXCL_LINE
				}

				const real_t content_width =
					MAX(config::MINIMUM_TEXT_WIDTH, p_label_width - style_size.x);
				result.line_count = 0;
				result.text_height = style_size.y;

				for (int index = 0; index < paragraphs.size(); ++index)
				{
					const Ref<TextParagraph> &paragraph = paragraphs[index];
					paragraph->set_width(content_width);
					const int paragraph_lines = MAX(1, paragraph->get_line_count());
					result.line_count += paragraph_lines;
					result.text_height += paragraph->get_size().y +
										  paragraph_lines * config::LINE_HEIGHT_ROUNDING_GUARD;
					result.non_wrapped_width =
						MAX(result.non_wrapped_width,
							paragraph->get_non_wrapped_size().x + style_size.x);
				}

				const int paragraph_gaps = MAX(0, paragraphs.size() - 1);
				result.text_height += paragraph_gaps * (line_spacing + paragraph_spacing);
				result.line_count = MAX(1, result.line_count);
				return result;
			}

			real_t find_minimum_width(real_t p_minimum_width, real_t p_maximum_width,
									  real_t p_available_height)
			{
				int minimum_width = static_cast<int>(Math::ceil(p_minimum_width));
				int maximum_width = static_cast<int>(Math::floor(p_maximum_width));
				if (maximum_width < minimum_width || !is_valid() || // GCOVR_EXCL_BR_LINE
					measure(maximum_width).text_height > p_available_height + CMP_EPSILON)
				{
					return 0.0;
				}

				while (minimum_width < maximum_width)
				{
					const int middle_width = minimum_width + (maximum_width - minimum_width) / 2;
					if (measure(middle_width).text_height <= p_available_height + CMP_EPSILON)
					{
						maximum_width = middle_width;
					}
					else
					{
						minimum_width = middle_width + 1;
					}
				}
				return minimum_width;
			}

			int count_visible_paragraph_gaps(real_t p_label_width,
					int p_line_count)
			{
				if (!is_valid() || p_line_count <= 0) // GCOVR_EXCL_BR_LINE
				{
					return 0; // GCOVR_EXCL_LINE
				}

				const real_t content_width =
					MAX(config::MINIMUM_TEXT_WIDTH, p_label_width - style_size.x);
				int visible_lines = 0;
				int paragraph_gaps = 0;
				for (int index = 0; index + 1 < paragraphs.size(); ++index)
				{
					const Ref<TextParagraph> &paragraph = paragraphs[index];
					paragraph->set_width(content_width);
					visible_lines += MAX(1, paragraph->get_line_count());
					if (visible_lines >= p_line_count)
					{
						break;
					}
					++paragraph_gaps;
				}
				return paragraph_gaps;
			}

			static real_t get_text_height(Label *p_label, int p_line_count)
			{
				ERR_FAIL_NULL_V(p_label, 0.0); // GCOVR_EXCL_BR_LINE
				TextMeasurer text_measurer(p_label);
				return get_text_height(p_label, p_line_count, text_measurer);
			}

			static int get_max_lines_that_fit(Label *p_label, real_t p_available_height)
			{
				ERR_FAIL_NULL_V(p_label, 0); // GCOVR_EXCL_BR_LINE

				const int line_count = p_label->get_line_count();
				if (line_count <= 0) // GCOVR_EXCL_BR_LINE
				{
					return 0; // GCOVR_EXCL_LINE
				}

				TextMeasurer text_measurer(p_label);
				// Keep one line as an intentional fallback even when no complete line fits.
				int max_lines = 1;
				for (int lines = 2; lines <= line_count; ++lines)
				{
					if (get_text_height(p_label, lines, text_measurer) >
						p_available_height + CMP_EPSILON)
					{
						break;
					}
					max_lines = lines;
				}
				return max_lines;
			}

		private:
			static real_t get_text_height(Label *p_label, int p_line_count,
					TextMeasurer &p_text_measurer)
			{
				const int line_count = MIN(p_line_count, p_label->get_line_count());
				if (line_count <= 0) // GCOVR_EXCL_BR_LINE
				{
					return 0.0; // GCOVR_EXCL_LINE
				}

				real_t height = 0.0;
				for (int line = 0; line < line_count; ++line)
				{
					height +=
						MAX(1, p_label->get_line_height(line)) + config::LINE_HEIGHT_ROUNDING_GUARD;
				}
				height += MAX(0, line_count - 1) * get_effective_line_spacing(p_label);
				height += p_text_measurer.count_visible_paragraph_gaps(
					MAX(config::MINIMUM_TEXT_WIDTH, p_label->get_size().x), line_count) *
					get_effective_paragraph_spacing(p_label);
				return height;
			}

			Ref<Font> font;
			int font_size = Font::DEFAULT_FONT_SIZE;
			real_t line_spacing = 0.0;
			real_t paragraph_spacing = 0.0;
			Size2 style_size;
			Vector<Ref<TextParagraph>> paragraphs;
		};

	} // namespace text_layout

	namespace layout_state
	{
		struct FullDisplayRequirement
		{
			bool valid = false;
			ObjectID variant_id;
			ObjectID label_id;
			String text;
			real_t wrap_width = 0.0;
			Size2 outer_size;
		};

		class FullDisplayCache
		{
		public:
			void clear()
			{
				ideal_probe_attempted = false;
				current_requirement = FullDisplayRequirement();
				ideal_requirement = FullDisplayRequirement();
			}

			void remember(Control *p_variant, Label *p_label, real_t p_ideal_text_width)
			{
				ERR_FAIL_NULL(p_variant); // GCOVR_EXCL_BR_LINE
				ERR_FAIL_NULL(p_label); // GCOVR_EXCL_BR_LINE

				const int line_count = p_label->get_line_count();

				const Size2 minimum_size = p_label->get_custom_minimum_size();
				const real_t wrap_width =
					MAX(config::MINIMUM_TEXT_WIDTH, MAX(minimum_size.x, p_label->get_size().x));

				FullDisplayRequirement requirement;
				requirement.valid = true;
				requirement.variant_id = p_variant->get_instance_id();
				requirement.label_id = p_label->get_instance_id();
				requirement.text = p_label->get_text();
				requirement.wrap_width = wrap_width;

				// Rebuild the full height because container sizing is deferred.
				const Size2 decoration_size(
					MAX((real_t)0.0, p_variant->get_size().x - p_label->get_size().x),
					MAX((real_t)0.0, p_variant->get_size().y - p_label->get_size().y));
				const real_t full_text_height =
					text_layout::TextMeasurer::get_text_height(p_label, line_count);
				requirement.outer_size =
					Size2(decoration_size.x + wrap_width, decoration_size.y + full_text_height);

				current_requirement = requirement;
				if (Math::is_equal_approx(wrap_width, p_ideal_text_width))
				{
					ideal_requirement = requirement;
					ideal_probe_attempted = true;
				}
			}

			bool matches(const FullDisplayRequirement &p_requirement, Control *p_variant,
						 Label *p_label) const
			{
				return p_requirement.valid &&
					   p_requirement.variant_id == p_variant->get_instance_id() && // GCOVR_EXCL_BR_LINE
					   p_requirement.label_id == p_label->get_instance_id() && // GCOVR_EXCL_BR_LINE
					   p_requirement.text == p_label->get_text();
			}

			const FullDisplayRequirement &current() const { return current_requirement; }

			const FullDisplayRequirement &ideal() const { return ideal_requirement; }

			bool was_ideal_probe_attempted() const { return ideal_probe_attempted; }

			void set_ideal_probe_attempted(bool p_attempted)
			{
				ideal_probe_attempted = p_attempted;
			}

		private:
			bool ideal_probe_attempted = false;
			FullDisplayRequirement current_requirement;
			FullDisplayRequirement ideal_requirement;
		};
	} // namespace layout_state

	namespace viewport_layout
	{
		struct Context
		{
			Rect2 bounds;
			Transform2D variantInViewport;
			Rect2 variant_rect_InViewport;
			real_t label_scale_x = 0.0;
			real_t label_scale_y = 0.0;
		};

		class Geometry
		{
		public:
			static bool capture(Control *p_owner, Control *p_variant, Label *p_label,
								Context &r_context)
			{
				ERR_FAIL_NULL_V(p_owner, false); // GCOVR_EXCL_BR_LINE
				ERR_FAIL_NULL_V(p_variant, false); // GCOVR_EXCL_BR_LINE
				ERR_FAIL_NULL_V(p_label, false); // GCOVR_EXCL_BR_LINE

				Viewport *viewport = p_owner->get_viewport();
				if (viewport == nullptr || // GCOVR_EXCL_BR_LINE
					!is_anchor_inside_viewport(p_owner, viewport))
				{
					return false;
				}

				r_context.bounds = viewport->get_visible_rect().grow(-config::VIEWPORT_INSET);
				if (r_context.bounds.size.x <= 0 || r_context.bounds.size.y <= 0)
				{
					return false;
				}

				r_context.variantInViewport = p_variant->get_global_transform_with_canvas();
				r_context.variant_rect_InViewport =
					r_context.variantInViewport.xform(Rect2(Vector2(), p_variant->get_size()));

				const Transform2D labelInViewport = p_label->get_global_transform_with_canvas();
				r_context.label_scale_x = labelInViewport.basis_xform(Vector2(1, 0)).length();
				r_context.label_scale_y = labelInViewport.basis_xform(Vector2(0, 1)).length();
				return r_context.label_scale_x > CMP_EPSILON &&
					   r_context.label_scale_y > CMP_EPSILON;
			}

			static real_t get_available_extent(Control::GrowDirection p_grow, real_t p_begin,
											   real_t p_end, real_t p_bound_begin,
											   real_t p_bound_end)
			{
				if (p_grow == Control::GROW_DIRECTION_BEGIN)
				{
					return p_end - p_bound_begin;
				}
				if (p_grow == Control::GROW_DIRECTION_END)
				{
					return p_bound_end - p_begin;
				}

				const real_t center = (p_begin + p_end) * 0.5;
				return (real_t)2.0 * MIN(center - p_bound_begin, p_bound_end - center);
			}

			static real_t get_correctable_overflow(Control::GrowDirection p_grow,
												   real_t p_begin_overflow, real_t p_end_overflow)
			{
				if (p_grow == Control::GROW_DIRECTION_BEGIN)
				{
					return p_begin_overflow;
				}
				if (p_grow == Control::GROW_DIRECTION_END)
				{
					return p_end_overflow;
				}

				// BOTH splits a size change equally across both sides.
				return (real_t)2.0 * MAX(p_begin_overflow, p_end_overflow);
			}

		private:
			static bool is_anchor_inside_viewport(Control *p_bubble, Viewport *p_viewport)
			{
				ERR_FAIL_NULL_V(p_bubble, false); // GCOVR_EXCL_BR_LINE
				ERR_FAIL_NULL_V(p_viewport, false); // GCOVR_EXCL_BR_LINE

				// Resizing cannot fix overflow while preserving an offscreen anchor.
				const Vector2 anchor_InViewport =
					p_bubble->get_global_transform_with_canvas().xform(Vector2());
				return p_viewport->get_visible_rect().has_point(anchor_InViewport);
			}
		};
	} // namespace viewport_layout

	namespace layout_engine
	{
		class TextViewportFitter
		{
		public:
			bool set_auto_expand_to_fit(bool p_enabled)
			{
				if (auto_expand_to_fit == p_enabled)
				{
					return false;
				}

				auto_expand_to_fit = p_enabled;
				last_auto_expand_probe_width = 0.0;
				last_auto_expand_probe_line_capacity = 0;
				if (!p_enabled)
				{
					expanded_text_width = 0.0;
				}
				return true;
			}

			bool is_auto_expand_to_fit() const { return auto_expand_to_fit; }

			bool set_max_auto_expand_width(real_t p_width)
			{
				const real_t width = MAX((real_t)0.0, p_width);
				if (Math::is_equal_approx(max_auto_expand_width, width))
				{
					return false;
				}

				max_auto_expand_width = width;
				last_auto_expand_probe_width = 0.0;
				last_auto_expand_probe_line_capacity = 0;
				if (max_auto_expand_width > 0.0 && expanded_text_width > max_auto_expand_width)
				{
					expanded_text_width = max_auto_expand_width;
				}
				return true;
			}

			real_t get_max_auto_expand_width() const { return max_auto_expand_width; }

			bool set_ideal_text_width(real_t p_width)
			{
				const real_t width = MAX(config::MINIMUM_TEXT_WIDTH, p_width);
				if (Math::is_equal_approx(ideal_text_width, width))
				{
					return false;
				}

				ideal_text_width = width;
				invalidate();
				return true;
			}

			real_t get_ideal_text_width() const { return ideal_text_width; }

			void invalidate()
			{
				text_is_truncated = false;
				expanded_text_width = 0.0;
				last_auto_expand_probe_width = 0.0;
				last_auto_expand_probe_line_capacity = 0;
				full_display_cache.clear();
			}

			bool restore_preferred_layout(Control *p_owner, Control *p_variant, Label *p_label,
										  bool &r_preferred_refit_requested);
			bool fit_active_text(Control *p_owner, Control *p_variant, Label *p_label);

		private:
			bool auto_expand_to_fit = true;
			real_t ideal_text_width = config::DEFAULT_IDEAL_TEXT_WIDTH;
			real_t max_auto_expand_width = 0.0;
			real_t expanded_text_width = 0.0;
			real_t last_auto_expand_probe_width = 0.0;
			int last_auto_expand_probe_line_capacity = 0;
			bool text_is_truncated = false;
			layout_state::FullDisplayCache full_display_cache;
		};
	} // namespace layout_engine
} // namespace spx_say_bubble_detail

using namespace spx_say_bubble_detail;
using namespace spx_say_bubble_detail::config;

class SpxSayBubble::Internal
{
public:
	explicit Internal(SpxSayBubble *p_owner) : owner(p_owner) {}

	void notification(int p_what);
	void set_label_text(SpxSayBubbleType p_type, const String &p_text,
			int64_t p_speech_sequence);
	int64_t get_speech_sequence() const;
	void set_fit_text_to_viewport(bool p_enabled);
	bool is_fit_text_to_viewport() const;
	void set_auto_expand_to_fit(bool p_enabled);
	bool is_auto_expand_to_fit() const;
	void set_max_auto_expand_width(real_t p_width);
	real_t get_max_auto_expand_width() const;
	void set_ideal_text_width(real_t p_width);
	real_t get_ideal_text_width() const;

	void connect_layout_signals();
	void queue_preferred_layout_refit();
	void queue_layout();
	void perform_layout();
	bool has_pending_content_layout() const;

private:
	Control *find_active_variant(Label *&r_label) const;
	Control *get_variant(SpxSayBubbleType p_type) const;
	Label *get_label(SpxSayBubbleType p_type) const;

	SpxSayBubble *owner = nullptr;
	bool layout_queued = false;
	bool layout_running = false;
	bool content_layout_pending = false;
	bool fit_text_to_viewport = true;
	bool preferred_layout_refit_requested = false;
	layout_engine::TextViewportFitter text_fitter;
	SpxSayBubbleOverlapManager overlap_manager;

	SpxSayBubbleType current_type;
	String current_text;
	int64_t current_speech_sequence = 0;
	bool has_content = false;
};

SpxSayBubble::SpxSayBubble() : data(std::make_unique<Internal>(this)) {}

SpxSayBubble::~SpxSayBubble() {}

void SpxSayBubble::_bind_methods()
{
	ClassDB::bind_method(D_METHOD("set_fit_text_to_viewport", "enabled"),
						 &SpxSayBubble::set_fit_text_to_viewport);
	ClassDB::bind_method(D_METHOD("is_fit_text_to_viewport"),
						 &SpxSayBubble::is_fit_text_to_viewport);
	ADD_PROPERTY(PropertyInfo(Variant::BOOL, "fit_text_to_viewport"), "set_fit_text_to_viewport",
				 "is_fit_text_to_viewport");

	ClassDB::bind_method(D_METHOD("set_auto_expand_to_fit", "enabled"),
						 &SpxSayBubble::set_auto_expand_to_fit);
	ClassDB::bind_method(D_METHOD("is_auto_expand_to_fit"),
						 &SpxSayBubble::is_auto_expand_to_fit);
	ADD_PROPERTY(PropertyInfo(Variant::BOOL, "auto_expand_to_fit"),
				 "set_auto_expand_to_fit", "is_auto_expand_to_fit");

	ClassDB::bind_method(D_METHOD("set_max_auto_expand_width", "width"),
						 &SpxSayBubble::set_max_auto_expand_width);
	ClassDB::bind_method(D_METHOD("get_max_auto_expand_width"),
						 &SpxSayBubble::get_max_auto_expand_width);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "max_auto_expand_width",
							  PROPERTY_HINT_RANGE,
							  "0,800,1,or_greater,suffix:px"),
				 "set_max_auto_expand_width", "get_max_auto_expand_width");

	ClassDB::bind_method(D_METHOD("set_ideal_text_width", "width"),
						 &SpxSayBubble::set_ideal_text_width);
	ClassDB::bind_method(D_METHOD("get_ideal_text_width"),
						 &SpxSayBubble::get_ideal_text_width);
	ADD_PROPERTY(PropertyInfo(Variant::FLOAT, "ideal_text_width",
							  PROPERTY_HINT_RANGE,
							  "1,400,1,or_greater,suffix:px"),
				 "set_ideal_text_width", "get_ideal_text_width");
}

void SpxSayBubble::_notification(int p_what)
{
	data->notification(p_what);
}

void SpxSayBubble::queue_layout_callback()
{
	data->queue_layout();
}

void SpxSayBubble::queue_preferred_layout_refit_callback()
{
	data->queue_preferred_layout_refit();
}

void SpxSayBubble::perform_layout_callback()
{
	data->perform_layout();
}

bool SpxSayBubble::has_pending_content_layout() const
{
	return data->has_pending_content_layout();
}

void SpxSayBubble::Internal::notification(int p_what)
{
	switch (p_what)
	{
	case NOTIFICATION_ENTER_TREE:
		owner->set_notify_transform(true);
		break;
	case NOTIFICATION_READY:
		connect_layout_signals();
		queue_preferred_layout_refit();
		break;
	case NOTIFICATION_TRANSFORM_CHANGED:
		queue_preferred_layout_refit();
		break;
	case NOTIFICATION_THEME_CHANGED:
		text_fitter.invalidate();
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

void SpxSayBubble::set_fit_text_to_viewport(bool p_enabled)
{
	data->set_fit_text_to_viewport(p_enabled);
}

bool SpxSayBubble::is_fit_text_to_viewport() const
{
	return data->is_fit_text_to_viewport();
}

void SpxSayBubble::set_auto_expand_to_fit(bool p_enabled)
{
	data->set_auto_expand_to_fit(p_enabled);
}

bool SpxSayBubble::is_auto_expand_to_fit() const
{
	return data->is_auto_expand_to_fit();
}

void SpxSayBubble::set_max_auto_expand_width(real_t p_width)
{
	data->set_max_auto_expand_width(p_width);
}

real_t SpxSayBubble::get_max_auto_expand_width() const
{
	return data->get_max_auto_expand_width();
}

void SpxSayBubble::set_ideal_text_width(real_t p_width)
{
	data->set_ideal_text_width(p_width);
}

real_t SpxSayBubble::get_ideal_text_width() const
{
	return data->get_ideal_text_width();
}

void SpxSayBubble::Internal::set_fit_text_to_viewport(bool p_enabled)
{
	if (fit_text_to_viewport == p_enabled)
	{
		return;
	}
	fit_text_to_viewport = p_enabled;
	if (p_enabled)
	{
		queue_preferred_layout_refit();
	}
}

bool SpxSayBubble::Internal::is_fit_text_to_viewport() const
{
	return fit_text_to_viewport;
}

void SpxSayBubble::Internal::set_auto_expand_to_fit(bool p_enabled)
{
	if (!text_fitter.set_auto_expand_to_fit(p_enabled))
	{
		return;
	}
	queue_preferred_layout_refit();
}

bool SpxSayBubble::Internal::is_auto_expand_to_fit() const
{
	return text_fitter.is_auto_expand_to_fit();
}

void SpxSayBubble::Internal::set_max_auto_expand_width(real_t p_width)
{
	if (!text_fitter.set_max_auto_expand_width(p_width))
	{
		return;
	}
	queue_preferred_layout_refit();
}

real_t SpxSayBubble::Internal::get_max_auto_expand_width() const
{
	return text_fitter.get_max_auto_expand_width();
}

void SpxSayBubble::Internal::set_ideal_text_width(real_t p_width)
{
	if (!text_fitter.set_ideal_text_width(p_width))
	{
		return;
	}
	queue_preferred_layout_refit();
}

real_t SpxSayBubble::Internal::get_ideal_text_width() const
{
	return text_fitter.get_ideal_text_width();
}

void SpxSayBubble::Internal::connect_layout_signals()
{
	const Callable queue_layout_callable =
		callable_mp(owner, &SpxSayBubble::queue_layout_callback);
	const Callable queue_preferred_layout_refit_callable =
		callable_mp(owner, &SpxSayBubble::queue_preferred_layout_refit_callback);

	for (int index = 0; index < VARIANT_COUNT; ++index)
	{
		Control *variant = get_variant(static_cast<SpxSayBubbleType>(index));
		if (variant == nullptr)
		{
			continue;
		}

		variant->connect(SNAME("visibility_changed"), // GCOVR_EXCL_BR_LINE
						 queue_preferred_layout_refit_callable); // GCOVR_EXCL_BR_LINE
		variant->connect(SNAME("resized"), queue_layout_callable); // GCOVR_EXCL_BR_LINE

		if (Label *label = get_label(static_cast<SpxSayBubbleType>(index)))
		{
			label->connect(SNAME("minimum_size_changed"), queue_layout_callable); // GCOVR_EXCL_BR_LINE
		}
	}

	if (Viewport *viewport = owner->get_viewport()) // GCOVR_EXCL_BR_LINE
	{
		viewport->connect(SNAME("size_changed"), // GCOVR_EXCL_BR_LINE
						  queue_preferred_layout_refit_callable); // GCOVR_EXCL_BR_LINE
	}
}

void SpxSayBubble::Internal::queue_preferred_layout_refit()
{
	preferred_layout_refit_requested = true;
	queue_layout();
}

void SpxSayBubble::Internal::queue_layout()
{
	if (layout_queued || layout_running || !owner->is_inside_tree()) // GCOVR_EXCL_BR_LINE
	{
		return;
	}
	layout_queued = true;
	// Container minimum sizes settle on the next frame.
	owner->get_tree()->connect(SNAME("process_frame"), // GCOVR_EXCL_BR_LINE
							   callable_mp(owner, &SpxSayBubble::perform_layout_callback),
							   CONNECT_ONE_SHOT);
}

void SpxSayBubble::Internal::perform_layout()
{
	layout_queued = false;
	if (layout_running || !owner->is_inside_tree()) // GCOVR_EXCL_BR_LINE
	{
		return; // GCOVR_EXCL_LINE
	}

	layout_running = true;
	bool layout_changed = false;
	Label *label = nullptr;
	Control *variant = find_active_variant(label);
	if (fit_text_to_viewport && variant != nullptr && label != nullptr) // GCOVR_EXCL_BR_LINE
	{
		if (preferred_layout_refit_requested)
		{
			preferred_layout_refit_requested = false;
			layout_changed = text_fitter.restore_preferred_layout(
				owner, variant, label, preferred_layout_refit_requested);
		}
		else
		{
			layout_changed = text_fitter.fit_active_text(
				owner, variant, label);
		}
	}

	layout_running = false;

	if (layout_changed)
	{
		queue_layout();
	}
	else
	{
		content_layout_pending = false;
		overlap_manager.apply_requested_promotion(owner);
		if (overlap_manager.is_promotion_pending())
		{
			queue_layout();
		}
	}
}

bool SpxSayBubble::Internal::has_pending_content_layout() const
{
	return content_layout_pending;
}

bool spx_say_bubble_detail::layout_engine::TextViewportFitter::restore_preferred_layout(
	Control *p_owner, Control *p_variant, Label *p_label,
	bool &preferred_layout_refit_requested)
{
	bool changed = false;
	bool needs_remeasure = false;
	if (p_label->get_autowrap_mode() == TextServer::AUTOWRAP_OFF)
	{
		const Size2 minimum_size = p_label->get_custom_minimum_size();
		p_label->set_autowrap_mode(TextServer::AUTOWRAP_WORD_SMART);
		p_label->set_custom_minimum_size(
				Size2(ideal_text_width, minimum_size.y));
		p_label->update_minimum_size();
		preferred_layout_refit_requested = true;
		return true;
	}

	viewport_layout::Context context;
	if (!viewport_layout::Geometry::capture(
			p_owner, p_variant, p_label, context))
	{
		return false;
	}

	const Rect2 &bounds = context.bounds;
	const Transform2D &VariantInViewport = context.variantInViewport;
	const Rect2 &variant_rect_InViewport = context.variant_rect_InViewport;
	const real_t label_scale_x = context.label_scale_x;
	const real_t label_scale_y = context.label_scale_y;

	const real_t decoration_width_InViewport =
		MAX((real_t)0.0,
			variant_rect_InViewport.size.x - p_label->get_size().x * label_scale_x);
	const real_t available_outer_width_InViewport =
		viewport_layout::Geometry::get_available_extent(
			p_variant->get_h_grow_direction(),
			variant_rect_InViewport.position.x,
			variant_rect_InViewport.get_end().x,
			bounds.position.x, bounds.get_end().x);
	const real_t decoration_height_InViewport =
		MAX((real_t)0.0,
			variant_rect_InViewport.size.y - p_label->get_size().y * label_scale_y);
	const real_t available_outer_height_InViewport =
		viewport_layout::Geometry::get_available_extent(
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

	const auto requirement_matches =
		[this, p_variant, p_label](
			const layout_state::FullDisplayRequirement &p_requirement)
	{
		return full_display_cache.matches(
			p_requirement, p_variant, p_label);
	};
	const auto requirement_fits =
		[&VariantInViewport, available_outer_width_InViewport,
		 available_outer_height_InViewport](
			const layout_state::FullDisplayRequirement &p_requirement,
			real_t p_horizontal_margin)
	{
		const Size2 required_size_InViewport =
			VariantInViewport
				.xform(Rect2(Vector2(), p_requirement.outer_size))
				.size;
		return available_outer_width_InViewport + CMP_EPSILON >=
				   required_size_InViewport.x + p_horizontal_margin &&
			   available_outer_height_InViewport + CMP_EPSILON >=
				   required_size_InViewport.y +
					   FULL_DISPLAY_RECOVERY_MARGIN;
	};

	const real_t available_width =
		MAX(MINIMUM_TEXT_WIDTH, Math::floor(available_text_width));
	real_t maximum_expanded_width = available_width;
	if (max_auto_expand_width > 0.0)
	{
		maximum_expanded_width = MIN(
			maximum_expanded_width,
			MAX(ideal_text_width, max_auto_expand_width));
	}

	if (expanded_text_width > ideal_text_width && // GCOVR_EXCL_BR_LINE
		requirement_matches(full_display_cache.ideal()) && // GCOVR_EXCL_BR_LINE
		requirement_fits(full_display_cache.ideal(),
						 FULL_DISPLAY_RECOVERY_MARGIN))
	{
		// Keep expanded width until the preferred layout fits with margin.
		expanded_text_width = 0.0;
	}

	real_t target_width = MIN(available_width, ideal_text_width);
	if (auto_expand_to_fit && expanded_text_width > ideal_text_width)
	{
		target_width = MIN(expanded_text_width, maximum_expanded_width);
	}
	if (text_is_truncated &&
		p_label->get_autowrap_mode() == TextServer::AUTOWRAP_ARBITRARY)
	{
		const real_t current_width =
			MAX(MINIMUM_TEXT_WIDTH, minimum_size.x);
		const bool width_must_shrink =
			target_width < current_width - CMP_EPSILON;
		const bool width_can_grow =
			target_width >=
				current_width + PARTIAL_LAYOUT_GROW_HYSTERESIS ||
			Math::is_equal_approx(target_width, ideal_text_width);
		if (!width_must_shrink && !width_can_grow)
		{
			target_width = current_width;
		}

		if (!Math::is_equal_approx(current_width, target_width))
		{
			p_label->set_custom_minimum_size(
				Size2(target_width, minimum_size.y));
			p_label->update_minimum_size();
			preferred_layout_refit_requested = true;
			return true;
		}

		// Change height only when another complete line fits.
		const int partial_line_count = p_label->get_line_count();
		const int partial_max_lines =
			text_layout::TextMeasurer::get_max_lines_that_fit(
				p_label, available_text_height);
		const real_t partial_text_height =
			text_layout::TextMeasurer::get_text_height(
				p_label, partial_max_lines);

		bool partial_layout_changed = false;
		if (p_label->get_max_lines_visible() != partial_max_lines)
		{
			p_label->set_max_lines_visible(partial_max_lines);
			partial_layout_changed = true;
		}
		if (p_label->get_text_overrun_behavior() !=
			TextServer::OVERRUN_TRIM_ELLIPSIS)
		{
			p_label->set_text_overrun_behavior(
				TextServer::OVERRUN_TRIM_ELLIPSIS);
			partial_layout_changed = true;
		}
		if (!Math::is_equal_approx(minimum_size.y, partial_text_height))
		{
			p_label->set_custom_minimum_size(
				Size2(target_width, partial_text_height));
			partial_layout_changed = true;
		}
		if (partial_layout_changed)
		{
			p_label->update_minimum_size();
			preferred_layout_refit_requested = true;
			return true;
		}

		const bool ideal_matches =
			requirement_matches(full_display_cache.ideal());
		const bool current_matches =
			requirement_matches(full_display_cache.current());
		const bool current_matches_target =
			current_matches &&
			Math::is_equal_approx(
				full_display_cache.current().wrap_width, target_width);
		const bool auto_expand_capacity_increased =
			last_auto_expand_probe_width <= 0.0 ||
			maximum_expanded_width >=
				last_auto_expand_probe_width + PARTIAL_LAYOUT_GROW_HYSTERESIS ||
			partial_max_lines > last_auto_expand_probe_line_capacity;
		const bool can_retry_auto_expand =
			auto_expand_to_fit && auto_expand_capacity_increased &&
			maximum_expanded_width >=
				current_width + PARTIAL_LAYOUT_GROW_HYSTERESIS;
		const layout_state::FullDisplayRequirement *recovery_requirement =
			nullptr;

		// Prefer ideal-width recovery, then the current complete layout.
		if (ideal_matches &&
			requirement_fits(full_display_cache.ideal(),
							 FULL_DISPLAY_RECOVERY_MARGIN))
		{
			recovery_requirement = &full_display_cache.ideal();
		}
		else if (current_matches_target &&
				 requirement_fits(full_display_cache.current(), 0.0))
		{
			recovery_requirement = &full_display_cache.current();
		}

		if (recovery_requirement != nullptr)
		{
			target_width = recovery_requirement->wrap_width;
		}
		else if (!ideal_matches &&
				 !full_display_cache.was_ideal_probe_attempted() &&
				 available_text_width * label_scale_x >=
					 ideal_text_width * label_scale_x +
						 FULL_DISPLAY_RECOVERY_MARGIN)
		{
			// Probe the ideal layout once, then reuse its cached requirement.
			full_display_cache.set_ideal_probe_attempted(true);
			target_width = ideal_text_width;
		}
		else if (partial_max_lines >= partial_line_count && // GCOVR_EXCL_BR_LINE
				 !current_matches_target) // GCOVR_EXCL_BR_LINE
		{
			// Retry natural wrapping at the current width.
		}
		else if (can_retry_auto_expand)
		{
			// Retry only after enough extra width is available to avoid edge jitter.
			text_is_truncated = false;
		}
		else if (ideal_matches || current_matches_target) // GCOVR_EXCL_BR_LINE
		{
			return false;
		}
		else if (current_matches)
		{
			return false;
		}
		else
		{
			text_is_truncated = false;
			full_display_cache.set_ideal_probe_attempted(false);
		}
		}

	// Apply width first; line wrapping settles before height is restored.
	if (p_label->get_autowrap_mode() != TextServer::AUTOWRAP_WORD_SMART)
	{
		p_label->set_autowrap_mode(TextServer::AUTOWRAP_WORD_SMART);
		changed = true;
		needs_remeasure = true;
	}

	if (!Math::is_equal_approx(minimum_size.x, target_width))
	{
		p_label->set_custom_minimum_size(
			Size2(target_width, minimum_size.y));
		changed = true;
		needs_remeasure = true;
	}

	if (changed)
	{
		p_label->update_minimum_size();
	}

	if (needs_remeasure)
	{
		preferred_layout_refit_requested = true;
		return true;
	}

	const int line_count = p_label->get_line_count();
	if (line_count <= 0) // GCOVR_EXCL_BR_LINE
	{
		return changed; // GCOVR_EXCL_LINE
	}

	full_display_cache.remember(p_variant, p_label, ideal_text_width);

	const int max_lines =
		text_layout::TextMeasurer::get_max_lines_that_fit(
			p_label, available_text_height);

	if (max_lines < line_count && auto_expand_to_fit && // GCOVR_EXCL_BR_LINE
		maximum_expanded_width > target_width + CMP_EPSILON)
	{
		last_auto_expand_probe_width = maximum_expanded_width;
		last_auto_expand_probe_line_capacity = max_lines;
		text_layout::TextMeasurer text_measurer(p_label);
		const real_t expanded_width = text_measurer.find_minimum_width(
			target_width + 1.0, maximum_expanded_width,
			available_text_height);
		if (expanded_width > target_width + CMP_EPSILON)
		{
			expanded_text_width = expanded_width;
			text_is_truncated = false;
			p_label->set_max_lines_visible(-1);
			p_label->set_text_overrun_behavior(
				TextServer::OVERRUN_NO_TRIMMING);
			p_label->set_custom_minimum_size(
				Size2(expanded_text_width, minimum_size.y));
			p_label->update_minimum_size();
			preferred_layout_refit_requested = true;
			return true;
		} // GCOVR_EXCL_BR_LINE
		} // GCOVR_EXCL_BR_LINE

	changed = false;
	if (max_lines >= line_count)
	{
		text_is_truncated = false;
		if (p_label->get_max_lines_visible() != -1)
		{
			p_label->set_max_lines_visible(-1);
			changed = true;
		}
		if (p_label->get_text_overrun_behavior() !=
			TextServer::OVERRUN_NO_TRIMMING)
		{
			p_label->set_text_overrun_behavior(TextServer::OVERRUN_NO_TRIMMING);
			changed = true;
		}
		const real_t full_text_height =
			text_layout::TextMeasurer::get_text_height(
				p_label, line_count);
		if (!Math::is_equal_approx(minimum_size.y, full_text_height))
		{
			// Keep an explicit height while container sizing settles.
			p_label->set_custom_minimum_size(
				Size2(target_width, full_text_height));
			changed = true;
		}
	}
	else
	{
		text_is_truncated = true;
		if (p_label->get_autowrap_mode() != TextServer::AUTOWRAP_ARBITRARY) // GCOVR_EXCL_BR_LINE
		{
			p_label->set_autowrap_mode(TextServer::AUTOWRAP_ARBITRARY);
			changed = true;
		}
		if (p_label->get_max_lines_visible() != max_lines)
		{
			p_label->set_max_lines_visible(max_lines);
			changed = true;
		}
		if (p_label->get_text_overrun_behavior() !=
			TextServer::OVERRUN_TRIM_ELLIPSIS)
		{
			p_label->set_text_overrun_behavior(TextServer::OVERRUN_TRIM_ELLIPSIS);
			changed = true;
		}
		const real_t target_height =
			text_layout::TextMeasurer::get_text_height(
				p_label, max_lines);
		if (!Math::is_equal_approx(minimum_size.y, target_height))
		{
			p_label->set_custom_minimum_size(
				Size2(target_width, target_height));
			changed = true;
		}
	}

	if (changed)
	{
		p_label->update_minimum_size();
	}
	return changed;
}

Control *SpxSayBubble::Internal::find_active_variant(Label *&r_label) const
{
	r_label = nullptr;
	for (int index = 0; index < VARIANT_COUNT; ++index)
	{
		Control *variant = get_variant(static_cast<SpxSayBubbleType>(index));
		if (variant == nullptr || !variant->is_visible())
		{
			continue;
		}

		Label *label = get_label(static_cast<SpxSayBubbleType>(index));
		if (label != nullptr)
		{
			r_label = label;
			return variant;
		}
	}
	return nullptr;
}

bool spx_say_bubble_detail::layout_engine::TextViewportFitter::fit_active_text(
	Control *p_owner, Control *p_variant, Label *p_label)
{
	viewport_layout::Context context;
	if (!viewport_layout::Geometry::capture(
			p_owner, p_variant, p_label, context))
	{
		return false;
	}

	const Rect2 &bounds = context.bounds;
	const Rect2 &variant_rect_InViewport = context.variant_rect_InViewport;
	const real_t left_overflow =
		MAX((real_t)0.0, bounds.position.x - variant_rect_InViewport.position.x);
	const real_t right_overflow =
		MAX((real_t)0.0, variant_rect_InViewport.get_end().x - bounds.get_end().x);
	// Only correct overflow on sides affected by the grow direction.
	const real_t horizontal_overflow =
		viewport_layout::Geometry::get_correctable_overflow(
			p_variant->get_h_grow_direction(), left_overflow,
			right_overflow);

	const real_t label_scale_x = context.label_scale_x;
	const real_t label_scale_y = context.label_scale_y;

	// Width changes must settle before vertical overflow is evaluated.
	if (horizontal_overflow > CMP_EPSILON)
	{
		const real_t current_width =
			MAX(p_label->get_size().x, p_label->get_combined_minimum_size().x);
		const real_t target_width =
			MAX(MINIMUM_TEXT_WIDTH,
				Math::floor(current_width - horizontal_overflow / label_scale_x));
		const Size2 minimum_size = p_label->get_custom_minimum_size();
		if (target_width < current_width - CMP_EPSILON && // GCOVR_EXCL_BR_LINE
			!Math::is_equal_approx(minimum_size.x, target_width))
		{
			// Preserve arbitrary wrapping while an already truncated bubble shrinks.
			if (!text_is_truncated) // GCOVR_EXCL_BR_LINE
			{
				p_label->set_autowrap_mode(TextServer::AUTOWRAP_WORD_SMART);
			}
			p_label->set_custom_minimum_size(Size2(target_width, minimum_size.y));
			p_label->update_minimum_size();
			return true;
		}
	}

	if (p_label->get_autowrap_mode() == TextServer::AUTOWRAP_WORD_SMART)
	{
		full_display_cache.remember(p_variant, p_label, ideal_text_width);
		if (text_is_truncated)
		{
			p_label->set_autowrap_mode(TextServer::AUTOWRAP_ARBITRARY);
			p_label->update_minimum_size();
			return true;
		}
	}

	// Use arbitrary wrapping when vertical space cannot hold natural wrapping.
	const real_t top_overflow =
		MAX((real_t)0.0, bounds.position.y - variant_rect_InViewport.position.y);
	const real_t bottom_overflow =
		MAX((real_t)0.0, variant_rect_InViewport.get_end().y - bounds.get_end().y);
	const real_t vertical_overflow =
		viewport_layout::Geometry::get_correctable_overflow(
			p_variant->get_v_grow_direction(), top_overflow,
			bottom_overflow);
	if (vertical_overflow <= CMP_EPSILON)
	{
		return false;
	}

	if (p_label->get_autowrap_mode() != TextServer::AUTOWRAP_ARBITRARY)
	{
		const int line_count = MAX(1, p_label->get_line_count());
		const int line_height = MAX(1, p_label->get_line_height());
		const real_t target_height = MAX(
			(real_t)line_height,
			Math::floor(p_label->get_size().y -
						vertical_overflow / label_scale_y));
		const int max_lines =
			text_layout::TextMeasurer::get_max_lines_that_fit(
				p_label, target_height);
		p_label->set_autowrap_mode(TextServer::AUTOWRAP_ARBITRARY);
		p_label->set_max_lines_visible(max_lines);
		p_label->set_text_overrun_behavior(
			TextServer::OVERRUN_TRIM_ELLIPSIS);
		const Size2 minimum_size = p_label->get_custom_minimum_size();
		p_label->set_custom_minimum_size(Size2(
			minimum_size.x,
			text_layout::TextMeasurer::get_text_height(
				p_label, max_lines)));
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
		text_layout::TextMeasurer::get_max_lines_that_fit(
			p_label, target_height);
	if (line_count <= 1 || max_lines >= line_count || // GCOVR_EXCL_BR_LINE
		p_label->get_max_lines_visible() == max_lines)
	{
		return false;
	}

	const Size2 minimum_size = p_label->get_custom_minimum_size();
	p_label->set_max_lines_visible(max_lines);
	p_label->set_text_overrun_behavior(TextServer::OVERRUN_TRIM_ELLIPSIS);
	p_label->set_custom_minimum_size(Size2(
		minimum_size.x,
		text_layout::TextMeasurer::get_text_height(p_label, max_lines)));
	text_is_truncated = true;
	p_label->update_minimum_size();
	return true;
}

void SpxSayBubble::set_label_text(SpxSayBubbleType p_type, const String &p_text,
		int64_t p_speech_sequence)
{
	data->set_label_text(p_type, p_text, p_speech_sequence);
}

void SpxSayBubble::Internal::set_label_text(SpxSayBubbleType p_type,
		const String &p_text, int64_t p_speech_sequence)
{
	const bool is_new_speech =
			!has_content || current_speech_sequence != p_speech_sequence;
	const bool content_changed =
			!has_content ||
			current_type != p_type ||
			current_text != p_text;

	if (is_new_speech)
	{
		current_speech_sequence = p_speech_sequence;
		overlap_manager.request_promotion(owner, p_speech_sequence);
	}

	if (!content_changed)
	{
		if (overlap_manager.is_promotion_pending())
		{
			queue_layout();
		}
		return;
	}

	current_type = p_type;
	current_text = p_text;
	has_content = true;

	Label *label = get_label(p_type);
	ERR_FAIL_NULL_MSG(label, "The selected SpxSayBubble variant has no Label node.");
	content_layout_pending = true;

	text_fitter.invalidate();
	for (int index = 0; index < VARIANT_COUNT; ++index)
	{
		if (Control *variant = get_variant(static_cast<SpxSayBubbleType>(index)))
		{
			variant->set_visible(index == static_cast<int>(p_type));
		}
	}

	label->set_text(current_text);
	queue_preferred_layout_refit();
}

int64_t SpxSayBubble::get_speech_sequence() const
{
	return data->get_speech_sequence();
}

int64_t SpxSayBubble::Internal::get_speech_sequence() const
{
	return current_speech_sequence;
}

Control *SpxSayBubble::Internal::get_variant(SpxSayBubbleType p_type) const
{
	const int index = static_cast<int>(p_type);
	ERR_FAIL_INDEX_V(index, VARIANT_COUNT, nullptr); // GCOVR_EXCL_BR_LINE
	return Object::cast_to<Control>(
		owner->get_node_or_null(NodePath(VARIANT_PATHS[index])));
}

Label *SpxSayBubble::Internal::get_label(SpxSayBubbleType p_type) const
{
	const int index = static_cast<int>(p_type); // GCOVR_EXCL_BR_LINE
	ERR_FAIL_INDEX_V(index, VARIANT_COUNT, nullptr); // GCOVR_EXCL_BR_LINE
	return Object::cast_to<Label>(
		owner->get_node_or_null(NodePath(VARIANT_LABEL_PATHS[index])));
}
