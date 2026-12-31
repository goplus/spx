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

#include "spx_say_bubble.h"
#include "spx_say_bubble_overlap_manager.h"
#include "spx_engine.h"
#include "spx_platform_mgr.h"
#include "spx_pixel_query.h"
#include "spx_sprite.h"

#include "scene/gui/label.h"
#include "scene/main/scene_tree.h"
#include "scene/main/viewport.h"
#include "scene/resources/2d/shape_2d.h"
#include "scene/resources/text_paragraph.h"

namespace spx_say_bubble_detail
{
	namespace config
	{
		constexpr real_t DIRECTION_HYSTERESIS = 8.0;
		constexpr real_t VIEWPORT_INSET = 4.0;
		constexpr real_t MINIMUM_TEXT_WIDTH = 1.0;
		constexpr real_t NORMAL_MINIMUM_TEXT_WIDTH = 30.0;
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
		struct LineMeasurement
		{
			int total_line_count = 0;
			int fitting_line_count = 0;
			real_t max_line_width = 0.0;
			real_t full_text_height = 0.0;
			real_t fitting_text_height = 0.0;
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

			TextMeasurer(Label *p_label, const String &p_text,
					TextServer::AutowrapMode p_autowrap_mode)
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

				String text = p_label->atr(p_text);
				if (p_label->is_uppercase())
				{
					text = TS->string_to_upper(text, p_label->get_language());
				}

				const String separator = p_label->get_paragraph_separator().c_unescape();
				const PackedStringArray source_paragraphs = text.split(separator);
				BitField<TextServer::LineBreakFlag> break_flags =
					TextServer::BREAK_MANDATORY;
				if (p_autowrap_mode == TextServer::AUTOWRAP_ARBITRARY)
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
					paragraph->tab_align(p_label->get_tab_stops());
					paragraphs.push_back(paragraph);
					empty_paragraphs.push_back(paragraph_text.is_empty());
				}
			} // GCOVR_EXCL_BR_LINE

			bool is_valid() const { return font.is_valid() && !paragraphs.is_empty(); } // GCOVR_EXCL_BR_LINE

			LineMeasurement measure(real_t p_label_width,
					real_t p_available_height = INFINITY,
					int p_max_lines = -1)
			{
				if (!is_valid()) // GCOVR_EXCL_BR_LINE
				{
					return LineMeasurement(); // GCOVR_EXCL_LINE
				}

				const real_t content_width =
					MAX(config::MINIMUM_TEXT_WIDTH, p_label_width - style_size.x);
				LineMeasurement result;
				real_t height = style_size.y;
				bool fitting_limit_reached = false;

				for (int index = 0; index < paragraphs.size(); ++index)
				{
					const Ref<TextParagraph> &paragraph = paragraphs[index];
					paragraph->set_width(content_width);
					const int paragraph_lines = MAX(1, paragraph->get_line_count());
					for (int line = 0; line < paragraph_lines; ++line)
					{
						if (result.total_line_count > 0)
						{
							height += line_spacing;
							if (line == 0)
							{
								height += paragraph_spacing;
							}
						}

						const Size2 line_size = empty_paragraphs[index]
								? Size2(0, font->get_height(font_size))
								: paragraph->get_line_size(line);
						result.max_line_width = MAX(result.max_line_width, line_size.x + style_size.x);
						height += MAX((real_t)1.0, line_size.y) +
								  config::LINE_HEIGHT_ROUNDING_GUARD;
						++result.total_line_count;

						// One visible line is the fallback when no complete line fits.
						if (!fitting_limit_reached &&
							((p_max_lines >= 0 &&
								 result.total_line_count > p_max_lines) ||
							 (result.total_line_count > 1 &&
								 height > p_available_height + CMP_EPSILON)))
						{
							fitting_limit_reached = true;
						}
						if (!fitting_limit_reached)
						{
							result.fitting_line_count = result.total_line_count;
							result.fitting_text_height = height;
						}
					}
				}

				result.full_text_height = height;
				return result;
			}

			// Only tighten truncated text when each paragraph occupies one line.
			// Then identical line counts preserve the entire visible prefix, and
			// Label's own ellipsis operation can verify that no glyph is removed.
			real_t width_with_ellipsis(Label *p_label, const LineMeasurement &p_layout) const
			{
				const int last = p_layout.fitting_line_count - 1; // Height fitting always keeps the first line.
				if (p_layout.total_line_count != paragraphs.size() ||
					empty_paragraphs[last] || p_label->get_horizontal_alignment() == HORIZONTAL_ALIGNMENT_FILL)
				{
					return INFINITY;
				}
				const String ellipsis = p_label->get_ellipsis_char();
				const real_t advance = font->get_char_size(ellipsis.is_empty() ? 0x2026 : ellipsis[0], font_size).x;
				return paragraphs[last]->get_line_size(0).x + style_size.x + advance;
			}

			bool fits_ellipsis(Label *p_label, int p_visible_lines, real_t p_width) const
			{
				const RID line = paragraphs[p_visible_lines - 1]->get_line_rid(0);
				const String ellipsis = p_label->get_ellipsis_char();
				const Ref<TextServer> text_server = TS;
				text_server->shaped_text_set_custom_ellipsis(line, ellipsis.is_empty() ? 0x2026 : ellipsis[0]);
				text_server->shaped_text_overrun_trim_to_width(line, Math::floor(p_width - style_size.x),
					TextServer::OVERRUN_TRIM | TextServer::OVERRUN_ADD_ELLIPSIS | TextServer::OVERRUN_ENFORCE_ELLIPSIS);
				return text_server->shaped_text_get_trim_pos(line) < 0 &&
					   text_server->shaped_text_get_ellipsis_glyph_count(line) > 0;
			}

