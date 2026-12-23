/**************************************************************************/
/*  spx_list_item.cpp                                                     */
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

#include "spx_list_item.h"
#include "scene/gui/line_edit.h"
#include "scene/gui/button.h"
#include "scene/gui/label.h"
#include "scene/gui/panel.h"
#include "core/input/input_event.h"

#include "scene/resources/style_box_flat.h"

class SpxListItem::Internal
{
public:
    SpxListItem *mHost;

    Label *index_label = nullptr;
    Label *text_label = nullptr;
    Panel *background = nullptr;
    LineEdit *editor = nullptr;

    Ref<StyleBoxFlat> style;
    bool editing = false;
    String item_text;

    float index_width = 30.0f;

    int item_index = -1;

    bool selected = false;

    Button *delete_button = nullptr;

    Internal(SpxListItem *p_host) : mHost(p_host)
    {
    }

    String editor_text() const
    {
        // Match HTML input[type=text]: remove line breaks, keep all content.
        return item_text.replace("\r", "").replace("\n", "");
    }

    void update_layout()
    {
        const float width = mHost->get_size().x;

        index_label->set_position(Vector2(2, 0));

        index_label->set_size(Vector2(
            MAX(0.0f, index_width - 4),
            ROW_HEIGHT));

        background->set_position(Vector2(
            index_width + 2, 1));

        background->set_size(Vector2(
            MAX(0.0f, width - index_width - 5),
            ROW_HEIGHT - 2));

        const float bg_width = background->get_size().x;

        const float button_width = 22.0f;

        const float reserved_width =
            selected ? button_width : 0.0f;

        text_label->set_position(Vector2(5, 0));

        const Vector2 text_size(
            MAX(0.0f, bg_width - 10 - reserved_width),
            ROW_HEIGHT - 2);
        text_label->set_size(text_size);

        delete_button->set_position(Vector2(
            bg_width - button_width, 0));

        delete_button->set_size(Vector2(
            button_width, ROW_HEIGHT - 2));
        editor->set_position(text_label->get_position());

        editor->set_size(text_size);
    }
};

SpxListItem::SpxListItem() : mData(new Internal(this))
{
    buildUI();

    bindSignal();

    set_mouse_filter(MOUSE_FILTER_PASS);

    mData->index_label->set_mouse_filter(
        MOUSE_FILTER_IGNORE);

    mData->background->set_mouse_filter(
        MOUSE_FILTER_IGNORE);

    mData->text_label->set_mouse_filter(
        MOUSE_FILTER_IGNORE);

    mData->delete_button->set_mouse_filter(
        MOUSE_FILTER_STOP);
}

SpxListItem::~SpxListItem()
{
}

void SpxListItem::_bind_methods()
{
    ADD_SIGNAL(MethodInfo(
        "select_requested",
        PropertyInfo(Variant::INT, "index")));

    ADD_SIGNAL(MethodInfo(
        "delete_requested",
        PropertyInfo(Variant::INT, "index")));
    ADD_SIGNAL(MethodInfo(
        "finish_requested",
        PropertyInfo(Variant::INT, "index"),
        PropertyInfo(Variant::BOOL, "commit")));
}

void SpxListItem::_notification(int p_what)
{
    if (p_what == NOTIFICATION_RESIZED)
    {
        mData->update_layout();
    }
}

void SpxListItem::gui_input(const Ref<InputEvent> &p_event)
{
    Ref<InputEventMouseButton> mouse = p_event;

    if (mouse.is_valid() &&
        mouse->is_pressed() &&
        mouse->get_button_index() == MouseButton::LEFT)
    {
        if (mData->item_index < 0)
        {
            return;
        }

        emit_signal("select_requested", mData->item_index);

        accept_event();
    }
}

void SpxListItem::begin_edit()
{
    if (mData->item_index < 0 ||
        mData->editing)
    {
        return;
    }

    mData->editing = true;
    mData->editor->set_text(mData->editor_text());

    mData->text_label->hide();
    mData->editor->show();

    if (mData->editor->is_visible_in_tree())
    {
        mData->editor->grab_focus();
        mData->editor->edit();
    }
    mData->editor->select_all();
}

void SpxListItem::cancel_edit()
{
    // Hiding a focused LineEdit can synchronously emit focus_exited.
    mData->editing = false;
    mData->editor->hide();
    mData->text_label->show();
}

void SpxListItem::bind_item(int p_index, const String &p_text)
{
    cancel_edit();
    mData->item_text = p_text;

    set_selected(false);

    mData->item_index = p_index;

    mData->index_label->set_text(
        itos(p_index + 1));

    mData->text_label->set_text(
        p_text.get_slice("\n", 0).get_slice("\r", 0));

    show();
}

void SpxListItem::unbind_item()
{
    cancel_edit();
    mData->item_text = String();

    set_selected(false);

    mData->item_index = -1;

    mData->index_label->set_text("");
    mData->text_label->set_text("");

    hide();
}

