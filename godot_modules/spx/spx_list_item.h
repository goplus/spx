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