			real_t measure_text_height(real_t p_label_width)
			{
				return measure(p_label_width).full_text_height;
			}

			real_t get_non_wrapped_width() const
			{
				if (!is_valid()) // GCOVR_EXCL_BR_LINE
				{
					return 0.0; // GCOVR_EXCL_LINE
				}

				real_t width = 0.0;
				for (const Ref<TextParagraph> &paragraph : paragraphs)
				{
					width = MAX(width, paragraph->get_non_wrapped_size().x);
				}
				return width + style_size.x;
			}

			real_t find_minimum_width(real_t p_minimum_width, real_t p_maximum_width,
									  real_t p_available_height)
			{
				int minimum_width = static_cast<int>(Math::ceil(p_minimum_width));
				int maximum_width = static_cast<int>(Math::floor(p_maximum_width));
				if (maximum_width < minimum_width || !is_valid() || // GCOVR_EXCL_BR_LINE
					measure_text_height(maximum_width) > p_available_height + CMP_EPSILON)
				{
					return 0.0;
				}

				while (minimum_width < maximum_width)
				{
					const int middle_width = minimum_width + (maximum_width - minimum_width) / 2;
					if (measure_text_height(middle_width) <= p_available_height + CMP_EPSILON)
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

		private:
			Ref<Font> font;
			int font_size = Font::DEFAULT_FONT_SIZE;
			real_t line_spacing = 0.0;
			real_t paragraph_spacing = 0.0;
			Size2 style_size;
			Vector<Ref<TextParagraph>> paragraphs;
			Vector<bool> empty_paragraphs;
		};

	} // namespace text_layout

	namespace layout_state
	{
		struct LabelLayoutTarget
		{
			TextServer::AutowrapMode autowrap_mode = TextServer::AUTOWRAP_OFF;
			int max_lines_visible = -1;
			TextServer::OverrunBehavior overrun_behavior =
				TextServer::OVERRUN_NO_TRIMMING;
			Size2 minimum_size;
			Size2 size;

			static LabelLayoutTarget capture(Label *p_label)
			{
				ERR_FAIL_NULL_V(p_label, LabelLayoutTarget()); // GCOVR_EXCL_BR_LINE
				LabelLayoutTarget result;
				result.autowrap_mode = p_label->get_autowrap_mode();
				result.max_lines_visible = p_label->get_max_lines_visible();
				result.overrun_behavior = p_label->get_text_overrun_behavior();
				result.minimum_size = p_label->get_custom_minimum_size();
				result.size = p_label->get_size();
				return result;
			}

			bool apply(Label *p_label) const
			{
				ERR_FAIL_NULL_V(p_label, false); // GCOVR_EXCL_BR_LINE
				bool changed = false;
				if (p_label->get_autowrap_mode() != autowrap_mode)
				{
					p_label->set_autowrap_mode(autowrap_mode);
					changed = true;
				}
				if (p_label->get_max_lines_visible() != max_lines_visible)
				{
					p_label->set_max_lines_visible(max_lines_visible);
					changed = true;
				}
				if (p_label->get_text_overrun_behavior() != overrun_behavior)
				{
					p_label->set_text_overrun_behavior(overrun_behavior);
					changed = true;
				}
				const Size2 current_minimum_size = p_label->get_custom_minimum_size();
				if (!Math::is_equal_approx(current_minimum_size.x, minimum_size.x) ||
					!Math::is_equal_approx(current_minimum_size.y, minimum_size.y))
				{
					p_label->set_custom_minimum_size(minimum_size);
					changed = true;
				}
				if (!p_label->get_size().is_equal_approx(size))
				{
					p_label->set_size(size);
					changed = true;
				}
				if (changed)
				{
					// set_size() can cache the text height at the old width.
					// Invalidate it before the parent reads its combined minimum.
					p_label->update_minimum_size();
				}
				return changed;
			}
		};

		struct BubbleLayoutResult
		{
			bool truncated = false;
			bool complete = false;
			LabelLayoutTarget label;
			Rect2 variant_rect;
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
								Context &r_context, const Vector2 &p_origin_delta)
			{
				ERR_FAIL_NULL_V(p_owner, false); // GCOVR_EXCL_BR_LINE
				ERR_FAIL_NULL_V(p_variant, false); // GCOVR_EXCL_BR_LINE
				ERR_FAIL_NULL_V(p_label, false); // GCOVR_EXCL_BR_LINE

				Viewport *viewport = p_owner->get_viewport();
				if (viewport == nullptr || // GCOVR_EXCL_BR_LINE
					!viewport->get_visible_rect().has_point(p_owner->get_global_transform_with_canvas().get_origin() + p_origin_delta))
				{
					return false;
				}

				r_context.bounds = viewport->get_visible_rect().grow(-config::VIEWPORT_INSET);
				if (r_context.bounds.size.x <= 0 || r_context.bounds.size.y <= 0)
				{
					return false;
				}

				r_context.variantInViewport = p_variant->get_global_transform_with_canvas();
				r_context.variantInViewport.set_origin(r_context.variantInViewport.get_origin() + p_origin_delta);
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
		};
	} // namespace viewport_layout

