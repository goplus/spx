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
/* "Software"), to deal in the Software without restriction, including   */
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

class SpxCloudBackground : public MarginContainer {
	GDCLASS(SpxCloudBackground, MarginContainer);

	Vector<Point2> contour;
	Color fill_color = Color(1.0, 1.0, 1.0, 1.0);
	Color outline_color = Color(0.32, 0.34, 0.35, 1.0);
	real_t outline_width_pixels = 1.0;
	real_t corner_radius_pixels = 24.0;
	real_t bump_height_pixels = 7.0;
	real_t bump_spacing_pixels = 46.0;
	real_t hand_drawn_strength = 0.16;
	int lobe_count = 0;

	/*
	 * @brief 根据当前控件尺寸重新生成闭合的手绘云朵轮廓
	 */
	void rebuild_contour();

	/*
	 * @brief 根据目标间距和滞回范围更新轮廓凸起数量
	 * @param p_perimeter 基础圆角矩形的周长
	 */
	void update_lobe_count(real_t p_perimeter);

protected:
	/*
	 * @brief 向 Godot ClassDB 注册云朵背景的可配置属性
	 */
	static void _bind_methods();

	/*
	 * @brief 响应尺寸变化和绘制通知
	 * @param p_what Godot 发送的通知类型
	 */
	void _notification(int p_what);

public:
	/*
	 * @brief 创建程序化矢量云朵背景
	 */
	SpxCloudBackground();

	/*
	 * @brief 销毁程序化矢量云朵背景
	 */
	~SpxCloudBackground();

	void set_fill_color(const Color &p_color);
	Color get_fill_color() const;
	void set_outline_color(const Color &p_color);
	Color get_outline_color() const;
	void set_outline_width(real_t p_width);
	real_t get_outline_width() const;
	void set_corner_radius(real_t p_radius);
	real_t get_corner_radius() const;
	void set_bump_height(real_t p_height);
	real_t get_bump_height() const;
	void set_bump_spacing(real_t p_spacing);
	real_t get_bump_spacing() const;
	void set_hand_drawn_strength(real_t p_strength);
	real_t get_hand_drawn_strength() const;
};

#endif // SPX_CLOUD_BACKGROUND_H
