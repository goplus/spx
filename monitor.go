/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package spx

import (
	"math"
	"reflect"
	"strings"
	"syscall"

	"github.com/goplus/spbase/mathf"
	spxlog "github.com/goplus/spx/v4/internal/base/log"
	"github.com/goplus/spx/v4/internal/base/numeric"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/core/scratch"
	"github.com/goplus/spx/v4/internal/engine/ui"
)

// Constants.
const (
	// Style selects the appearance of default and large monitors.
	// Slider and list monitors always use the Scratch appearance.
	monitorStyleCompatible = "scratch"

	getVarPrefix           = "getVar:"
	monitorUpdateIntervalS = 0.2
)

// Property.
type PropertyName = string

// Monitor.
type Monitor struct {
	name        WidgetName
	size        float64
	target      string
	val         string
	eval        func() ui.MonitorValue
	updateInput func() bool
	listInput   *listMonitorInput
	pos         mathf.Vec2
	visible     bool
	panel       monitorPanel
	isDirty     bool
	updateTimer float64
	evaluating  bool
	refresh     uint64
}

// monitorPanel separates widget lifecycle from the engine-backed view.
type monitorPanel interface {
	Render(ui.MonitorValue)
	SetVisible(bool)
	UpdateScale(float64)
	UpdatePos(mathf.Vec2)
}

type preparedMonitor struct {
	config coreproject.MonitorShape
	style  ui.MonitorStyle
}

// monitorBinding resolves reads and optional writes in the same variable scope.
type monitorBinding struct {
	read  func() ui.MonitorValue
	write func(float64) bool
	list  func() *scratch.List
}

func (p *Game) GetTargetProperty(target string, name PropertyName) Value {
	if name == "" {
		return Value{}
	}

	resolvedTarget, from := resolvePropertyTarget(p.propertyRootValue(), target)
	if from < 0 {
		return Value{}
	}

	eval := coreproject.ResolveMemberValueEval(resolvedTarget, name, from)
	if eval == nil {
		return Value{}
	}
	return scratch.WrapValue(eval())
}

func (p *Game) HideVar(name PropertyName) {
	p.setStageMonitor("", name, false)
}

func (p *Game) ShowVar(name PropertyName) {
	p.setStageMonitor("", name, true)
}

func (p *Game) propertyRootValue() reflect.Value {
	if p.gamer != nil {
		return reflect.ValueOf(p.gamer).Elem()
	}
	return reflect.ValueOf(p).Elem()
}

func (p *Game) setStageMonitor(target string, val PropertyName, visible bool) bool {
	val = strings.TrimPrefix(val, getVarPrefix)
	for _, item := range p.scene.items {
		if sp, ok := item.(*Monitor); ok && sp.target == target && strings.TrimPrefix(sp.val, getVarPrefix) == val {
			sp.setVisible(visible)
			return true
		}
	}
	return false
}

// Widget Methods.
func (p *Monitor) GetName() WidgetName {
	return p.name
}

func (p *Monitor) Visible() bool {
	return p.visible
}

func (p *Monitor) Show() {
	p.setVisible(true)
}

func (p *Monitor) Hide() {
	p.setVisible(false)
}

func (p *Monitor) Xpos() float64 {
	return p.pos.X
}

func (p *Monitor) Ypos() float64 {
	return p.pos.Y
}

func (p *Monitor) SetXpos(x float64) {
	p.setXYpos(x, p.pos.Y)
}

func (p *Monitor) SetYpos(y float64) {
	p.setXYpos(p.pos.X, y)
}

func (p *Monitor) SetXYpos(x float64, y float64) {
	p.setXYpos(x, y)
}

func (p *Monitor) ChangeXpos(dX float64) {
	p.setXYpos(p.pos.X+dX, p.pos.Y)
}

func (p *Monitor) ChangeYpos(dY float64) {
	p.setXYpos(p.pos.X, p.pos.Y+dY)
}

func (p *Monitor) ChangeXYpos(dX float64, dY float64) {
	p.setXYpos(p.pos.X+dX, p.pos.Y+dY)
}

func (p *Monitor) Size() float64 {
	return p.size
}

func (p *Monitor) SetSize(size float64) {
	p.size = size
	p.isDirty = true
}

func (p *Monitor) ChangeSize(dSize float64) {
	p.size += dSize
	p.isDirty = true
}

