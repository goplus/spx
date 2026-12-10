/**************************************************************************/
/*  spx_cloud_background.h                                                */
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

#ifndef SPX_CLOUD_BACKGROUND_H
#define SPX_CLOUD_BACKGROUND_H

#include "core/templates/vector.h"
#include "scene/gui/margin_container.h"

#include "spx_bubble_style.h"

class SpxCloudBackground : public MarginContainer {
	GDCLASS(SpxCloudBackground, MarginContainer);

	Vector<Point2> contour;
	Color fill_color = spx_bubble_style::default_fill_color();
	Color outline_color = spx_bubble_style::default_outline_color();
	real_t outline_width_pixels = spx_bubble_style::DEFAULT_OUTLINE_WIDTH;
	int horizontal_edge_tile_count = 0;
	int vertical_edge_tile_count = 0;

	void append_scaled_template(const Size2 &p_size);
	void rebuild_contour();

protected:
	static void _bind_methods();
	void _notification(int p_what);

public:
	SpxCloudBackground();
	~SpxCloudBackground();

	void set_fill_color(const Color &p_color);
	Color get_fill_color() const;
	void set_outline_color(const Color &p_color);
	Color get_outline_color() const;
	void set_outline_width(real_t p_width);
	real_t get_outline_width() const;

	int get_horizontal_edge_tile_count() const;
	int get_vertical_edge_tile_count() const;
	const Vector<Point2> &get_contour() const;
};

#endif // SPX_CLOUD_BACKGROUND_H