	namespace layout_engine
	{
		struct FitRequest
		{
			Label *label = nullptr;
			String text;
			bool fit_to_viewport = true;
			bool has_viewport_space = false;
			bool preserve_layout_without_viewport = false;
			real_t available_text_width = 0.0;
			real_t available_text_height = 0.0;
			real_t authored_minimum_height = 0.0;
		};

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
				if (!p_enabled)
				{
					previous_layout_valid = false;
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
				previous_layout_valid = false;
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
				previous_layout_valid = false;
			}

			layout_state::BubbleLayoutResult solve(const FitRequest &p_request);

		private:
			bool auto_expand_to_fit = true;
			real_t ideal_text_width = config::DEFAULT_IDEAL_TEXT_WIDTH;
			real_t max_auto_expand_width = 0.0;
			bool previous_layout_valid = false;
			String previous_text;
			real_t previous_width = 0.0;
			bool previous_truncated = false;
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
	void bind_speaker(SpxSprite *p_sprite, bool p_think, const String &p_text, int64_t p_sequence);
	void refresh_placement();
	bool adaptive_placement_enabled = true;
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
	Rect2 get_target_global_rect() const;

private:
	Size2 get_target_variant_size(int p_index,
			const Size2 &p_label_size) const;
	Rect2 resize_variant_rect(Control *p_variant, const Rect2 &p_current_rect,
			const Size2 &p_target_size) const;
	void commit_layout(Control *p_variant, Label *p_label,
			const layout_state::BubbleLayoutResult &p_result);
	Control *find_active_variant(Label *&r_label, int *r_type_index = nullptr) const;
	Control *get_variant(SpxSayBubbleType p_type) const;
	Label *get_label(SpxSayBubbleType p_type) const;

	SpxSayBubble *owner = nullptr;
	ObjectID speaker;
	Vector2 original_origin;
	bool center_inside = false;
	bool tail_on_left = true;
	bool think = false;
	// Offscreen legacy fitting preserves the last label, even while another
	// candidate is displayed. Keep that baseline separate from the live Label.
	layout_state::LabelLayoutTarget legacy_label;
	bool has_legacy_label = false;

	bool read_placement(SpxSprite *p_sprite, bool p_initial);
	SpxSayBubbleType speech_type() const;
	void try_adaptive_layout(Control *p_variant, int p_index, const layout_engine::FitRequest &p_request,
			const Transform2D &p_original, layout_state::BubbleLayoutResult &r_result, real_t &r_dy) const;
	bool layout_running = false;
	bool committing_layout = false;
	bool fit_text_to_viewport = true;
	real_t authored_label_minimum_heights[VARIANT_COUNT] = {};
	bool has_authored_label_minimum_height[VARIANT_COUNT] = {};
	Size2 authored_variant_sizes[VARIANT_COUNT] = {};
	bool has_authored_variant_size[VARIANT_COUNT] = {};
	Size2 variant_decoration_sizes[VARIANT_COUNT] = {};
	Rect2 target_variant_rect;
	bool target_layout_valid = false;
	layout_engine::TextViewportFitter text_fitter;
	SpxSayBubbleOverlapManager overlap_manager;

