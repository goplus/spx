/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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

// Package scratchcompat provides SPX's compatibility helpers for Scratch
// programs, using List and spx.Value. Converters select them per block.
//
// List lookup and spx.Value.Equal retain SPX's numeric tolerance.
// Use Equal for the Scratch equality operator.
package scratchcompat

import (
	"math"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/internal/core/scratch"
)

// Iround rounds a number to the nearest integer, with ties toward positive
// infinity as in Scratch's round operator.
func Iround(v float64) int {
	return int(scratch.Round(v))
}

// LimitPrecision rounds a coordinate when it is strictly within 1e-9 of an
// integer. Apply it to a sprite's own x/y reporters, leaving property queries
// and stored coordinates unchanged. NaN and infinities pass through.
func LimitPrecision(coordinate float64) float64 {
	return scratch.LimitPrecision(coordinate)
}

// Rand implements Scratch's pick-random operator using SPX's script random
// source. Pass the original number, string, boolean, or spx.Value: Scratch
// treats "1" as an integer bound but "1.0" as a continuous bound. Nil is null.
// Equal converted bounds return that value without consuming a random number.
func Rand(from, to any) float64 {
	return scratch.Random(scratch.UnwrapValue(from), scratch.UnwrapValue(to), func() float64 {
		return spx.Rand__1(0, 1)
	})
}

// Div divides a by b, converting a NaN result to zero and preserving infinities.
func Div(a, b float64) float64 {
	return scratch.Div(a, b)
}

// Quotient returns the Scratch division reporter's value before the next
// block coerces it. Comparisons can observe a NaN result as the text "NaN".
func Quotient(a, b float64) float64 {
	if math.IsNaN(a) {
		a = 0
	}
	if math.IsNaN(b) {
		b = 0
	}
	return a / b
}

// FloorMod implements Scratch's remainder adjustment: it adds divisor when
// remainder/divisor is negative, preserving floating-point underflow behavior.
// A zero divisor produces NaN.
func FloorMod(dividend, divisor float64) float64 {
	return scratch.FloorMod(dividend, divisor)
}

// Contains reports whether substr occurs in s, ignoring case.
func Contains(s, substr string) bool {
	return scratch.Contains(s, substr)
}

// CharAt returns the rune at the 1-based index in s, or "" if out of range.
// Like spx.CharAt, it counts Unicode code points, not UTF-16 code units.
func CharAt(s string, idx int) string {
	if idx < 1 {
		return ""
	}
	return scratch.CharAt(s, idx-1)
}

// Compare compares numbers when both operands are numeric, otherwise strings
// ignoring case. It accepts spx.Value and parses numeric strings using Scratch syntax.
// It returns -1, 0, or 1. NaN operands compare as text.
func Compare(a, b any) int {
	return scratch.CompareExact(a, b)
}

// Equal reports whether Compare returns zero. Numeric equality is exact.
func Equal(a, b any) bool {
	return Compare(a, b) == 0
}