func (p *Monitor) onUpdate(delta float64) {
	if p.visible && p.updateInput != nil && p.updateInput() {
		p.isDirty = true
	}
	p.updateTimer += delta
	due := p.updateTimer >= monitorUpdateIntervalS
	if !p.isDirty && !due {
		return
	}

	if due {
		p.updateTimer = 0
	}
	p.refresh++
	refresh := p.refresh

	// Snapshot visibility so synchronous getter changes apply on the next refresh.
	visible := p.visible
	hasValue := visible && !p.evaluating
	var value ui.MonitorValue
	if hasValue {
		value = p.evaluate()
	}
	if refresh != p.refresh {
		// A later refresh already applied the UI state while the getter waited.
		// Publish only its value, preserving visibility and pending layout edits.
		if p.visible {
			p.render(value)
		}
		return
	}
	if visible {
		p.panel.UpdateScale(p.size)
		p.panel.UpdatePos(p.pos)
		if hasValue {
			p.render(value)
		}
	}
	p.panel.SetVisible(visible)
	if !visible && p.listInput != nil {
		p.listInput.finish()
	}
	p.isDirty = false
}

func (p *Monitor) render(value ui.MonitorValue) {
	if p.listInput == nil || !value.ResetList {
		p.panel.Render(value)
		return
	}
	// Keep the engine reset and UI cache update together even if the caller
	// is canceled. Retrying a completed reset would discard newer edits.
	scheduler.CleanupMainThread(func() { p.panel.Render(value) })
	p.listInput.ready = true
}

// Only evaluation is exclusive; waiting getters do not block lightweight UI.
func (p *Monitor) evaluate() ui.MonitorValue {
	p.evaluating = true
	completed := false
	defer func() {
		p.evaluating = false
		if !completed {
			p.isDirty = true // Retry canceled getters even after a UI refresh.
		}
	}()
	value := p.eval()
	completed = true
	return value
}

// Visibility Control.
func (p *Monitor) setVisible(visible bool) {
	if visible == p.visible {
		return
	}

	p.visible = visible
	p.isDirty = true
}

func (p *Monitor) setXYpos(x float64, y float64) {
	p.pos = mathf.NewVec2(x, y)
	p.isDirty = true
}

// Construction.
func newMonitor(g reflect.Value, prepared preparedMonitor) (*Monitor, error) {
	v := prepared.config
	appearance := prepared.style.Appearance
	binding, err := bindMonitor(g, v.Target, v.Val, appearance)
	if err != nil {
		return nil, err
	}

	panel := ui.NewUiMonitor(prepared.style)
	monitor := &Monitor{
		target: v.Target, val: v.Val, eval: binding.read, name: v.Name, size: v.Size,
		visible: v.Visible, pos: mathf.NewVec2(v.X, v.Y), panel: panel,
		isDirty: true, // Initial dirty state to ensure first render.
	}
	if binding.list != nil {
		input := &listMonitorInput{source: binding.list, panel: panel}
		monitor.listInput = input
		monitor.eval = input.evaluate
		monitor.updateInput = func() bool { return input.consume(false) }
	}
	if binding.write != nil {
		monitor.updateInput = func() bool {
			value, changed := panel.ReadSliderChange()
			return changed && binding.write(value)
		}
	}

	return monitor, nil
}

func prepareMonitor(shape coreproject.StageShape) (preparedMonitor, error) {
	config, err := coreproject.ParseMonitorShape(shape)
	if err != nil {
		return preparedMonitor{}, err
	}
	appearance := monitorAppearance(config)
	color, explicit := parseMonitorColor(shape, appearance)
	return preparedMonitor{config: config, style: ui.MonitorStyle{
		Appearance: appearance, Label: config.Label, FontPreferences: config.FontPreferences, Color: color,
		UseSceneColor: !explicit && (appearance == ui.MonitorAppearanceDefault || appearance == ui.MonitorAppearanceDefaultLarge),
		Dimensions:    parseListMonitorDimensions(shape), Slider: parseMonitorSlider(shape),
	}}, nil
}

func monitorAppearance(v coreproject.MonitorShape) ui.MonitorAppearance {
	if v.Mode == coreproject.MonitorModeSlider {
		return ui.MonitorAppearanceSlider
	}
	if v.Mode == coreproject.MonitorModeList {
		return ui.MonitorAppearanceList
	}
	mode := int(v.Mode)
	if v.Style == monitorStyleCompatible {
		if mode == coreproject.MonitorModeLarge {
			return ui.MonitorAppearanceCompatibleLarge
		}
		return ui.MonitorAppearanceCompatible
	}
	if mode == coreproject.MonitorModeDefault {
		return ui.MonitorAppearanceDefault
	}
	return ui.MonitorAppearanceDefaultLarge
}

func parseMonitorColor(v coreproject.StageShape, appearance ui.MonitorAppearance) (mathf.Color, bool) {
	if color, err := mathf.NewColorAny(coreproject.ShapeValue(v, "color")); err == nil {
		return color, true
	}
	switch {
	case appearance == ui.MonitorAppearanceList:
		return mathf.NewColorRGBAi(0xff, 0x66, 0x1a, 0xff), false
	case appearance.IsCompatible():
		return mathf.NewColorRGBAi(0xff, 0x8c, 0x1a, 0xff), false
	default:
		return mathf.NewColorRGBAi(0x28, 0x9c, 0xfc, 0xff), false
	}
}

