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

package scratchcompat_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/pkg/scratchcompat"
)

func TestListIndexSeparatesNumbersFromSpecialPositions(t *testing.T) {
	for _, value := range []any{-1, -2, -3, -4, 0, 0.9, "-2", "--1", "1_0", "0x1p0", "+0x1", "1e", "\u00852\u0085", "ALL", " last ", "", nil, false, math.NaN(), math.Inf(1), math.Inf(-1), 1e30} {
		t.Run(fmt.Sprint(value), func(t *testing.T) {
			index := scratchcompat.ListIndex(value)
			if index != scratchcompat.Invalid {
				t.Fatalf("ListIndex(%v) = %d, want scratchcompat.Invalid", value, index)
			}
			list := scratchcompat.NewList("a", "b")
			list.Delete(index)
			list.Insert(index, "x")
			list.Set(index, "x")
			if list.String() != "ab" || list.At(index).String() != "" {
				t.Fatal("invalid index affected list")
			}
		})
	}
	for _, tt := range []struct {
		value any
		want  int
	}{
		{1, 0}, {2.9, 1}, {"2.9", 1}, {"  +2e0 ", 1}, {"0x10", 15}, {"0o10", 7}, {"0b10", 1},
		{"\ufeff2\ufeff", 1}, {true, 0}, {spx.NewValue("2"), 1}, {"all", scratchcompat.All}, {"last", scratchcompat.Last}, {"random", scratchcompat.Random}, {"any", scratchcompat.Random},
	} {
		if got := scratchcompat.ListIndex(tt.value); got != tt.want {
			t.Errorf("ListIndex(%v) = %d, want %d", tt.value, got, tt.want)
		}
	}
}

func TestListIndexRespectsOperationBounds(t *testing.T) {
	list := scratchcompat.NewList("a", "b")
	list.Insert(scratchcompat.ListIndex(999), "x")
	list.Insert(scratchcompat.ListIndex("all"), "x")
	if list.String() != "ab" {
		t.Fatal("invalid insertion changed the list")
	}
	list.Insert(scratchcompat.ListIndex("last"), "c")
	if list.String() != "abc" || list.At(scratchcompat.ListIndex("last")).String() != "c" {
		t.Fatal("last did not use operation's bounds")
	}
	list.Delete(scratchcompat.ListIndex("all"))
	if list.Len() != 0 {
		t.Fatal("explicit all did not clear list")
	}
}
