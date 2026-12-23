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

import (
	"math/rand"
	"slices"
	"strings"
	"unicode/utf8"
)

// Special list positions retain their SPX values and types.
const (
	ListInvalid int = -1
	ListLast    int = -2
	ListAll         = -3
	ListRandom  int = -4
)

var listRandomInt31n = rand.Int31n

// SetListRandomSource binds list indexing to the runtime's random source.
// Call it only during initialization, before any lists are used.
func SetListRandomSource(source func(int32) int32) {
	listRandomInt31n = source
}

// List stores values using 0-based indexes.
type List struct {
	data []any
}

// NewList copies items into a new list, unwrapping one layer of Value.
func NewList(items ...any) List {
	data := make([]any, len(items))
	for i, v := range items {
		data[i] = UnwrapValue(v)
	}
	return List{data: data}
}

func (p *List) Init(values ...any) {
	p.data = values
}

func (p *List) InitFrom(sourceList *List) {
	data := make([]any, len(sourceList.data))
	copy(data, sourceList.data)
	p.data = data
}

func (p *List) Len() int {
	return len(p.data)
}

// SameListStorage checks whether two List values start at the same backing
// storage. A monitor keeps an old slice header to detect field replacement.
func SameListStorage(a, b List) bool {
	if cap(a.data) == 0 || cap(b.data) == 0 {
		return cap(a.data) == cap(b.data) && (a.data == nil) == (b.data == nil)
	}
	return &a.data[:1][0] == &b.data[:1][0]
}

// ListItems returns a string snapshot without retaining the list's storage.
func ListItems(list List) []string {
	items := make([]string, len(list.data))
	for i, item := range list.data {
		items[i] = ToString(item)
	}
	return items
}

// String joins without spaces only when every item is a single UTF-16 code unit string.
func (p *List) String() string {
	sep := ""
	for _, item := range p.data {
		text, _ := UnwrapValue(item).(string)
		// A single UTF-16 code unit takes at most three UTF-8 bytes.
		if len(text) > 3 || utf8.RuneCountInString(text) != 1 {
			sep = " "
			break
		}
	}
	return strings.Join(ListItems(*p), sep)
}

// Contains returns true if the list contains value.
func (p *List) Contains(value any) bool {
	return p.IndexOf(value) != ListInvalid
}

// Append adds value to the end of the list.
func (p *List) Append(value any) {
	p.data = append(p.data, UnwrapValue(value))
}

// Set sets the element at index to value.
func (p *List) Set(index int, value any) {
	index = getListPos(index, len(p.data))
	if index != ListInvalid {
		p.data[index] = UnwrapValue(value)
	}
}

// Insert inserts value at index.
func (p *List) Insert(index int, value any) {
	index = getListPos(index, len(p.data)+1)
	if index == ListInvalid {
		return
	}
	p.data = slices.Insert(p.data, index, UnwrapValue(value))
}

// Delete removes the element at the specified index.
func (p *List) Delete(index int) {
	if index == ListAll {
		p.Clear()
		return
	}
	index = getListPos(index, len(p.data))
	if index != ListInvalid {
		p.data = append(p.data[:index], p.data[index+1:]...)
	}
}

// At returns the Value at the specified index.
func (p *List) At(index int) Value {
	index = getListPos(index, len(p.data))
	if index == ListInvalid {
		return Value{}
	}
	return WrapValue(p.data[index])
}

// IndexOf returns the zero-based position of the first occurrence of v in the list.
// Returns ListInvalid (-1) if v is not found.
func (p *List) IndexOf(v any) int {
	for i, item := range p.data {
		if Equal(item, v) {
			return i
		}
	}
	return ListInvalid
}

// Clear removes all elements from the list.
func (p *List) Clear() {
	p.data = p.data[:0]
}

// getListPos resolves special positions and validates the operation's range.
// Insert includes the position after the last element in that range.
func getListPos(i int, n int) int {
	switch i {
	case ListLast:
		i = n - 1
	case ListRandom:
		if n > 0 {
			i = int(listRandomInt31n(int32(n)))
		}
	}
	if i < 0 || i >= n {
		return ListInvalid
	}
	return i
}
