#ifndef SPX_LIST_MONITOR_V2_H
#define SPX_LIST_MONITOR_V2_H

#include "scene/gui/panel_container.h"
#include <memory>

class SpxListMonitor : public PanelContainer
{
    GDCLASS(SpxListMonitor, PanelContainer);

protected:
    static void _bind_methods();

public:
    SpxListMonitor();
    ~SpxListMonitor();

    void set_items(
        const String &p_label,
        const PackedStringArray &p_items,
        const Color &p_color);
    void set_list_state(const String &p_label, const PackedStringArray &p_items, const Color &p_color, bool p_editable);
    Array pending_operations(bool p_finish_edit);
    void on_length_changed(int p_length);
    void on_add_requested();
protected:
    class Internal;
    std::unique_ptr<Internal> mData;
};

#endif