void SpxListItem::set_index_width(float p_width)
{
    mData->index_width = MAX(0.0f, p_width);
    mData->update_layout();
}

void SpxListItem::set_row_color(const Color &p_color)
{
    mData->style->set_bg_color(p_color);
}

int SpxListItem::get_item_index() const
{
    return mData->item_index;
}

void SpxListItem::set_selected(bool p_selected)
{
    if (mData->selected == p_selected)
    {
        return;
    }
    mData->selected = p_selected;

    mData->delete_button->set_visible(p_selected);

    mData->update_layout();
}

bool SpxListItem::is_selected() const
{
    return mData->selected;
}

void SpxListItem::on_delete_pressed()
{
    if (mData->item_index < 0)
    {
        return;
    }

    emit_signal(
        "delete_requested",
        mData->item_index);
}

String SpxListItem::get_edit_text() const
{
    const String text = mData->editor->get_text();
    // Preserve a multiline source when its single-line preview was untouched.
    return text == mData->editor_text() ? mData->item_text : text;
}

void SpxListItem::on_text_submitted(const String &)
{
    request_commit();
}

void SpxListItem::request_commit()
{
    if (mData->editing)
    {
        emit_signal("finish_requested", mData->item_index, true);
    }
}

void SpxListItem::on_editor_input(const Ref<InputEvent> &p_event)
{
    Ref<InputEventKey> key = p_event;
    if (mData->editing && key.is_valid() && key->is_pressed() && key->get_keycode() == Key::ESCAPE)
    {
        mData->editor->accept_event();
        emit_signal("finish_requested", mData->item_index, false);
    }
}

void SpxListItem::buildUI()
{
    mData->index_label = memnew(Label);
    mData->background = memnew(Panel);
    add_child(mData->index_label);
    add_child(mData->background);

    auto label = mData->index_label;

    label->set_horizontal_alignment(
        HORIZONTAL_ALIGNMENT_RIGHT);

    label->set_vertical_alignment(
        VERTICAL_ALIGNMENT_CENTER);

    label->add_theme_font_size_override(
        "font_size", 12);

    label->add_theme_color_override(
        "font_color", Color(0.34, 0.37, 0.46));

    auto &style = mData->style;
    style.instantiate();

    style->set_bg_color(Color(1.0, 0.4, 0.1));
    style->set_corner_radius_all(4);

    mData->background->add_theme_style_override(
        "panel", style);

    {
        auto label = memnew(Label);
        mData->text_label = label;

        mData->background->add_child(label);

        label->set_horizontal_alignment(
            HORIZONTAL_ALIGNMENT_LEFT);

        label->set_vertical_alignment(
            VERTICAL_ALIGNMENT_CENTER);

        label->add_theme_font_size_override("font_size", 12);
        label->add_theme_color_override("font_color", Color(1, 1, 1));

        label->set_text_overrun_behavior(
            TextServer::OVERRUN_TRIM_ELLIPSIS);
    }
    {
        auto button = memnew(Button);
        mData->delete_button = button;

        mData->background->add_child(button);

        button->set_text(String::utf8("×"));
        button->set_flat(true); // Hide the default background while idle.

        button->add_theme_font_size_override(
            "font_size", 16);

        button->hide();

        Ref<StyleBoxEmpty> empty;
        empty.instantiate();

        button->add_theme_style_override("normal", empty);
        button->add_theme_style_override("hover", empty);
        button->add_theme_style_override("pressed", empty);
        button->add_theme_style_override("focus", empty);
        button->add_theme_style_override("disabled", empty);

        button->set_focus_mode(FOCUS_NONE);
    }

    {
        auto editor = memnew(LineEdit);
        mData->editor = editor;

        mData->background->add_child(editor);

        editor->add_theme_font_size_override(
            "font_size", 12);

        editor->add_theme_color_override(
            "font_color", Color(1, 1, 1));

        Ref<StyleBoxEmpty> empty;
        empty.instantiate();

        // LineEdit includes both styles when computing its minimum size.
        editor->add_theme_constant_override("minimum_character_width", 0);
        editor->add_theme_style_override("normal", empty);
        editor->add_theme_style_override("read_only", empty);
        editor->add_theme_style_override("focus", empty);

        editor->set_mouse_filter(MOUSE_FILTER_STOP);

        editor->hide();
    }
}

void SpxListItem::bindSignal()
{
    mData->delete_button->connect(
        "pressed",
        callable_mp(
            this,
            &SpxListItem::on_delete_pressed));
    mData->editor->connect("focus_exited", callable_mp(this, &SpxListItem::request_commit));
    mData->editor->connect("gui_input", callable_mp(this, &SpxListItem::on_editor_input));
    mData->editor->connect(
        "text_submitted",
        callable_mp(
            this,
            &SpxListItem::on_text_submitted));
}
