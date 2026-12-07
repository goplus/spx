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

// Package scratch implements the shared compatibility rules used by SPX.
package scratch

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/goplus/spx/v4/internal/base/numeric"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

const maxEqualityULPs = 2

// Round rounds to the nearest integer with ties toward positive infinity,
// matching JavaScript's Math.round.
func Round(v float64) float64 {
	integer, fraction := math.Modf(v)
	switch {
	case fraction >= 0.5:
		return integer + 1
	case fraction < -0.5:
		return integer - 1
	default:
		return integer
	}
}

// LimitPrecision rounds a coordinate when it is strictly within 1e-9 of an
// integer. NaN and infinities pass through.
func LimitPrecision(coordinate float64) float64 {
	rounded := math.Round(coordinate)
	if math.Abs(coordinate-rounded) < 1e-9 {
		return rounded
	}
	return coordinate
}

// Div divides a by b, converting a NaN result to zero and preserving infinities.
func Div(a, b float64) float64 {
	result := a / b
	if math.IsNaN(result) {
		return 0
	}
	return result
}

// FloorMod implements Scratch's remainder adjustment: it adds divisor when
// remainder/divisor is negative, preserving floating-point underflow behavior.
// A zero divisor produces NaN. This follows Scratch's mod operator:
// https://github.com/scratchfoundation/scratch-vm/blob/3070e30241c391254d94f3a98129f9e96b902631/src/blocks/scratch3_operators.js#L118-L125
func FloorMod(dividend, divisor float64) float64 {
	result := math.Mod(dividend, divisor)
	if result/divisor < 0 {
		result += divisor
	}
	return result
}

// Contains reports whether substr occurs in s, ignoring case.
func Contains(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}

// CharAt returns the rune at the 0-based index in s, or "" if out of range.
func CharAt(s string, idx int) string {
	if idx < 0 {
		return ""
	}
	for _, r := range s {
		if idx == 0 {
			return string(r)
		}
		idx--
	}
	return ""
}

// Compare compares numbers when both operands are numeric, otherwise strings
// ignoring case. It returns -1, 0, or 1 without Equal's numeric tolerance.
// Value operands are unwrapped once.
func Compare(v1, v2 any) int {
	return compare(v1, v2, false)
}

// CompareExact implements Scratch comparison, with NaN operands compared as text.
func CompareExact(v1, v2 any) int {
	return compare(v1, v2, true)
}

// Equal compares like Compare, allowing up to two ULPs of numeric rounding error.
// Numeric comparisons involving NaN return false.
// Value operands are unwrapped once.
func Equal(v1, v2 any) bool {
	v1, v2 = UnwrapValue(v1), UnwrapValue(v2)
	if n1, n2, ok := comparisonNumbers(v1, v2); ok {
		return nearlyEqual(n1, n2)
	}
	return compareText(v1, v2, false) == 0
}

func compare(v1, v2 any, exact bool) int {
	v1, v2 = UnwrapValue(v1), UnwrapValue(v2)
	if n1, n2, ok := comparisonNumbers(v1, v2); ok {
		switch {
		case n1 < n2:
			return -1
		case n1 > n2:
			return 1
		case n1 == n2 || !exact:
			// Legacy Compare also returns zero for unordered numbers (NaN).
			return 0
		}
	}

	return compareText(v1, v2, exact)
}

func compareText(v1, v2 any, exact bool) int {
	var a, b string
	if exact {
		lower := cases.Lower(language.Und)
		a, b = lower.String(comparisonText(v1)), lower.String(comparisonText(v2))
	} else {
		a, b = strings.ToLower(ToString(v1)), strings.ToLower(ToString(v2))
	}
	// JavaScript orders strings by UTF-16 code units, including surrogate pairs.
	return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
}

// comparisonText formats numbers as JavaScript String(number) does when
// Cast.compare falls back to text. JSON uses the same finite number format.
func comparisonText(value any) string {
	n, ok := numeric.Float64(value)
	switch {
	case !ok:
		return ToString(value)
	case n == 0:
		return "0"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case math.IsNaN(n):
		return "NaN"
	}
	b, _ := json.Marshal(n)
	return string(b)
}

func nearlyEqual(a, b float64) bool {
	if a == b {
		return true
	}
	if math.IsNaN(a) || math.IsNaN(b) || math.IsInf(a, 0) || math.IsInf(b, 0) {
		return false
	}
	for range maxEqualityULPs {
		a = math.Nextafter(a, b)
		if a == b {
			return true
		}
	}
	return false
}

func comparisonNumbers(v1, v2 any) (float64, float64, bool) {
	// Nil compares as empty text, although arithmetic converts it to zero.
	if v1 == nil || v2 == nil {
		return 0, 0, false
	}
	n1, ok := comparisonNumber(v1)
	if !ok {
		return 0, 0, false
	}
	n2, ok := comparisonNumber(v2)
	return n1, n2, ok
}

func comparisonNumber(value any) (float64, bool) {
	if text, ok := value.(string); ok {
		return parseNumber(text)
	}
	return toFloat64(value)
}
