/**************************************************************************/
/*  spx_list_body.cpp                                                     */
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

#include "spx_list_body.h"
#include "spx_list_item.h"
#include "scene/gui/scroll_bar.h"
#include "scene/main/viewport.h"
#include "scene/resources/font.h"
#include "scene/resources/style_box_flat.h"
#include "scene/gui/label.h"

class SpxListBody::Internal
{
public:
    SpxListBody *mHost;

    Control *content = nullptr;
    Control *rows_root = nullptr;
    VScrollBar *scroll = nullptr;
    Label *empty_label = nullptr;
    PackedStringArray items;    // Full list contents.
    Vector<SpxListItem *> rows; // Reusable pool of row controls.

    int selected_index = -1;
    Color row_color = Color(1, 0.4, 0.1);
    SpxListItem *editing = nullptr;

    bool editable = true;
    bool synchronized = false;
    Array pending;

    void record(const String &op, int index, const String &text = String())
    {
        if (!synchronized)
        {
            return;
        }
        Dictionary change;
        change["op"] = op;
        change["index"] = index;
        change["text"] = text;
        pending.push_back(change);
    }

    void finish_edit(bool commit)
    {
        if (!editing)
        {
            return;
        }

        auto row = editing;
        editing = nullptr;
        const int index = row->get_item_index();
        if (commit && index >= 0 && index < items.size())
        {
            const String text = row->get_edit_text();
            if (items[index] != text)
            {
                record("set", index, text);
                items.set(index, text);
            }
            row->bind_item(index, items[index]);
            row->set_selected(index == selected_index);
        }
        else
        {
            row->cancel_edit();
        }
    }

    int last_first_index = 0;

    float index_width = 30.0f;

    int head = 0;

    Internal(SpxListBody *p_host)
        : mHost(p_host)
    {
    }

    static constexpr float SCROLL_WIDTH = 12.0f;
    static constexpr int RETAINED_POOL_SIZE = 30;

    void update_index_width()
    {
        const int count = MAX(1, items.size());

        Ref<Font> font =
            mHost->get_theme_font("font", "Label");

        const float width =
            font->get_string_size(
                    itos(count),
                    HORIZONTAL_ALIGNMENT_LEFT,
                    -1,
                    12)
                .x;

        const float new_width =
            Math::ceil(width) + 6.0f;

        if (index_width == new_width)
        {
            return;
        }

        index_width = new_width;

        for (auto row : rows)
        {
            row->set_index_width(index_width);
        }
    }

    void update_layout()
    {
        head = 0;

        const Vector2 size = mHost->get_size();

        const double total_height =
            double(items.size()) *
            SpxListItem::ROW_HEIGHT;

        const Vector2 scroll_min_size =
            scroll->get_combined_minimum_size();

        const float scroll_width =
            MAX(SCROLL_WIDTH, scroll_min_size.x);

        const bool need_scroll =
            size.y > scroll_min_size.y &&
            total_height > size.y;

        const float content_width =
            MAX(0.0f,
                size.x -
                    (need_scroll ? scroll_width : 0.0f));

        content->set_position(Vector2(0, 0));

        content->set_size(Vector2(
            content_width,
            size.y));

        scroll->set_visible(need_scroll);

        if (need_scroll)
        {
            scroll->set_position(Vector2(
                content_width, 0));

            scroll->set_size(Vector2(
                scroll_width,
                size.y));
        }

        const int required = calculate_pool_size();

        update_scroll_range();

        resize_pool(required);

        layout_rows(required);

        refresh_rows(required);

        empty_label->set_visible(items.is_empty());
    }

    void refresh_rows(int required)
    {
        const int first_index = get_first_visible_index();

        for (int i = 0; i < required; ++i)
        {
            bind_row(i, first_index + i, required);
        }

        for (int i = required; i < rows.size(); ++i)
        {
            rows[i]->unbind_item();
        }

        last_first_index = first_index;
    }

    int calculate_pool_size() const
    {
        const float height = content->get_size().y;

        if (height <= 0)
        {
            return 0;
        }

        return Math::ceil(height / SpxListItem::ROW_HEIGHT) + 1;
    }

