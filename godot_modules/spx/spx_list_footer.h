#ifndef SPX_LIST_FOOTER_H
#define SPX_LIST_FOOTER_H

#include "scene/gui/box_container.h"
#include <memory>

class SpxListFooter : public HBoxContainer
{
    GDCLASS(SpxListFooter, HBoxContainer);

protected:
    static void _bind_methods();
    void _notification(int what);
public:
    SpxListFooter();
    ~SpxListFooter();

    void set_editable(bool p_editable);
    void set_length(int p_length);

protected:
    void on_add_pressed();

    class Internal;
    std::unique_ptr<Internal> mData;
};

#endif