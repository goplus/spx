// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/goplus/spx/v4/internal/spxdebug"
)

// The expansion budget is shared by all frames in a stopped event.
const (
	maxValueDepth    = 4
	maxValueChildren = 32
	maxSnapshotNodes = 256
	maxValueText     = 256
)

type valueSnapshot struct {
	scriptPackage string
	remaining     int
}

func newValueSnapshot(scriptPackage string) *valueSnapshot {
	return &valueSnapshot{scriptPackage: scriptPackage, remaining: maxSnapshotNodes}
}

func (s *valueSnapshot) describeRef(name string, value any, address, private bool) spxdebug.Variable {
	v := reflect.ValueOf(value)
	if address && v.Kind() == reflect.Pointer {
		// ixgo returns the address operand itself. Reading the cell here
		// would introduce a load the script never made.
		if v.IsNil() || !private {
			return spxdebug.Variable{Name: name, Type: shortText(v.Type().Elem().String()), Value: "<unavailable>"}
		}
		v = v.Elem()
		// Owning a cell proves nothing about the storage its value points to.
		private = false
	}
	return s.variable(name, v, 0, private)
}

// Read scalars with reflect's kind-specific accessors, including private script
// fields. Calling Interface or formatting the game object could invoke game code.
func (s *valueSnapshot) variable(name string, v reflect.Value, depth int, private bool) spxdebug.Variable {
	for v.Kind() == reflect.Interface && !v.IsNil() {
		v = v.Elem()
	}
	result := spxdebug.Variable{Name: name, Type: "nil", Value: "nil"}
	if !v.IsValid() {
		return result
	}
	result.Type = shortText(v.Type().String())
	if text, _ := scalarText(v); text != "" {
		result.Value = text
		return result
	}
	result.Value = result.Type
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		result.Value = strconv.FormatFloat(v.Float(), 'g', -1, v.Type().Bits())
	case reflect.Complex64, reflect.Complex128:
		result.Value = strconv.FormatComplex(v.Complex(), 'g', -1, v.Type().Bits())
	case reflect.Pointer, reflect.Slice, reflect.Map:
		switch {
		case v.IsNil():
			result.Value = "nil"
		case private:
			if v.Kind() == reflect.Map {
				s.expandMap(&result, v)
			} else {
				s.expand(&result, v, depth)
			}
		case v.Kind() == reflect.Slice:
			// The observed slice header belongs to this observation. Its
			// backing array may still be changing on another goroutine.
			result.Value += " (len=" + strconv.Itoa(v.Len()) + ", elements not captured)"
		case v.Kind() == reflect.Map:
			result.Value += " (entries not captured)"
		default:
			result.Value += " (pointee not captured)"
		}
	case reflect.Struct, reflect.Array:
		s.expand(&result, v, depth)
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.UnsafePointer:
		if v.IsZero() {
			result.Value = "nil"
		}
	}
	return result
}

func (s *valueSnapshot) expand(result *spxdebug.Variable, v reflect.Value, depth int) {
	if v.Kind() == reflect.Pointer && v.Type().Elem().Kind() == reflect.Struct {
		v = v.Elem()
	}

	var count int
	switch v.Kind() {
	case reflect.Struct:
		if pkg := v.Type().PkgPath(); pkg != "" && pkg != s.scriptPackage {
			// The engine may update its own state while an SPX script is paused.
			result.Value += " (host)"
			return
		}
		count = v.NumField()
	case reflect.Array, reflect.Slice:
		count = v.Len()
		result.Indexed = true
		result.Value += " (len=" + strconv.Itoa(count) + ")"
	case reflect.Pointer:
		count = 1
	}

	for i := 0; i < min(count, maxValueChildren) && s.remaining > 0 && depth < maxValueDepth; i++ {
		var name string
		var child reflect.Value
		switch v.Kind() {
		case reflect.Struct:
			name, child = v.Type().Field(i).Name, v.Field(i)
		case reflect.Array, reflect.Slice:
			name, child = "["+strconv.Itoa(i)+"]", v.Index(i)
		case reflect.Pointer:
			name, child = "*", v.Elem()
		}
		s.remaining--
		result.Children = append(result.Children, s.variable(name, child, depth+1, false))
	}
	markTruncation(result, count)
}

func markTruncation(result *spxdebug.Variable, count int) {
	if shown := len(result.Children); shown < count {
		result.Value += " (showing " + strconv.Itoa(shown) + " of " + strconv.Itoa(count) + ")"
	}
}

func shortText(text string) string {
	prefix, suffix := textPreview(text)
	return prefix + suffix
}

// Limit the number of runes inspected even for very large script strings.
func textPreview(text string) (prefix, suffix string) {
	if len(text) > maxValueText {
		n := 0
		for i := range text {
			if n == maxValueText {
				return text[:i], "…"
			}
			n++
		}
	}
	return text, ""
}

func (s *valueSnapshot) expandMap(result *spxdebug.Variable, v reflect.Value) {
	count := v.Len()
	result.Value = result.Type + " (len=" + strconv.Itoa(count) + ")"
	iter := v.MapRange()
	for len(result.Children) < maxValueChildren && s.remaining > 0 && iter.Next() {
		key := iter.Key()
		s.remaining--
		var child spxdebug.Variable
		if label, ok := scalarText(key); ok {
			child = s.variable("["+label+"]", iter.Value(), 1, false)
		} else {
			// Keep keys without a short unique literal visible separately (e.g.
			// map[any] with int(1) and int64(1), or several different NaNs).
			child = spxdebug.Variable{Name: "entry " + strconv.Itoa(len(result.Children)), Value: "map entry"}
			if s.remaining >= 2 {
				s.remaining -= 2
				child.Children = []spxdebug.Variable{s.variable("key", key, 2, false), s.variable("value", iter.Value(), 2, false)}
			} else {
				markTruncation(&child, 2)
			}
		}
		result.Children = append(result.Children, child)
	}
	slices.SortStableFunc(result.Children, func(a, b spxdebug.Variable) int { return strings.Compare(a.Name, b.Name) })
	markTruncation(result, count)
}

// scalarText returns an empty string for unsupported kinds. Only complete
// literals can also appear verbatim in map index expressions.
func scalarText(v reflect.Value) (string, bool) {
	switch v.Kind() {
	case reflect.String:
		prefix, suffix := textPreview(v.String())
		return strconv.Quote(prefix) + suffix, suffix == ""
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(v.Uint(), 10), true
	}
	return "", false
}
