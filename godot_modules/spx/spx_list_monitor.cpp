/**************************************************************************/
/*  spx_list_monitor.cpp                                                  */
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

#include "spx_list_monitor.h"
#include "spx_list_body.h"
#include "spx_list_footer.h"
#include "scene/gui/label.h"
#include "scene/resources/style_box_flat.h"
#include "scene/gui/box_container.h"

class SpxListMonitor::Internal
{
public:
    SpxListMonitor *mHost = nullptr;

    Label *header = nullptr;
    SpxListBody *body = nullptr;
    SpxListFooter *footer = nullptr;

    Ref<StyleBoxFlat> panel_style;
    VBoxContainer *layout = nullptr;

    Internal(SpxListMonitor *p_host)
        : mHost(p_host)
    {
    }

    void buildUI()
    {
        layout = memnew(VBoxContainer);

        mHost->add_child(layout);

        layout->add_theme_constant_override(
            "separation", 0);

        mHost->add_theme_constant_override(
            "separation", 0);

        // Header
        header = memnew(Label);
        header->set_autowrap_mode(
            TextServer::AUTOWRAP_WORD_SMART);

        layout->add_child(header);

        header->set_custom_minimum_size(
            Vector2(0, 22));

        header->set_horizontal_alignment(
            HORIZONTAL_ALIGNMENT_CENTER);

        header->set_vertical_alignment(
            VERTICAL_ALIGNMENT_CENTER);

        header->add_theme_font_size_override(
            "font_size", 12);

        Ref<StyleBoxFlat> header_style;
        header_style.instantiate();

        header_style->set_content_margin(SIDE_LEFT, 4);
        header_style->set_content_margin(SIDE_RIGHT, 4);
        header_style->set_content_margin(SIDE_TOP, 3);
        header_style->set_content_margin(SIDE_BOTTOM, 3);

        header_style->set_bg_color(Color(1, 1, 1));

        header_style->set_corner_radius(
            CORNER_TOP_LEFT, 4);

        header_style->set_corner_radius(
            CORNER_TOP_RIGHT, 4);

        header_style->set_border_width(
            SIDE_BOTTOM, 1);

        header_style->set_border_color(
            Color(0, 0, 0, 0.15));

        header->add_theme_style_override(
            "normal", header_style);

        header->add_theme_color_override(
            "font_color",
            Color(0.341176, 0.368627, 0.458824));

        // Body
        body = memnew(SpxListBody);
        layout->add_child(body);

        body->set_v_size_flags(
            Control::SIZE_EXPAND_FILL);

        // Footer
        footer = memnew(SpxListFooter);
        layout->add_child(footer);
    }

    void buildStyle()
    {
        panel_style.instantiate();

        panel_style->set_bg_color(
            Color(0.898039, 0.941176, 1));

        panel_style->set_border_width_all(1);

        panel_style->set_border_color(
            Color(0, 0, 0, 0.15));

        panel_style->set_corner_radius_all(4);

        // Reserve space for the panel border.
        panel_style->set_content_margin_all(1);

        mHost->add_theme_style_override(
            "panel", panel_style);
    }
};

void SpxListMonitor::_bind_methods()
{
}

SpxListMonitor::SpxListMonitor() : mData(new Internal(this))
{
    mData->buildUI();
    mData->buildStyle();

    mData->body->connect(
        "length_changed",
        callable_mp(this, &SpxListMonitor::on_length_changed));

    mData->footer->connect(
        "add_requested",
        callable_mp(this, &SpxListMonitor::on_add_requested));
}

SpxListMonitor::~SpxListMonitor()
{
}

void SpxListMonitor::set_items(const String &p_label, const PackedStringArray &p_items, const Color &p_color)
{
    mData->header->set_text(p_label);

    mData->body->set_items(p_items, p_color);
}

void SpxListMonitor::set_list_state(const String &p_label, const PackedStringArray &p_items, const Color &p_color, bool p_editable)
{
    mData->header->set_text(p_label);
    mData->footer->set_editable(p_editable);
    mData->body->reset_items(p_items, p_color, p_editable);
}

Array SpxListMonitor::pending_operations(bool p_finish_edit)
{
    return mData->body->pending_operations(p_finish_edit);
}

void SpxListMonitor::on_length_changed(int p_length)
{
    mData->footer->set_length(p_length);
}

void SpxListMonitor::on_add_requested()
{
    mData->body->append_item(String());
}
