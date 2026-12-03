/**************************************************************************/
/*  spx_say_bubble.h                                                      */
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

#ifndef SPX_SAY_BUBBLE_H
#define SPX_SAY_BUBBLE_H

#include "scene/gui/control.h"

#include <cstdint>
#include <memory>

enum class SpxSayBubbleType {
	LeftSay,
	RightSay,
	LeftThink,
	RightThink,
};

class SpxSayBubble : public Control {
	GDCLASS(SpxSayBubble, Control);

public:
	/*
	 * @brief 构造气泡控件并初始化内部状态
	 */
	SpxSayBubble();

	/*
	 * @brief 销毁气泡控件及其内部状态
	 */
	~SpxSayBubble();

	/*
	 * @brief 设置气泡类型和文本内容，并请求重新布局
	 * @param type 需要显示的气泡类型
	 * @param text 需要显示的文本内容
	 * @param speech_sequence 当前 Say/Think 调用在游戏中的全局顺序
	 */
	void set_label_text(SpxSayBubbleType type, const String &text, int64_t speech_sequence);

	/*
	 * @brief Return the sequence of the latest Say/Think call represented by this bubble
	 */
	int64_t get_speech_sequence() const;

	/*
	 * @brief 设置是否根据 Viewport 可见区域约束气泡文本
	 * @param p_enabled true 表示启用 Viewport 边界约束，false 表示停止后续自动调整
	 */
	void set_fit_text_to_viewport(bool p_enabled);

	/*
	 * @brief 获取是否启用了 Viewport 边界约束
	 * @return true 表示启用，false 表示禁用
	 */
	bool is_fit_text_to_viewport() const;

	/*
	 * @brief 设置高度不足时是否允许增大文本宽度以优先完整显示内容
	 * @param p_enabled true 表示允许自动扩宽，false 表示保持理想宽度并在必要时省略
	 */
	void set_auto_expand_to_fit(bool p_enabled);

	/*
	 * @brief 获取高度不足时是否允许自动扩宽文本区域
	 * @return true 表示允许自动扩宽，false 表示禁用
	 */
	bool is_auto_expand_to_fit() const;

	/*
	 * @brief 设置自动扩宽允许使用的最大文本宽度
	 * @param p_width 最大宽度；0 表示不额外限制，只受 Viewport 可用空间约束
	 */
	void set_max_auto_expand_width(real_t p_width);

	/*
	 * @brief 获取自动扩宽允许使用的最大文本宽度
	 * @return 最大宽度；0 表示只受 Viewport 可用空间约束
	 */
	real_t get_max_auto_expand_width() const;

	/*
	 * @brief 设置 Label 文本区域优先采用的理想宽度
	 * @param p_width 理想文本宽度，单位为 Label 本地坐标；默认 CanvasLayer 下等同于 Viewport 逻辑像素
	 */
	void set_ideal_text_width(real_t p_width);

	/*
	 * @brief 获取 Label 文本区域优先采用的理想宽度
	 * @return 理想文本宽度，单位为 Label 本地坐标；默认 CanvasLayer 下等同于 Viewport 逻辑像素
	 */
	real_t get_ideal_text_width() const;

private:
	/*
	 * @brief 将 Godot 节点通知转发给内部实现
	 * @param p_what Godot 发送的通知类型
	 */
	void _notification(int p_what);

	/*
	 * @brief 供 Godot 信号回调转发普通布局请求
	 */
	void queue_layout_callback();

	/*
	 * @brief 供 Godot 信号回调转发首选布局请求
	 */
	void queue_preferred_layout_refit_callback();

	/*
	 * @brief 供下一帧回调转发实际布局处理
	 */
	void perform_layout_callback();

protected:
	/*
	 * @brief 向 Godot ClassDB 注册 SpxSayBubble 的方法和属性
	 */
	static void _bind_methods();

	class Internal;
	std::unique_ptr<Internal> data;
};

#endif // SPX_SAY_BUBBLE_H