    void resize_pool(int required)
    {
        while (rows.size() < required)
        {
            auto row = memnew(SpxListItem);

            rows_root->add_child(row);

            rows.push_back(row);

            row->set_index_width(index_width);

            row->unbind_item();

            row->connect(
                "select_requested",
                callable_mp(
                    mHost,
                    &SpxListBody::on_item_select_requested));

            row->connect(
                "delete_requested",
                callable_mp(
                    mHost,
                    &SpxListBody::on_item_delete_requested));
            row->connect(
                "finish_requested",
                callable_mp(
                    mHost,
                    &SpxListBody::on_finish_requested));
        }

        // Layout resets the ring head. Keep the focused control at its new
        // logical slot before trimming the pool, including after scroll clamping.
        if (editing)
        {
            const int slot = editing->get_item_index() - get_first_visible_index();
            if (slot < 0 || slot >= required)
            {
                finish_edit(true);
            }
            else if (rows[slot] != editing)
            {
                const int old_slot = rows.find(editing);
                rows.write[old_slot] = rows[slot];
                rows.write[slot] = editing;
            }
        }

        // Keep a minimum pool to reuse when the viewport grows.
        const int retained = MAX(
            required,
            RETAINED_POOL_SIZE);

        while (rows.size() > retained)
        {
            auto row = rows[rows.size() - 1];

            rows.remove_at(rows.size() - 1);

            row->unbind_item();

            rows_root->remove_child(row);

            row->queue_free();
        }
    }

    void layout_rows(int required)
    {
        const float width = content->get_size().x;

        for (int i = 0; i < required; ++i)
        {
            auto row = get_row(i, required);

            row->set_position(Vector2(
                0,
                i * SpxListItem::ROW_HEIGHT));

            row->set_size(Vector2(
                width,
                SpxListItem::ROW_HEIGHT));
        }

        for (int i = required; i < rows.size(); ++i)
        {
            rows[i]->unbind_item();
        }

        update_scroll_offset();
    }

    void update_scroll_offset()
    {
        rows_root->set_position(Vector2(
            0,
            -get_partial_offset()));
    }

    void update_scroll_range()
    {
        const bool was_blocked = scroll->is_blocking_signals();

        scroll->set_block_signals(true);

        const double total_height =
            double(items.size()) *
            SpxListItem::ROW_HEIGHT;

        const double page_height =
            content->get_size().y;

        const double offset = scroll->get_value();
        scroll->set_min(0.0);
        scroll->set_max(MAX(total_height, page_height));
        scroll->set_page(page_height);
        scroll->set_step(1.0);
        scroll->set_value(CLAMP(offset, 0.0, MAX(0.0, total_height - page_height)));

        scroll->set_block_signals(was_blocked);
    }

    int get_first_visible_index() const
    {
        return int(Math::floor(
            scroll->get_value() /
            SpxListItem::ROW_HEIGHT));
    }

    float get_partial_offset() const
    {
        return scroll->get_value() -
               get_first_visible_index() *
                   SpxListItem::ROW_HEIGHT;
    }

    // Both callers iterate [0, active_count) using the same layout snapshot.
    SpxListItem *get_row(int logical_index, int active_count) const
    {
        const int physical_index =
            (head + logical_index) % active_count;

        return rows[physical_index];
    }

    void bind_row(int logical_index, int data_index, int active_count)
    {
        auto row = get_row(logical_index, active_count);

        if (row == editing)
        {
            return;
        }

        if (data_index >= items.size())
        {
            row->unbind_item();
            return;
        }

        row->set_row_color(row_color);
        row->bind_item(data_index, items[data_index]);

        row->set_selected(
            data_index == selected_index);
    }

    void scroll_rows()
    {
        const int required = calculate_pool_size();

        if (required <= 0)
        {
            return;
        }

        const int first_index = get_first_visible_index();

        // Finish before rotating the pool, while the old binding is valid.
        if (editing && (selected_index < first_index || selected_index >= first_index + required))
        {
            finish_edit(true);
        }

        const int delta = first_index - last_first_index;

        // Layout always refreshes the initial bindings before scrolling.
        if (Math::abs(delta) >= required)
        {
            head = 0;

            refresh_rows(required);
            layout_rows(required);
            return;
        }

        // Scrolling within a row only changes the offset.
        if (delta == 0)
        {
            update_scroll_offset();
            return;
        }

        // Rotate the pool and rebind only newly visible rows.
        head = (head + delta) % required;

        if (head < 0)
        {
            head += required;
        }

        if (delta > 0)
        {
            for (int i = required - delta;
                 i < required; ++i)
            {
                bind_row(i, first_index + i, required);
            }
        }
        else
        {
            for (int i = 0; i < -delta; ++i)
            {
                bind_row(i, first_index + i, required);
            }
        }

        layout_rows(required);

        last_first_index = first_index;
    }

