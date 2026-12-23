/**************************************************************************/
/*  spx_list_footer.cpp                                                   */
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

#include "spx_list_footer.h"

#include "scene/gui/button.h"
#include "scene/gui/label.h"
#include "scene/resources/font.h"
#include "scene/resources/style_box_flat.h"

class SpxListFooter::Internal
{
public:
    SpxListFooter *mHost = nullptr;

    Button *add_button = nullptr;
    Label *length_label = nullptr;
    int length = 0;
    Control *spacer = nullptr;

    Ref<StyleBoxFlat> panel_style;

    static constexpr float BAR_HEIGHT = 22.0f;
    static constexpr float BUTTON_WIDTH = 22.0f;

    Internal(SpxListFooter *p_host)
        : mHost(p_host)
    {
    }

    void buildUI()
    {
        mHost->set_custom_minimum_size(
            Vector2(0, BAR_HEIGHT));

        add_button = memnew(Button);
        mHost->add_child(add_button);

        add_button->set_text("+");
        add_button->set_flat(true);

        add_button->set_custom_minimum_size(
            Vector2(BUTTON_WIDTH, BAR_HEIGHT));

        add_button->set_focus_mode(
            Control::FOCUS_NONE);

        length_label = memnew(Label);
        length_label->set_clip_text(true);
        mHost->add_child(length_label);

        length_label->set_h_size_flags(
            Control::SIZE_EXPAND_FILL);

        length_label->set_horizontal_alignment(
            HORIZONTAL_ALIGNMENT_CENTER);

        length_label->set_vertical_alignment(
            VERTICAL_ALIGNMENT_CENTER);

        length_label->add_theme_font_size_override(
            "font_size", 12);

        // Match the add button width to keep the label centered.
        spacer = memnew(Control);
        mHost->add_child(spacer);

        spacer->set_custom_minimum_size(
            Vector2(
                add_button->get_combined_minimum_size().x,
                0));

        spacer->set_mouse_filter(
            Control::MOUSE_FILTER_IGNORE);
    }

    void buildStyle()
    {
        panel_style.instantiate();

        panel_style->set_bg_color(Color(1, 1, 1));

        panel_style->set_corner_radius(
            CORNER_BOTTOM_LEFT, 4);

        panel_style->set_corner_radius(
            CORNER_BOTTOM_RIGHT, 4);

        const Color text_color(
            0.341176, 0.368627, 0.458824);

        length_label->add_theme_color_override(
            "font_color", text_color);

        add_button->add_theme_color_override(
            "font_color", text_color);
    }
};

void SpxListFooter::_bind_methods()
{
    ADD_SIGNAL(MethodInfo("add_requested"));
}

void SpxListFooter::_notification(int p_what)
{
    switch (p_what)
    {
    case NOTIFICATION_SORT_CHILDREN:
        set_length(mData->length);
        break;
    case NOTIFICATION_DRAW:
    {
        draw_style_box(
            mData->panel_style,
            Rect2(Vector2(), get_size()));

        break;
    }

    case NOTIFICATION_RESIZED:
    {
        queue_redraw();
        break;
    }
    }
}

SpxListFooter::SpxListFooter() : mData(new Internal(this))
{
    mData->buildUI();

    mData->buildStyle();

    set_length(0);

    mData->add_button->connect(
        "pressed",
        callable_mp(
            this,
            &SpxListFooter::on_add_pressed));
}

SpxListFooter::~SpxListFooter()
{
}

void SpxListFooter::set_editable(bool p_editable)
{
    mData->add_button->set_disabled(!p_editable);
}

void SpxListFooter::set_length(int p_length)
{
    mData->length = p_length;
    Label *label = mData->length_label;
    const String count = itos(p_length);
    const String text = "length: " + count;
    // Keep the count visible when the full caption cannot fit.
    const float width = label->get_theme_font("font")->get_string_size(
        text, HORIZONTAL_ALIGNMENT_LEFT, -1, label->get_theme_font_size("font_size")).x;
    label->set_text(width <= label->get_size().x ? text : count);
}

void SpxListFooter::on_add_pressed()
{
    emit_signal("add_requested");
}
