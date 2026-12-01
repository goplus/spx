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

package scratch

import "math"

// ListIndex converts a Scratch one-based list index to a List position.
// Only the strings "all", "last", "random", and "any" select special positions;
// numeric indices are floored and invalid indices return ListInvalid. List methods
// validate the upper bound and whether the selected position is supported.
func ListIndex(value any) int {
	value = UnwrapValue(value)
	var n float64
	if s, ok := value.(string); ok {
		switch s {
		case "all":
			return ListAll
		case "last":
			return ListLast
		case "random", "any":
			return ListRandom
		}
		n, _ = parseNumber(s)
	} else {
		n, _ = toFloat64(value)
	}
	// Check before conversion so negative numbers and float-to-int overflow can
	// never become one of the negative special-position constants.
	if math.IsNaN(n) || n < 1 || n >= float64(math.MaxInt) {
		return ListInvalid
	}
	// Positive float-to-int conversion floors the index.
	return int(n) - 1
}
