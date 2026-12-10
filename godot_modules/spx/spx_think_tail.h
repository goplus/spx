/**************************************************************************/
/*  spx_think_tail.h                                                      */
/**************************************************************************/
/*                         This file is part of:                          */
/*                             GODOT ENGINE                               */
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

#ifndef SPX_THINK_TAIL_H
#define SPX_THINK_TAIL_H

#include "scene/gui/control.h"

#include "spx_bubble_style.h"

class SpxThinkTail : public Control {
	GDCLASS(SpxThinkTail, Control);

	static constexpr real_t TAIL_WIDTH = 67.0;
	static constexpr real_t TAIL_HEIGHT = 43.0;
	static constexpr real_t BODY_ELLIPSE_RADIUS_X = 15.0;
	static constexpr real_t BODY_ELLIPSE_RADIUS_Y = 11.0;
	static constexpr real_t SPRITE_ELLIPSE_RADIUS_X = 11.0;
	static constexpr real_t SPRITE_ELLIPSE_RADIUS_Y = 8.0;
	static constexpr int ELLIPSE_SEGMENTS = 32;

	Color fill_color = spx_bubble_style::default_fill_color();
	Color outline_color = spx_bubble_style::default_outline_color();
	real_t outline_width_pixels = spx_bubble_style::DEFAULT_OUTLINE_WIDTH;
	bool mirrored = false;

	Vector2 mirror_center(const Vector2 &p_center) const;
	void draw_tail_ellipse(const Vector2 &p_center, const Vector2 &p_radii);

protected:
	static void _bind_methods();
	void _notification(int p_what);

public:
	SpxThinkTail();
	~SpxThinkTail();

	Size2 get_minimum_size() const override;

	void set_fill_color(const Color &p_color);
	Color get_fill_color() const;
	void set_outline_color(const Color &p_color);
	Color get_outline_color() const;
	void set_outline_width(real_t p_width);
	real_t get_outline_width() const;
	void set_mirrored(bool p_mirrored);
	bool is_mirrored() const;

	Vector2 get_body_ellipse_center() const;
	Vector2 get_sprite_ellipse_center() const;
	Vector2 get_body_ellipse_radii() const;
	Vector2 get_sprite_ellipse_radii() const;
};

#endif // SPX_THINK_TAIL_H
