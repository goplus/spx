// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"reflect"
	"strings"
	"testing"

	"github.com/goplus/ixgo"
)

func TestClassFieldStorageAtNativeBoundary(t *testing.T) {
	const host = `package host
var Args []string
var Hook func()
var Registry map[string]any
func Slot() *any
func Save(*int)
func Print(args ...any) (int, error)
`
	for _, tt := range []struct {
		name, body string
		readable   bool
	}{
		{"print scalars", `host.Print("id", id)`, true},
		{"print native argument", `host.Print(host.Args[0])`, true},
		{"pass script pointer", `host.Print("id", &id)`, false},
		{"pass pointer directly", `host.Save(&id)`, false},
		{"forward variadic slice", `args := []any{&id}; host.Print(args...)`, false},
		{"read map length", `m := map[int]int{id: id}; host.Print(len(m))`, true},
		{"store scalar in native map", `host.Registry["id"] = id`, true},
		{"publish pointer in native map", `host.Registry["id"] = &id`, false},
		{"install native callback", `host.Hook = func() { id++ }`, false},
		{"indirect callback", `callback = func() { host.Print(id) }; callback()`, false},
		{"pass native result onward", `host.Print(host.Slot())`, false},
		{"publish via native result", `*host.Slot() = &id`, false},
		{"compare native result", `_ = host.Slot() == nil`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := ixgo.NewContext(0)
			if err := ctx.AddImportFile("test.local/host", "host.go", host); err != nil {
				t.Fatal(err)
			}
			pkg, err := ctx.LoadFile("main.go", `package main
import "test.local/host"
var id int
var callback func()
func main() { `+tt.body+` }`)
			if err != nil {
				t.Fatal(err)
			}
			if got := escapedClassFields(pkg, scriptFunctions(pkg)) != nil; got != tt.readable {
				t.Errorf("field readable = %t, want %t", got, tt.readable)
			}
		})
	}
}

func TestScriptClassSnapshot(t *testing.T) {
	type stage struct{ score int }
	type sprite struct {
		*stage
		id int
	}
	class := scriptClass{fields: []classField{
		{name: "id", typ: "int", index: []int{1}},
		{name: "score", typ: "int", index: []int{0, 0}},
	}}
	values := newValueSnapshot(reflect.TypeFor[sprite]().PkgPath())
	for _, self := range []any{sprite{}, (*sprite)(nil), new(struct{})} {
		if got := class.snapshot(values, self); got != nil {
			t.Errorf("unexpected receiver snapshot for %T: %+v", self, got)
		}
	}
	self := &sprite{id: 17} // The embedded stage has not been attached yet.
	receiver := class.snapshot(values, self)
	if receiver == nil {
		t.Fatal("missing sprite receiver")
	}
	if field(t, *receiver, "id").Value != "17" || field(t, *receiver, "score").Value != "<unavailable>" {
		t.Fatalf("fields before stage attachment: %+v", receiver.Children)
	}
	values.remaining = 1
	receiver = class.snapshot(values, self)
	if len(receiver.Children) != 1 || receiver.Children[0].Name != "id" || !strings.Contains(receiver.Value, "showing 1 of 2") || values.remaining != 0 {
		t.Errorf("truncated receiver = %+v, remaining budget = %d", receiver, values.remaining)
	}
}
