#ifndef SPX_ASK_BUTTON_H
#define SPX_ASK_BUTTON_H

#include "scene/gui/button.h"

class SpxAskButton : public Button {
	GDCLASS(SpxAskButton, Button);

	void _on_text_submitted(const String &p_text);

protected:
	void _notification(int p_what);
};

#endif // SPX_ASK_BUTTON_H
