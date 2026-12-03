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

package scratch

import (
	"math"
	"strconv"

	"github.com/goplus/spx/v4/internal/base/numeric"
)

// WrapCostumeNumber converts a 1-based costume number to a zero-based index.
// With no costumes, it returns the unwrapped index.
func WrapCostumeNumber(number, count int) int {
	if count > 0 {
		// Reduce before subtracting one to avoid overflow for math.MinInt.
		number %= count
		if number <= 0 {
			number += count
		}
	}
	return number - 1
}

// ParseCostumeIndex resolves an action or numeric string after exact name lookup.
func ParseCostumeIndex(selector string, current, count int) int {
	switch selector {
	case "next costume":
		return WrapCostumeNumber(current+2, count)
	case "previous costume":
		return WrapCostumeNumber(current, count)
	}

	// Keep the full precision of native integer selectors.
	if n, err := strconv.Atoi(selector); err == nil {
		return WrapCostumeNumber(n, count)
	}
	if trimNumberSpace(selector) == "" {
		return -1
	}
	n, ok := parseNumber(selector)
	if !ok {
		return -1
	}
	if math.IsInf(n, 0) {
		return 0
	}
	index := Round(n - 1)
	if count > 0 {
		width := float64(count)
		// Scratch's wrapClamp rounds the product before subtracting it.
		// The explicit conversion prevents a fused multiply-subtract.
		index -= float64(math.Floor(index/width) * width)
	}
	if i, ok := numeric.Int(index); ok {
		return i
	}
	return -1
}