    Ref<StyleBoxFlat> create_scroll_style(
        const Color &p_color)
    {
        Ref<StyleBoxFlat> style;
        style.instantiate();

        style->set_bg_color(p_color);
        style->set_corner_radius_all(6);

        return style;
    }

    void build_scroll_style()
    {
        scroll->add_theme_style_override(
            "scroll",
            create_scroll_style(Color("#D5E0ED")));

        scroll->add_theme_style_override(
            "scroll_focus",
            create_scroll_style(Color("#D5E0ED")));

        scroll->add_theme_style_override(
            "grabber",
            create_scroll_style(Color("#9BA9BC")));

        scroll->add_theme_style_override(
            "grabber_highlight",
            create_scroll_style(Color("#8798AD")));

        scroll->add_theme_style_override(
            "grabber_pressed",
            create_scroll_style(Color("#74869E")));
    }
};

//-------------------------
void SpxListBody::_bind_methods()
{
    ADD_SIGNAL(MethodInfo(
        "length_changed",
        PropertyInfo(Variant::INT, "length")));
}

void SpxListBody::_notification(int p_what)
{
    if (p_what == NOTIFICATION_EXIT_TREE)
    {
        mData->finish_edit(true);
    }
    else if (p_what == NOTIFICATION_RESIZED)
    {
        mData->update_layout();
    }
}

SpxListBody::SpxListBody() : mData(new Internal(this))
{
    set_process_input(true);
    mData->content = memnew(Control);
    mData->scroll = memnew(VScrollBar);
    mData->build_scroll_style();

    add_child(mData->content);
    add_child(mData->scroll);

    mData->content->set_mouse_filter(MOUSE_FILTER_PASS);
    mData->content->set_clip_contents(true);

    mData->rows_root = memnew(Control);

    mData->content->add_child(mData->rows_root);

    mData->rows_root->set_mouse_filter(
        Control::MOUSE_FILTER_IGNORE);

    {
        mData->empty_label = memnew(Label);

        mData->content->add_child(
            mData->empty_label);

        mData->empty_label->set_text("(empty)");

        mData->empty_label->set_horizontal_alignment(
            HORIZONTAL_ALIGNMENT_CENTER);

        mData->empty_label->set_vertical_alignment(
            VERTICAL_ALIGNMENT_CENTER);

        mData->empty_label->add_theme_font_size_override(
            "font_size", 12);

        mData->empty_label->add_theme_color_override(
            "font_color", Color("#575E75"));

        mData->empty_label->set_mouse_filter(
            Control::MOUSE_FILTER_IGNORE);

        mData->empty_label->set_anchors_and_offsets_preset(
            Control::PRESET_FULL_RECT);
    }
    mData->update_layout();

    mData->scroll->connect(
        "value_changed",
        callable_mp(
            this,
            &SpxListBody::on_scroll_value_changed));
}

SpxListBody::~SpxListBody()
{
}

void SpxListBody::input(const Ref<InputEvent> &p_event)
{
    if (mData->selected_index < 0 || !is_visible_in_tree())
    {
        return;
    }

    Ref<InputEventMouseButton> mouse = p_event;
    if (mouse.is_null() || !mouse->is_pressed() || mouse->get_button_index() != MouseButton::LEFT)
    {
        return;
    }

    // Check the actual hit before GUI dispatch so the editor and delete
    // button keep receiving clicks, even when the editor no longer has focus.
    Control *hit = get_viewport()->gui_find_control(mouse->get_position());
    if (hit && mData->rows_root->is_ancestor_of(hit))
    {
        return;
    }

    mData->finish_edit(true);
    mData->selected_index = -1;
    for (auto row : mData->rows)
    {
        row->set_selected(false);
    }
}

