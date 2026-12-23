/**************************************************************************/
/*  spx_list_item.h                                                       */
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

#ifndef SPX_LIST_ITEM_H
#define SPX_LIST_ITEM_H

#include "scene/gui/control.h"

#include <memory>

class SpxListItem : public Control
{
    GDCLASS(SpxListItem, Control);

protected:
    static void _bind_methods();
    void _notification(int p_what);
    void gui_input(const Ref<InputEvent> &p_event) override;

    void on_editor_input(const Ref<InputEvent> &p_event);
    void request_commit();

public:
    String get_edit_text() const;
    void begin_edit();
    void cancel_edit();
    static constexpr int ROW_HEIGHT = 24;

    void bind_item(int p_index, const String &p_text);
    void unbind_item();

    void set_index_width(float p_width);
    void set_row_color(const Color &p_color);

    int get_item_index() const;

    void set_selected(bool p_selected);
    bool is_selected() const;

    void on_delete_pressed();
    void on_text_submitted(const String &p_text);

    void buildUI();
    void bindSignal();

    SpxListItem();
    ~SpxListItem();

protected:
    class Internal;
    std::unique_ptr<Internal> mData;
};

#endif
