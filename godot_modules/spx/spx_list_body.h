#ifndef SPX_LIST_BODY_H
#define SPX_LIST_BODY_H

#include "scene/gui/control.h"

#include <memory>

class SpxListBody : public Control
{
    GDCLASS(SpxListBody, Control);

protected:
    static void _bind_methods();
    void _notification(int p_what);
    void input(const Ref<InputEvent> &p_event) override;

public:
    SpxListBody();
    ~SpxListBody();

    void gui_input(const Ref<InputEvent> &p_event) override;
    void set_items(const PackedStringArray &p_items, const Color &p_color = Color(1, 0.4, 0.1));
    void reset_items(const PackedStringArray &p_items, const Color &p_color, bool p_editable);
    Array pending_operations(bool p_finish_edit);
    void append_item(const String &p_text);
protected:
    void on_item_select_requested(int p_index);
    void on_item_delete_requested(int p_index);
    void on_scroll_value_changed(double p_value);
    void on_finish_requested(int p_index, bool p_commit);

    class Internal;
    std::unique_ptr<Internal> mData;
};

#endif