void SpxListBody::gui_input(const Ref<InputEvent> &p_event)
{
    VScrollBar *scroll = mData->scroll;
    Ref<InputEventMouseButton> mouse = p_event;
    if (mouse.is_valid() && mouse->is_pressed()) {
        if (mouse->get_button_index() == MouseButton::WHEEL_UP || mouse->get_button_index() == MouseButton::WHEEL_DOWN) {
            const int direction = mouse->get_button_index() == MouseButton::WHEEL_UP ? -1 : 1;
            scroll->set_value(scroll->get_value() + direction * SpxListItem::ROW_HEIGHT * 3 * mouse->get_factor());
            accept_event();
        }
    }
    Ref<InputEventPanGesture> pan = p_event;
    if (pan.is_valid()) {
        scroll->set_value(scroll->get_value() + pan->get_delta().y * SpxListItem::ROW_HEIGHT);
        accept_event();
    }
    Ref<InputEventScreenDrag> drag = p_event;
    if (drag.is_valid()) {
        scroll->set_value(scroll->get_value() - drag->get_relative().y);
        accept_event();
    }
}

void SpxListBody::set_items(const PackedStringArray &p_items, const Color &p_color)
{
    if (mData->row_color != p_color)
    {
        mData->row_color = p_color;
        for (auto row : mData->rows)
        {
            row->set_row_color(p_color);
        }
    }
    if (mData->items == p_items)
    {
        return;
    }

    mData->finish_edit(false);
    mData->items = p_items;

    mData->selected_index = -1;

    mData->update_index_width();

    mData->update_layout();

    emit_signal(
        "length_changed",
        mData->items.size());
}

void SpxListBody::reset_items(const PackedStringArray &p_items, const Color &p_color, bool p_editable)
{
    // A source replacement can have exactly the same display strings.
    mData->finish_edit(false);
    mData->pending.clear();
    mData->synchronized = true;
    mData->editable = p_editable;
    mData->selected_index = -1;
    for (auto row : mData->rows)
    {
        row->set_selected(false);
    }
    set_items(p_items, p_color);
}

Array SpxListBody::pending_operations(bool p_finish_edit)
{
    if (p_finish_edit)
    {
        mData->finish_edit(true);
    }
    return mData->pending;
}

void SpxListBody::append_item(const String &p_text)
{
    if (!mData->editable)
    {
        return;
    }
    mData->finish_edit(true);
    mData->record("append", mData->items.size(), p_text);
    mData->items.push_back(p_text);

    mData->selected_index = -1;

    mData->update_index_width();

    mData->update_layout();

    // Scroll to the last page.
    mData->scroll->set_value(
        mData->scroll->get_max() -
        mData->scroll->get_page());
    on_item_select_requested(mData->items.size() - 1);

    emit_signal(
        "length_changed",
        mData->items.size());
}

void SpxListBody::on_item_select_requested(int p_index)
{
    if (!mData->editable || p_index < 0 || p_index >= mData->items.size())
    {
        return;
    }
    if (mData->editing && mData->selected_index == p_index)
    {
        return;
    }
    mData->finish_edit(true);
    mData->selected_index = p_index;
    for (auto row : mData->rows)
    {
        row->set_selected(row->get_item_index() == p_index);
        if (row->is_selected())
        {
            mData->editing = row;
        }
    }
    if (mData->editing)
    {
        mData->editing->begin_edit();
    }
}

void SpxListBody::on_item_delete_requested(int p_index)
{
    if (!mData->editable || p_index < 0 ||
        p_index >= mData->items.size())
    {
        return;
    }

    mData->finish_edit(mData->selected_index != p_index);
    mData->record("delete", p_index);
    mData->items.remove_at(p_index);
    if (mData->selected_index == p_index)
    {
        mData->selected_index = -1;
    }
    else if (mData->selected_index > p_index)
    {
        --mData->selected_index;
    }

    mData->update_index_width();

    mData->update_layout();

    emit_signal(
        "length_changed",
        mData->items.size());
}

void SpxListBody::on_scroll_value_changed(double p_value)
{
    mData->scroll_rows();
}

void SpxListBody::on_finish_requested(int p_index, bool p_commit)
{
    if (mData->editing && mData->editing->get_item_index() == p_index)
    {
        mData->finish_edit(p_commit);
    }
}
