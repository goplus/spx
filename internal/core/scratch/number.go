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
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
)

// parseNumber parses nonblank JavaScript numeric strings. Blank and invalid
// text return (0, false), so arithmetic callers can still use the zero value.
func parseNumber(value string) (float64, bool) {
	value = trimNumberSpace(value)
	switch value {
	case "":
		return 0, false
	case "Infinity", "+Infinity":
		return math.Inf(1), true
	case "-Infinity":
		return math.Inf(-1), true
	}
	if len(value) > 2 && value[0] == '0' {
		base := 0
		switch value[1] {
		case 'x', 'X':
			base = 16
		case 'b', 'B':
			base = 2
		case 'o', 'O':
			base = 8
		}
		if base != 0 {
			if value[2] == '+' || value[2] == '-' {
				return 0, false
			}
			integer, ok := new(big.Int).SetString(value[2:], base)
			if !ok {
				return 0, false
			}
			number, _ := integer.Float64()
			return number, true
		}
	}
	// ParseFloat supplies decimal rounding, but also accepts Go-only syntax.
	// Restrict its alphabet to JS decimal syntax before checking the grammar.
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.' || c == 'e' || c == 'E') {
			return 0, false
		}
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		return 0, false
	}
	return number, true
}

func trimNumberSpace(value string) string {
	return strings.TrimFunc(value, func(r rune) bool {
		return unicode.Is(unicode.Zs, r) || r >= '\t' && r <= '\r' ||
			r == '\u2028' || r == '\u2029' || r == '\ufeff'
	})
}