func parseListMonitorDimensions(v coreproject.StageShape) mathf.Vec2 {
	dimension := func(key string, fallback, minimum float64) float64 {
		value, ok := numeric.ParseFloat64(v[key])
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
			return fallback
		}
		return math.Max(value, minimum)
	}
	return mathf.NewVec2(dimension("width", 100, 100), dimension("height", 200, 60))
}

func parseMonitorSlider(v coreproject.StageShape) ui.MonitorSlider {
	min, _ := numeric.ParseFloat64(v["sliderMin"])
	max, ok := numeric.ParseFloat64(v["sliderMax"])
	if !ok {
		max = 100
	}
	discrete, ok := v["isDiscrete"].(bool)
	return ui.NewMonitorSlider(min, max, !ok || discrete)
}

func bindMonitor(g reflect.Value, targetName, val string, appearance ui.MonitorAppearance) (monitorBinding, error) {
	target, from := resolvePropertyTarget(g, targetName)
	if from < 0 {
		return monitorBinding{}, syscall.ENOENT
	}
	if targetName != "" {
		// Monitor bindings retain the generated sprite field scope for all targets.
		from = spritePropertyFieldsStart
	}

	binding := monitorBinding{read: buildMonitorEval(target, from, val, appearance)}
	if binding.read == nil {
		return monitorBinding{}, syscall.ENOENT
	}
	if appearance == ui.MonitorAppearanceList {
		field := coreproject.ResolveWritableField(target, strings.TrimPrefix(val, getVarPrefix), from)
		if field.IsValid() {
			switch field.Type() {
			case reflect.TypeFor[scratch.List]():
				binding.list = func() *scratch.List { return field.Addr().Interface().(*scratch.List) }
			case reflect.TypeFor[*scratch.List]():
				binding.list = func() *scratch.List { return field.Interface().(*scratch.List) }
			}
		}
	}
	if appearance == ui.MonitorAppearanceSlider {
		binding.write = coreproject.ResolveMemberNumberSetter(target, strings.TrimPrefix(val, getVarPrefix), from)
		if binding.write == nil {
			return monitorBinding{}, syscall.EINVAL
		}
	}
	return binding, nil
}

func buildMonitorEval(target reflect.Value, from int, val string, appearance ui.MonitorAppearance) func() ui.MonitorValue {
	name := strings.TrimPrefix(val, getVarPrefix)
	if appearance == ui.MonitorAppearanceList {
		if name == "" {
			return nil
		}
		if eval := coreproject.ResolveMemberValueEval(target, name, from); eval != nil {
			return func() ui.MonitorValue { return ui.MonitorValue{Items: listMonitorItems(eval())} }
		}
		return nil
	}
	if val == getVarPrefix {
		spxlog.Error("Bind monitor error: name is empty")
		return nil
	}
	if eval := coreproject.ResolveMemberTextEval(target, name, from); eval != nil {
		return func() ui.MonitorValue {
			text, raw := eval()
			return ui.MonitorValue{Text: text, Raw: raw}
		}
	}
	spxlog.Error("Bind monitor error: cannot find property or method (getter): %s", name)
	return nil
}

// listMonitorItems snapshots the current contents without retaining the source
// slice or list. Replacing or growing a list is reflected on the next refresh.
func listMonitorItems(value any) []string {
	switch list := value.(type) {
	case scratch.List:
		return scratch.ListItems(list)
	case *scratch.List:
		if list == nil {
			return nil
		}
		return scratch.ListItems(*list)
	}
	list := reflect.ValueOf(value)
	for list.IsValid() && (list.Kind() == reflect.Pointer || list.Kind() == reflect.Interface) {
		list = list.Elem()
	}
	if !list.IsValid() || (list.Kind() != reflect.Slice && list.Kind() != reflect.Array) {
		return nil
	}
	items := make([]string, list.Len())
	for i := range items {
		items[i] = scratch.ToString(list.Index(i).Interface())
	}
	return items
}

func resolvePropertyTarget(root reflect.Value, target string) (reflect.Value, int) {
	if target == "" {
		return root, 1 // spx.Game
	}

	val := coreproject.FindFieldPtr(root, target, 0)
	if val == nil {
		return reflect.Value{}, -1
	}

	v := reflect.ValueOf(val).Elem()
	if _, ok := val.(Sprite); ok {
		return v, spritePropertyFieldsStart
	}
	return v, 0 // normal target field
}