	SpxSayBubbleType current_type;
	String current_text;
	int64_t current_speech_sequence = 0;
	bool has_content = false;
	bool content_pending = false;
	bool offscreen_layout_initialization_pending = false;
	bool variant_selection_pending = false;
};

SpxSayBubble::SpxSayBubble() : data(std::make_unique<Internal>(this)) {}

SpxSayBubble::~SpxSayBubble() {}

void SpxSayBubble::_bind_methods()
{
	ClassDB::bind_method(D_METHOD("set_adaptive_placement_enabled", "enabled"), &SpxSayBubble::set_adaptive_placement_enabled);
	ClassDB::bind_method(D_METHOD("is_adaptive_placement_enabled"), &SpxSayBubble::is_adaptive_placement_enabled);
	ADD_PROPERTY(PropertyInfo(Variant::BOOL, "adaptive_placement_enabled", PROPERTY_HINT_NONE),
			"set_adaptive_placement_enabled", "is_adaptive_placement_enabled");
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

void SpxSayBubble::set_adaptive_placement_enabled(bool p_enabled)
{
	if (data->adaptive_placement_enabled != p_enabled)
	{
		data->adaptive_placement_enabled = p_enabled;
		data->queue_layout();
	}
}

bool SpxSayBubble::is_adaptive_placement_enabled() const
{
	return data->adaptive_placement_enabled;
}

void SpxSayBubble::set_speech(SpxSprite *p_sprite, bool p_think, const String &p_text, int64_t p_sequence)
{
	ERR_FAIL_NULL(p_sprite);
	data->bind_speaker(p_sprite, p_think, p_text, p_sequence);
}

SpxSayBubbleType SpxSayBubble::Internal::speech_type() const
{
	if (think)
	{
		return tail_on_left ? SpxSayBubbleType::LeftThink : SpxSayBubbleType::RightThink;
	}
	return tail_on_left ? SpxSayBubbleType::LeftSay : SpxSayBubbleType::RightSay;
}

static void get_speech_geometry(SpxSprite *p_sprite, Vector2 &r_center, Vector2 &r_anchor)
{
	Transform2D transform;
	Rect2 rect;
	const Ref<Shape2D> shape = p_sprite->get_collision_shape(true, transform);
	if (shape.is_valid())
	{
		rect = shape->get_rect();
	}
	else
	{
		AnimatedSprite2D *anim = p_sprite->get_anim2d();
		const Ref<Texture2D> texture = SpxPixelQuery::frame_texture(anim);
		if (texture.is_null())
		{
			// Follow the body until the first frame is available.
			r_center = r_anchor = p_sprite->get_global_position();
			return;
		}
		rect = SpxPixelQuery::local_rect(anim, texture->get_size());
		transform = anim->get_global_transform();
	}

	r_center = transform.xform(rect.get_center());
	// Measure local height in world units, then move along world up.
	const real_t height = rect.size.y * transform.columns[1].length();
	r_anchor = r_center - Vector2(0, height * 0.5);
}

bool SpxSayBubble::Internal::read_placement(SpxSprite *p_sprite, bool p_initial)
{
	const Transform2D canvas = p_sprite->get_canvas_transform();
	Vector2 center, anchor;
	get_speech_geometry(p_sprite, center, anchor);
	const Vector2 origin = canvas.xform(anchor);
	const Rect2 viewport = owner->get_viewport_rect();
	const bool inside = viewport.has_point(canvas.xform(center));
	SpxEngine *engine = SpxEngine::get_singleton();
	const SpxPlatformMgr *platform = engine ? engine->get_platform() : nullptr;
	const real_t window_scale = platform ? platform->get_stage_window_scale() : 1;
	const Vector2 stage = platform ? platform->get_logical_stage_size() : Vector2(480, 360);
	const real_t uniform = stage.x > 0 && stage.y > 0 ? MIN(stage.x / 480, stage.y / 360) : 1;
	const Vector2 zoom(canvas.columns[0].length(), canvas.columns[1].length());
	const Vector2 scale = zoom * (uniform / window_scale * (think ? 0.8 : 1.0));
	const real_t x = (origin.x - viewport.get_center().x) / window_scale;
	const bool left = p_initial ? x <= 0 : (tail_on_left ? x <= DIRECTION_HYSTERESIS : x < -DIRECTION_HYSTERESIS);
	if (!p_initial && origin == original_origin && center_inside == inside &&
			tail_on_left == left && owner->get_scale().is_equal_approx(scale))
	{
		return false;
	}
	original_origin = origin;
	center_inside = inside;
	tail_on_left = left;
	if (!owner->get_scale().is_equal_approx(scale))
	{
		owner->set_scale(scale);
	}
	return true;
}

void SpxSayBubble::Internal::bind_speaker(SpxSprite *p_sprite, bool p_think, const String &p_text, int64_t p_sequence)
{
	const bool initial = speaker != p_sprite->get_instance_id();
	const bool replacing_lost_speaker = speaker.is_valid() && !owner->is_processing_internal();
	speaker = p_sprite->get_instance_id();
	think = p_think;
	// Follow Camera2D's idle smoothing before the scene's layout queue is flushed.
	owner->set_process_priority(100);
	owner->set_process_internal(true);
	if (owner->is_inside_tree() && p_sprite->is_inside_tree())
	{
		read_placement(p_sprite, initial);
	}
	set_label_text(speech_type(), p_text, p_sequence);
	if (replacing_lost_speaker)
	{
		owner->show();
	}
}

void SpxSayBubble::Internal::refresh_placement()
{
	if (speaker.is_null() || !owner->is_inside_tree())
	{
		return;
	}
	SpxSprite *sprite = Object::cast_to<SpxSprite>(ObjectDB::get_instance(speaker));
	if (!sprite || sprite->is_queued_for_deletion() || !sprite->is_inside_tree())
	{
		owner->set_process_internal(false);
		owner->hide();
		return;
	}
	if (read_placement(sprite, false))
	{
		if (speech_type() != current_type)
		{
			set_label_text(speech_type(), current_text, current_speech_sequence);
		}
		else
		{
			queue_layout();
		}
	}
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

Rect2 SpxSayBubble::get_target_global_rect() const
{
	return data->get_target_global_rect();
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
		queue_layout();
		break;
	// Single steps commit sprite transforms after idle processing, just before pausing.
	case NOTIFICATION_PAUSED:
	case NOTIFICATION_INTERNAL_PROCESS:
		refresh_placement();
		break;
	case NOTIFICATION_TRANSFORM_CHANGED:
		if (speaker.is_null())
		{
			queue_layout();
		}
		break;
	case NOTIFICATION_THEME_CHANGED:
		text_fitter.invalidate();
		queue_preferred_layout_refit();
		break;
	case NOTIFICATION_RESIZED:
	case NOTIFICATION_VISIBILITY_CHANGED:
		queue_layout();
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
		offscreen_layout_initialization_pending = true;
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
		authored_variant_sizes[index] = variant->get_size();
		has_authored_variant_size[index] = true;

		if (Label *label = get_label(static_cast<SpxSayBubbleType>(index)))
		{
			authored_label_minimum_heights[index] =
				label->get_custom_minimum_size().y;
			has_authored_label_minimum_height[index] = true;
			const Size2 variant_minimum = variant->get_combined_minimum_size();
			const Size2 label_minimum = label->get_combined_minimum_size();
			variant_decoration_sizes[index] = Size2(
				MAX((real_t)0.0, variant_minimum.x - label_minimum.x),
				MAX((real_t)0.0, variant_minimum.y - label_minimum.y));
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
	queue_layout();
}

void SpxSayBubble::Internal::queue_layout()
{
	if (committing_layout ||
		!owner->is_inside_tree()) // GCOVR_EXCL_BR_LINE
	{
		return;
	}
	perform_layout();
}

void SpxSayBubble::Internal::perform_layout()
{
	if (layout_running || !owner->is_inside_tree()) // GCOVR_EXCL_BR_LINE
	{
		return; // GCOVR_EXCL_LINE
	}

	layout_running = true;
	Label *label = nullptr;
	Control *variant = nullptr;
	int type_index = -1;
	if (has_content)
	{
		type_index = static_cast<int>(current_type);
		variant = get_variant(current_type);
		label = get_label(current_type);
	}
	else
	{
		variant = find_active_variant(label, &type_index);
	}

	if (variant == nullptr || label == nullptr || type_index < 0) // GCOVR_EXCL_BR_LINE
	{
		target_layout_valid = false;
		layout_running = false;
		return;
	}

	if (!content_pending && has_content && label->get_text() != current_text)
	{
		current_text = label->get_text();
		text_fitter.invalidate();
	}
	const Size2 variant_minimum = variant->get_combined_minimum_size();
	const Size2 label_minimum = label->get_combined_minimum_size();
	variant_decoration_sizes[type_index] = Size2(
		MAX((real_t)0.0, variant_minimum.x - label_minimum.x),
		MAX((real_t)0.0, variant_minimum.y - label_minimum.y));

	layout_engine::FitRequest request;
	request.label = label;
	request.text = has_content ? current_text : label->get_text();
	request.fit_to_viewport = fit_text_to_viewport;
	request.preserve_layout_without_viewport =
		!content_pending && !offscreen_layout_initialization_pending;
	request.authored_minimum_height =
		has_authored_label_minimum_height[type_index]
			? authored_label_minimum_heights[type_index]
			: 0.0;

	Transform2D original = owner->get_global_transform_with_canvas();
	// Measure against the unadjusted origin without moving the live Control.
	// This keeps the previous frame's correction out of both layout paths.
	const Vector2 origin_delta = speaker.is_valid() ? original_origin - original.get_origin() : Vector2();
	original.set_origin(original.get_origin() + origin_delta);
	const bool adaptive = speaker.is_valid() && adaptive_placement_enabled && center_inside && fit_text_to_viewport;
	viewport_layout::Context context;
	if (fit_text_to_viewport &&
		viewport_layout::Geometry::capture(owner, variant, label, context, origin_delta))
	{
		const real_t available_outer_width =
			viewport_layout::Geometry::get_available_extent(
				variant->get_h_grow_direction(),
				context.variant_rect_InViewport.position.x,
				context.variant_rect_InViewport.get_end().x,
				context.bounds.position.x, context.bounds.get_end().x);
		const real_t available_outer_height =
			viewport_layout::Geometry::get_available_extent(
				variant->get_v_grow_direction(),
				context.variant_rect_InViewport.position.y,
				context.variant_rect_InViewport.get_end().y,
				context.bounds.position.y, context.bounds.get_end().y);
		request.has_viewport_space = true;
		request.available_text_width =
			available_outer_width / context.label_scale_x -
			variant_decoration_sizes[type_index].x;
		request.available_text_height =
			available_outer_height / context.label_scale_y -
			variant_decoration_sizes[type_index].y;
	}

	layout_state::BubbleLayoutResult result = text_fitter.solve(request);
	if (speaker.is_valid())
	{
		if (has_legacy_label && request.preserve_layout_without_viewport && !request.has_viewport_space && fit_text_to_viewport)
		{
			result.label = legacy_label;
		}
		legacy_label = result.label;
		has_legacy_label = true;
	}
	const Size2 target_size = get_target_variant_size(type_index, result.label.size);
	result.variant_rect = resize_variant_rect(variant,
		Rect2(variant->get_position(), variant->get_size()), target_size);
	real_t dy = 0;
	if (adaptive)
	{
		try_adaptive_layout(variant, type_index, request, original, result, dy);
	}
	if (speaker.is_valid())
	{
		const Vector2 final_origin = original_origin + Vector2(0, dy);
		const Vector2 position = owner->get_canvas_transform().affine_inverse().xform(final_origin);
		if (owner->get_global_position() != position)
		{
			owner->set_global_position(position);
		}
	}
	commit_layout(variant, label, result);
	offscreen_layout_initialization_pending = false;

	layout_running = false;
	content_pending = false;
	const bool had_promotion_request = overlap_manager.is_promotion_pending();
	overlap_manager.apply_requested_promotion(owner);
	if (!had_promotion_request)
	{
		overlap_manager.reconcile_layout(owner);
	}
}

// The legacy solver already probes word wrapping and expansion. Its history
// and result remain authoritative if no complete candidate fits.
void SpxSayBubble::Internal::try_adaptive_layout(Control *p_variant, int p_index,
		const layout_engine::FitRequest &p_request, const Transform2D &p_original,
		layout_state::BubbleLayoutResult &r_result, real_t &r_dy) const
{
	const Rect2 viewport = owner->get_viewport_rect();
	const Rect2 bounds = viewport.grow(-VIEWPORT_INSET);
	const Rect2 fixed = p_original.xform(r_result.variant_rect).abs();
	if (!bounds.has_area() || Math::is_zero_approx(p_original.determinant()))
	{
		return;
	}
	if (p_request.has_viewport_space && r_result.complete && viewport.encloses(fixed))
	{
		return;
	}

	const Vector2 scale = p_original.get_scale().abs();
	const Size2 decoration = variant_decoration_sizes[p_index];
	const real_t space = viewport_layout::Geometry::get_available_extent(
			p_variant->get_h_grow_direction(), fixed.position.x, fixed.get_end().x,
			bounds.position.x, bounds.get_end().x);
	const real_t available = Math::floor(space / scale.x - decoration.x);
	if (available < MINIMUM_TEXT_WIDTH)
	{
		return;
	}

	auto try_width = [&](text_layout::TextMeasurer &p_measurer, real_t p_width,
						 TextServer::AutowrapMode p_wrap, bool p_move) {
		const text_layout::LineMeasurement lines = p_measurer.measure(p_width);
		if (lines.total_line_count == 0 || lines.max_line_width > p_width + CMP_EPSILON)
		{
			return false;
		}
		layout_state::BubbleLayoutResult candidate;
		candidate.label.autowrap_mode = p_wrap;
		candidate.label.size = Size2(p_width, MAX(p_request.authored_minimum_height, lines.full_text_height));
		candidate.label.minimum_size = candidate.label.size;
		candidate.variant_rect = resize_variant_rect(p_variant, r_result.variant_rect,
				get_target_variant_size(p_index, candidate.label.size));
		Rect2 rect = p_original.xform(candidate.variant_rect).abs();
		real_t dy = 0;
		if (p_move)
		{
			// Prefer the normal inset, but allow the entire visible height.
			const Rect2 vertical = rect.size.y <= bounds.size.y ? bounds : viewport;
			const real_t lo = vertical.position.y - rect.position.y;
			const real_t hi = vertical.get_end().y - rect.get_end().y;
			if (lo > hi)
			{
				return false;
			}
			dy = CLAMP((real_t)0, lo, hi);
			rect.position.y += dy;
		}
		if (!viewport.encloses(rect))
		{
			return false;
		}
		r_result = candidate;
		r_dy = dy;
		return true;
	};

	const real_t ideal = text_fitter.get_ideal_text_width();
	const real_t limit = text_fitter.get_max_auto_expand_width();
	const real_t maximum = limit > 0 ? MIN(available, MAX(limit, ideal)) : available;
	if (p_request.has_viewport_space && p_request.available_text_height > 0 &&
			r_result.truncated && text_fitter.is_auto_expand_to_fit())
	{
		// Word wrapping may have failed at maximum width while grapheme
		// wrapping at a wider width still allows the original origin.
		text_layout::TextMeasurer arbitrary(p_request.label, p_request.text, TextServer::AUTOWRAP_ARBITRARY);
		const real_t width = arbitrary.find_minimum_width(MIN(ideal, maximum), maximum, p_request.available_text_height);
		if (width > 0 && try_width(arbitrary, width, TextServer::AUTOWRAP_ARBITRARY, false))
		{
			return;
		}
	}

	text_layout::TextMeasurer words(p_request.label, p_request.text, TextServer::AUTOWRAP_WORD_SMART);
	const real_t natural = MAX(MINIMUM_TEXT_WIDTH, Math::ceil(words.get_non_wrapped_width()));
	const real_t preferred = MIN(available, MIN(ideal, natural));
	if (try_width(words, preferred, TextServer::AUTOWRAP_WORD_SMART, true) ||
			!text_fitter.is_auto_expand_to_fit() || preferred >= maximum || preferred >= natural)
	{
		return;
	}

	// Once the origin can move, the entire viewport height is available.
	const real_t height = viewport.size.y / scale.y - decoration.y;
	const real_t width = words.find_minimum_width(Math::floor(preferred) + 1, maximum, height);
	if (width > 0)
	{
		try_width(words, width, TextServer::AUTOWRAP_WORD_SMART, true);
	}
}

Size2 SpxSayBubble::Internal::get_target_variant_size(
		int p_index, const Size2 &p_label_size) const
{
	Size2 result = variant_decoration_sizes[p_index] + p_label_size;
	if (has_authored_variant_size[p_index])
	{
		result = result.max(authored_variant_sizes[p_index]);
	}
	return result;
}

Rect2 SpxSayBubble::Internal::resize_variant_rect(Control *p_variant,
		const Rect2 &p_current_rect, const Size2 &p_target_size) const
{
	Vector2 target_position = p_current_rect.position;
	if (p_variant->get_h_grow_direction() == Control::GROW_DIRECTION_BEGIN)
	{
		target_position.x = p_current_rect.get_end().x - p_target_size.x;
	}
	else if (p_variant->get_h_grow_direction() == Control::GROW_DIRECTION_BOTH)
	{
		target_position.x = p_current_rect.get_center().x - p_target_size.x * 0.5;
	}
	if (p_variant->get_v_grow_direction() == Control::GROW_DIRECTION_BEGIN)
	{
		target_position.y = p_current_rect.get_end().y - p_target_size.y;
	}
	else if (p_variant->get_v_grow_direction() == Control::GROW_DIRECTION_BOTH)
	{
		target_position.y = p_current_rect.get_center().y - p_target_size.y * 0.5;
	}
	return Rect2(target_position, p_target_size);
}

void SpxSayBubble::Internal::commit_layout(Control *p_variant, Label *p_label,
		const layout_state::BubbleLayoutResult &p_result)
{
	committing_layout = true;
	if (variant_selection_pending)
	{
		for (int index = 0; index < VARIANT_COUNT; ++index)
		{
			if (Control *candidate = get_variant(static_cast<SpxSayBubbleType>(index)))
			{
				candidate->set_visible(index == static_cast<int>(current_type));
			}
		}
		if (p_label->get_text() != current_text)
		{
			p_label->set_text(current_text);
		}
	}
	p_result.label.apply(p_label);
	p_variant->set_size(p_result.variant_rect.size);
	const Rect2 committed_rect = resize_variant_rect(
		p_variant, p_result.variant_rect, p_variant->get_size());
	p_variant->set_position(committed_rect.position);

	target_variant_rect = committed_rect;
	target_layout_valid = target_variant_rect.has_area();
	variant_selection_pending = false;
	committing_layout = false;
}

Rect2 SpxSayBubble::Internal::get_target_global_rect() const
{
	if (!target_layout_valid || !owner->is_inside_tree() ||
		!owner->is_visible_in_tree())
	{
		return Rect2();
	}
	Label *label = has_content ? get_label(current_type) : nullptr;
	Control *variant = has_content ? get_variant(current_type)
								   : find_active_variant(label);
	if (variant == nullptr || label == nullptr ||
		!variant->is_visible_in_tree() || !label->is_visible_in_tree())
	{
		return Rect2();
	}
	return owner->get_global_transform_with_canvas()
		.xform(target_variant_rect)
		.abs();
}

layout_state::BubbleLayoutResult
spx_say_bubble_detail::layout_engine::TextViewportFitter::solve(
		const FitRequest &p_request)
{
	layout_state::BubbleLayoutResult result;
	if (p_request.label == nullptr) // GCOVR_EXCL_BR_LINE
	{
		return result; // GCOVR_EXCL_LINE
	}

	result.label = layout_state::LabelLayoutTarget::capture(p_request.label);
	if (!p_request.fit_to_viewport)
	{
		text_layout::TextMeasurer measurer(
			p_request.label, p_request.text, result.label.autowrap_mode);
		real_t layout_width = MAX(config::MINIMUM_TEXT_WIDTH,
			result.label.minimum_size.x);
		if (result.label.autowrap_mode == TextServer::AUTOWRAP_OFF)
		{
			layout_width = MAX(layout_width, measurer.get_non_wrapped_width());
		}
		const text_layout::LineMeasurement measurement = measurer.measure(
			layout_width, INFINITY, result.label.max_lines_visible);
		result.label.size = Size2(layout_width,
			MAX(result.label.minimum_size.y, measurement.fitting_text_height));
		return result;
	}

	if (!p_request.has_viewport_space &&
		p_request.preserve_layout_without_viewport)
	{
		return result;
	}

	result.label.autowrap_mode = TextServer::AUTOWRAP_WORD_SMART;
	result.label.max_lines_visible = -1;
	result.label.overrun_behavior = TextServer::OVERRUN_NO_TRIMMING;
	text_layout::TextMeasurer word_measurer(
		p_request.label, p_request.text, TextServer::AUTOWRAP_WORD_SMART);
	const real_t preferred_width = ideal_text_width;
	const auto compact_size = [&](text_layout::TextMeasurer &p_measurer, real_t p_width,
								  const text_layout::LineMeasurement &p_layout) -> Size2 {
		const bool truncated = p_layout.fitting_line_count < p_layout.total_line_count;
		real_t required_width = p_layout.max_line_width;
		if (truncated)
		{
			const real_t with_ellipsis = p_measurer.width_with_ellipsis(p_request.label, p_layout);
			required_width = MAX(required_width, with_ellipsis);
		}
		const real_t candidate = MAX(MIN(config::NORMAL_MINIMUM_TEXT_WIDTH, preferred_width),
			Math::ceil(required_width));
		if (p_layout.total_line_count > 0 && candidate < p_width)
		{
			// A complete fallback may intentionally exceed the available height.
			const text_layout::LineMeasurement trial = p_measurer.measure(candidate,
				truncated ? p_request.available_text_height : INFINITY);
			if (trial.total_line_count == p_layout.total_line_count &&
				trial.fitting_line_count == p_layout.fitting_line_count &&
				trial.full_text_height <= p_layout.full_text_height &&
				trial.fitting_text_height <= p_layout.fitting_text_height &&
				trial.max_line_width <= candidate &&
				(!truncated || p_measurer.fits_ellipsis(p_request.label, trial.fitting_line_count, candidate)))
			{
				return Size2(candidate, MAX(p_request.authored_minimum_height, trial.fitting_text_height));
			}
		}
		return Size2(p_width, MAX(p_request.authored_minimum_height, p_layout.fitting_text_height));
	};

	if (!p_request.has_viewport_space)
	{
		result.label.size = compact_size(word_measurer, preferred_width, word_measurer.measure(preferred_width));
		result.label.minimum_size =
			Size2(result.label.size.x, p_request.authored_minimum_height);
		previous_layout_valid = false;
		return result;
	}

	const real_t available_width = MAX(
		config::MINIMUM_TEXT_WIDTH,
		Math::floor(p_request.available_text_width));
	const real_t available_height = p_request.available_text_height;
	real_t maximum_expanded_width = available_width;
	if (max_auto_expand_width > 0.0)
	{
		maximum_expanded_width = MIN(
			maximum_expanded_width,
			MAX(preferred_width, max_auto_expand_width));
	}

	const text_layout::LineMeasurement preferred_measurement =
		word_measurer.measure(preferred_width, available_height);
	const bool same_previous_layout =
		previous_layout_valid &&
		previous_text == p_request.text;

	real_t target_width = MIN(available_width, preferred_width);
	if (same_previous_layout && previous_width > preferred_width)
	{
		const bool preferred_has_recovery_room =
			available_width + CMP_EPSILON >=
				preferred_width + config::FULL_DISPLAY_RECOVERY_MARGIN &&
			available_height + CMP_EPSILON >=
				preferred_measurement.full_text_height +
					config::FULL_DISPLAY_RECOVERY_MARGIN;
		if (!preferred_has_recovery_room)
		{
			target_width = MIN(previous_width, maximum_expanded_width);
		}
	}

	if (same_previous_layout && previous_truncated)
	{
		const bool must_shrink =
			target_width < previous_width - CMP_EPSILON;
		const bool can_grow =
			target_width >= previous_width +
				config::PARTIAL_LAYOUT_GROW_HYSTERESIS ||
			Math::is_equal_approx(target_width, preferred_width);
		if (!must_shrink && !can_grow)
		{
			target_width = previous_width;
		}
	}

	text_layout::LineMeasurement word_measurement =
		word_measurer.measure(target_width, available_height);
	if (auto_expand_to_fit &&
		word_measurement.full_text_height > available_height + CMP_EPSILON &&
		maximum_expanded_width > target_width + CMP_EPSILON)
	{
		const real_t expanded_width = word_measurer.find_minimum_width(
			target_width + 1.0, maximum_expanded_width, available_height);
		if (expanded_width > target_width + CMP_EPSILON)
		{
			target_width = expanded_width;
			word_measurement =
				word_measurer.measure(target_width, available_height);
		}
	}

	if (word_measurement.total_line_count <= 0) // GCOVR_EXCL_START
	{
		result.label.minimum_size =
			Size2(target_width, p_request.authored_minimum_height);
		result.label.size = result.label.minimum_size;
		return result;
	} // GCOVR_EXCL_STOP

	if (word_measurement.full_text_height <= available_height + CMP_EPSILON)
	{
		result.label.minimum_size = compact_size(word_measurer, target_width, word_measurement);
		result.truncated = false;
		result.complete = word_measurement.max_line_width <= target_width + CMP_EPSILON;
	}
	else
	{
		text_layout::TextMeasurer arbitrary_measurer(
			p_request.label, p_request.text, TextServer::AUTOWRAP_ARBITRARY);
		const text_layout::LineMeasurement partial_measurement =
			arbitrary_measurer.measure(target_width, available_height);
		result.label.autowrap_mode = TextServer::AUTOWRAP_ARBITRARY;
		result.label.minimum_size = compact_size(arbitrary_measurer, target_width, partial_measurement);
		result.truncated = partial_measurement.fitting_line_count < partial_measurement.total_line_count;
		result.complete = !result.truncated && partial_measurement.full_text_height <= available_height + CMP_EPSILON &&
				partial_measurement.max_line_width <= target_width + CMP_EPSILON;
		if (result.truncated)
		{
			result.label.max_lines_visible = partial_measurement.fitting_line_count;
			result.label.overrun_behavior = TextServer::OVERRUN_TRIM_ELLIPSIS;
		}
	}

	result.label.size = result.label.minimum_size;
	previous_layout_valid = true;
	previous_text = p_request.text;
	// Recovery margins track the fitting width, independent of the final label size.
	previous_width = target_width;
	previous_truncated = result.truncated;
	return result;
}
Control *SpxSayBubble::Internal::find_active_variant(Label *&r_label,
		int *r_type_index) const
{
	r_label = nullptr;
	if (r_type_index != nullptr)
	{
		*r_type_index = -1;
	}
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
			if (r_type_index != nullptr)
			{
				*r_type_index = index;
			}
			return variant;
		}
	}
	return nullptr;
}


void SpxSayBubble::set_label_text(SpxSayBubbleType p_type, const String &p_text,
		int64_t p_speech_sequence)
{
	data->set_label_text(p_type, p_text, p_speech_sequence);
}

void SpxSayBubble::Internal::set_label_text(SpxSayBubbleType p_type,
		const String &p_text, int64_t p_speech_sequence)
{
	Label *label = get_label(p_type);
	ERR_FAIL_NULL_MSG(label, "The selected SpxSayBubble variant has no Label node.");

	const bool is_new_speech =
			!has_content || current_speech_sequence != p_speech_sequence;
	const bool content_changed =
			!has_content ||
			current_type != p_type ||
			current_text != p_text;
	const bool measurement_changed =
			!has_content ||
			static_cast<int>(current_type) / 2 != static_cast<int>(p_type) / 2 ||
			current_text != p_text;
	variant_selection_pending = true;

	if (is_new_speech)
	{
		current_speech_sequence = p_speech_sequence;
		overlap_manager.request_promotion(owner, p_speech_sequence);
	}

	if (!content_changed)
	{
		queue_layout();
		return;
	}

	current_type = p_type;
	current_text = p_text;
	has_content = true;
	content_pending = true;

	if (measurement_changed)
	{
		text_fitter.invalidate();
	}
	queue_layout();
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
