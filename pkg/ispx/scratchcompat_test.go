/*
 * Copyright (c) 2021-2026 The XGo Authors (xgo.dev). All rights reserved.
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

package ispx

import (
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/goplus/ixgo"
	"github.com/goplus/ixgo/xgobuild"
	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/pkg/scratchcompat"
)

// A native Stringer lets the test observe the real generated adapter without
// replacing global registrations or adding production instrumentation.
type scratchDispatchProbe func() string

// Exercise bindings and type identity here; semantic matrices live in internal/core/scratch.
const scratchCompatSource = `import (
	"github.com/goplus/spx/v4"
	compat "github.com/goplus/spx/v4/pkg/scratchcompat"
)

type UserSprite struct { spx.SpriteImpl }
func (*UserSprite) Main() {}
type CustomSprite struct { UserSprite }
func (*CustomSprite) ResolveCostumeIndex(name string) int { return len(name) }
type customBackdrop struct{}
func (*customBackdrop) ResolveBackdropIndex(name string) int { return len(name) }
func stringify(v interface { String() string }) string { return v.String() }

func main() {
	const all int8 = compat.All
	if all != -3 || compat.Invalid != spx.Invalid || compat.Last != spx.Last || compat.Random != spx.Random {
		panic("list constant exports")
	}
	if compat.PenColorParamFromString("COLOR") != spx.PenHue || compat.KeyFromString("space") != spx.KeySpace {
		panic("compatible constants and parsing")
	}
	var sprite spx.Sprite = &UserSprite{}
	for _, resolver := range []compat.CostumeResolver{&spx.SpriteImpl{}, sprite} {
		if compat.ResolveCostumeIndex(resolver, "3") != 2 || compat.ResolveCostumeIndex(resolver, 3) != 2 {
			panic("native and interpreted costume resolvers")
		}
		if compat.ResolveCostumeIndex(resolver, " 2.5 ") != 2 || compat.ResolveCostumeIndex(resolver, "next costume") != 1 {
			panic("dynamic costume selectors")
		}
	}
	var game spx.Game
	var backdrop compat.BackdropResolver = &game
	if compat.ResolveBackdropIndex(backdrop, "3") != 2 {
		panic("native and interpreted backdrop resolvers")
	}
	var customStage compat.BackdropResolver = &customBackdrop{}
	if compat.ResolveBackdropIndex(customStage, "stage") != 5 {
		panic("custom backdrop resolver")
	}
	var custom spx.Sprite = &CustomSprite{}
	var resolver compat.CostumeResolver = custom
	if compat.ResolveCostumeIndex(resolver, "-1") != 2 {
		panic("string selector must call the interpreted override")
	}
	if compat.ResolveCostumeIndex(resolver, -1) != -2 {
		panic("integer selector must call the embedded sprite's numeric resolver")
	}
	defer spx.ResetRandomSeed()
	spx.SetRandomSeed(17)
	want := spx.Rand__1(1, 2)
	spx.SetRandomSeed(17)
	if compat.Rand(spx.NewValue("1.0"), 2) != want {
		panic("wrapped random operand and runtime source")
	}
	if compat.CharAt("中文", 1) != "中" {
		panic("character binding")
	}
	number := spx.NewValue("03.5")
	var legacy spx.List = compat.NewList("APPLE", number)
	var items compat.List = legacy
	var valueNumber interface { Float() float64 } = number
	items.Set(compat.Last, number)
	if stringify(&items) != "APPLE 03.5" || valueNumber.Float() != 3.5 || items.At(1).Raw() != "03.5" {
		panic("alias identity and methods")
	}
	numbers := compat.NewList(1, 2)
	letters := spx.NewList("你", "好")
	if numbers.String() != "1 2" || letters.String() != "你好" {
		panic("list contents separators")
	}
	var copied compat.List
	copied.Init([]any{"init", 7}...)
	if copied.String() != "init 7" {
		panic("variadic list initialization")
	}
	copied.InitFrom(&legacy)
	var restored spx.List
	restored.InitFrom(&copied)
	if copied.At(1).Raw() != "03.5" || restored.String() != "APPLE 03.5" {
		panic("InitFrom pointer arguments across aliases")
	}
	if !compat.Equal(number, 3.5) || compat.Compare(items.At(0), "apple") != 0 {
		panic("wrapped operator arguments")
	}
	if compat.Equal(spx.NewValue("116.00000000000001"), 116) || compat.Compare(116.00000000000001, 116) != 1 {
		panic("exact numeric comparison")
	}
	if !compat.Equal("0x10", 16) || compat.Equal("--1", 1) {
		panic("number coercion")
	}
	numberText := compat.NewList(1e-7, "x")
	if spx.NewValue(1e6).String() != "1000000" || numberText.String() != "1e-7 x" {
		panic("Scratch number text")
	}
	if compat.Iround(-1.5) != -1 {
		panic("negative rounding tie")
	}
	if !compat.Equal(spx.NewValue("İ"), "i\u0307") || !compat.Contains("ΟΣ", "οσ") || compat.Compare("😀", "\ue000") != -1 {
		panic("Unicode operator bindings")
	}
	unicodeItems := compat.NewList("İ", "ΟΣ")
	if !unicodeItems.Contains("i") || unicodeItems.IndexOf("οσ") != 1 {
		panic("Unicode list lookup bindings")
	}
	if !spx.Equal("İ", "i") || !spx.Contains("ΟΣ", "οσ") || spx.Compare("😀", "\ue000") != -1 {
		panic("legacy Unicode operator bindings")
	}
	if !compat.Equal(compat.Quotient(0, 0), "NaN") || compat.Div(0, 0) != 0 || compat.FloorMod(-7, 3) != 2 || compat.LimitPrecision(42 + 5e-10) != 42 {
		panic("numeric operator bindings")
	}
	target := &volumeTarget{}
	compat.SetVolume(target, 42)
	if target.volume != 42 {
		panic("set volume binding")
	}
	compat.ChangeVolume(target, 3)
	if target.delta != 3 {
		panic("change volume binding")
	}
	compat.SetSoundEffect(target, spx.SoundPanEffect, 4)
	if target.kind != spx.SoundPanEffect || target.effect != 4 {
		panic("set sound effect binding")
	}
	compat.ChangeSoundEffect(target, spx.SoundPitchEffect, 5)
	if target.kind != spx.SoundPitchEffect || target.delta != 5 {
		panic("change sound effect binding")
	}
	probe := spx.NewValue("dispatch probe")
	list := compat.NewList(probe)
	if list.String() != "probe" || stringify(&list) != "probe" || probe.String() != "probe" || stringify(probe) != "probe" {
		panic("static and interface method dispatch")
	}
}

type volumeTarget struct {
	volume float64
	delta  float64
	kind   spx.SoundEffectKind
	effect float64
}

func (t *volumeTarget) SetVolume(volume float64) { t.volume = volume }
func (t *volumeTarget) ChangeVolume(delta float64) { t.delta = delta }
func (t *volumeTarget) SetSoundEffect(kind spx.SoundEffectKind, value float64) {
	t.kind, t.effect = kind, value
}
func (t *volumeTarget) ChangeSoundEffect(kind spx.SoundEffectKind, delta float64) {
	t.kind, t.delta = kind, delta
}
`

func (p scratchDispatchProbe) String() string { return p() }

func TestBuildScratchCompatSelectors(t *testing.T) {
	initTestInterpreter(t)
	if err := Build(map[string][]byte{
		"main.spx": []byte(`import "github.com/goplus/spx/v4/pkg/scratchcompat"
selector := "next backdrop"
setBackdrop scratchcompat.ResolveBackdropIndex(this, selector)
`),
		"Actor.spx": []byte(`import "github.com/goplus/spx/v4/pkg/scratchcompat"
selector := "2"
setCostume scratchcompat.ResolveCostumeIndex(this, selector)
costumeNumber := costumeIndex + 1
setCostume scratchcompat.ResolveCostumeIndex(this, costumeNumber)
setBackdrop scratchcompat.ResolveBackdropIndex(this.Game, selector)
`),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestInterpreterScratchCompat(t *testing.T) {
	for _, execution := range []string{"direct", "fallback"} {
		for _, optimization := range []string{"default", "optimized"} {
			t.Run(execution+"/"+optimization, func(t *testing.T) {
				isolateInterpreter(t)
				ctx := ixgo.NewContext(ixgo.SupportMultipleInterp | ixgo.EnableCachedReg | xgobuild.StaticLoad)
				uncalled := make(map[string]struct{})
				probeCalls := 0
				ctx.RegisterExternal("github.com/goplus/spx/v4.NewValue", func(v any) spx.Value {
					if value, ok := v.(string); ok && value == "dispatch probe" {
						v = scratchDispatchProbe(func() string {
							adapters := []string{"method_ptr_List_String", "method_ptr_List_String", "method_Value_String", "method_Value_String"}
							if probeCalls >= len(adapters) {
								t.Error("unexpected method probe call")
								return "probe"
							}
							seen := scratchAdapterOnStack(adapters[probeCalls])
							// Context overrides affect static calls; interface calls still
							// use the registered native adapter in both execution modes.
							wantDirect := execution == "direct" || probeCalls%2 == 1
							if seen != wantDirect {
								t.Errorf("method probe %d: direct adapter = %v, want %v", probeCalls, seen, wantDirect)
							}
							probeCalls++
							return "probe"
						})
					}
					return spx.NewValue(v)
				})
				if execution == "fallback" {
					// Context overrides bypass generated direct-call adapters.
					for name, fn := range map[string]any{
						"github.com/goplus/spx/v4/pkg/scratchcompat.ChangeSoundEffect":       scratchcompat.ChangeSoundEffect,
						"github.com/goplus/spx/v4/pkg/scratchcompat.ChangeVolume":            scratchcompat.ChangeVolume,
						"github.com/goplus/spx/v4/pkg/scratchcompat.CharAt":                  scratchcompat.CharAt,
						"github.com/goplus/spx/v4/pkg/scratchcompat.Compare":                 scratchcompat.Compare,
						"github.com/goplus/spx/v4/pkg/scratchcompat.Contains":                scratchcompat.Contains,
						"github.com/goplus/spx/v4/pkg/scratchcompat.Div":                     scratchcompat.Div,
						"github.com/goplus/spx/v4/pkg/scratchcompat.Equal":                   scratchcompat.Equal,
						"github.com/goplus/spx/v4/pkg/scratchcompat.FloorMod":                scratchcompat.FloorMod,
						"github.com/goplus/spx/v4/pkg/scratchcompat.Iround":                  scratchcompat.Iround,
						"github.com/goplus/spx/v4/pkg/scratchcompat.KeyFromString":           scratchcompat.KeyFromString,
						"github.com/goplus/spx/v4/pkg/scratchcompat.LimitPrecision":          scratchcompat.LimitPrecision,
						"github.com/goplus/spx/v4/pkg/scratchcompat.NewList":                 scratchcompat.NewList,
						"github.com/goplus/spx/v4/pkg/scratchcompat.PenColorParamFromString": scratchcompat.PenColorParamFromString,
						"github.com/goplus/spx/v4/pkg/scratchcompat.Rand":                    scratchcompat.Rand,
						"github.com/goplus/spx/v4/pkg/scratchcompat.ResolveBackdropIndex":    scratchcompat.ResolveBackdropIndex,
						"github.com/goplus/spx/v4/pkg/scratchcompat.ResolveCostumeIndex":     scratchcompat.ResolveCostumeIndex,
						"github.com/goplus/spx/v4/pkg/scratchcompat.SetSoundEffect":          scratchcompat.SetSoundEffect,
						"github.com/goplus/spx/v4/pkg/scratchcompat.SetVolume":               scratchcompat.SetVolume,
						"(*github.com/goplus/spx/v4/internal/core/scratch.List).Contains":    (*scratchcompat.List).Contains,
						"(*github.com/goplus/spx/v4/internal/core/scratch.List).IndexOf":     (*scratchcompat.List).IndexOf,
						"(*github.com/goplus/spx/v4/internal/core/scratch.List).Init":        (*scratchcompat.List).Init,
						"(*github.com/goplus/spx/v4/internal/core/scratch.List).InitFrom":    (*scratchcompat.List).InitFrom,
						"(*github.com/goplus/spx/v4/internal/core/scratch.List).String":      (*scratchcompat.List).String,
						"(github.com/goplus/spx/v4/internal/core/scratch.Value).String":      spx.Value.String,
					} {
						uncalled[name] = struct{}{}
						native := reflect.ValueOf(fn)
						wrapped := reflect.MakeFunc(native.Type(), func(args []reflect.Value) []reflect.Value {
							delete(uncalled, name)
							if native.Type().IsVariadic() {
								return native.CallSlice(args)
							}
							return native.Call(args)
						})
						ctx.RegisterExternal(name, wrapped.Interface())
					}
				}
				var options []InitOption
				if optimization == "optimized" {
					options = append(options, WithSSAOptimization())
				}
				if err := Init(ctx, options...); err != nil {
					t.Fatal(err)
				}
				if err := Build(map[string][]byte{"main.xgo": []byte(scratchCompatSource)}); err != nil {
					t.Fatal(err)
				}
				if code, err := Run(); code != 0 || err != nil {
					t.Fatalf("Run() = %d, %v", code, err)
				}
				if probeCalls != 4 {
					t.Errorf("method probe calls = %d, want 4", probeCalls)
				}
				for name := range uncalled {
					t.Errorf("%s fallback was not called", name)
				}
			})
		}
	}
}

func TestInterpretedScratchListIndices(t *testing.T) {
	const source = `package main
import (
"github.com/goplus/spx/v4"
"github.com/goplus/spx/v4/pkg/scratchcompat"
)
func Run() string {
 list := scratchcompat.NewList("a", "b")
 index := spx.NewValue(-2)
 list.Delete(scratchcompat.ListIndex(index))
 list.Insert(scratchcompat.ListIndex(-2), "x")
 list.Insert(scratchcompat.ListIndex(999), "x")
 list.Set(scratchcompat.ListIndex("last"), "c")
 return list.String()
}`
	ctx := ixgo.NewContext(ixgo.EnableCachedReg | ixgo.SupportMultipleInterp)
	interp, err := ctx.LoadInterp("main.go", source)
	if err != nil {
		t.Fatal(err)
	}
	defer interp.UnsafeRelease()
	got, err := interp.RunFunc("Run")
	if err != nil || got != "ac" {
		t.Fatalf("interpreted list operations = %v, %v", got, err)
	}
}

func scratchAdapterOnStack(adapter string) bool {
	var pcs [32]uintptr
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs[:])])
	for {
		frame, more := frames.Next()
		if strings.HasSuffix(frame.Function, "/internal/core/scratch."+adapter) {
			return true
		}
		if !more {
			return false
		}
	}
}
