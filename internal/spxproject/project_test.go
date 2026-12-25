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

package spxproject_test

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/goplus/mod/modfile"
	_ "github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/internal/spxproject"
)

func TestDefaultMatchesGoxMod(t *testing.T) {
	data, err := os.ReadFile("../../gox.mod")
	if err != nil {
		t.Fatal(err)
	}
	file, err := modfile.Parse("gox.mod", data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Projects) != 1 {
		t.Fatalf("gox.mod declares %d projects, want 1", len(file.Projects))
	}
	if got, want := spxproject.Default()[".spx"], file.Projects[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("default project = %+v, want %+v", got, want)
	}
}

func TestParse(t *testing.T) {
	t.Run("WorkClassSelectsProject", func(t *testing.T) {
		classes, err := spxproject.Parse("gox.mod", []byte(`project main.spx Game example.com/first
class *_item.gox Item

project main.world Game example.com/second
class *.spx Sprite
`))
		if err != nil {
			t.Fatal(err)
		}
		project, ok := classes.LookupClass(".spx")
		if !ok || project.Ext != ".world" || classes[".world"] != project || len(classes) != 2 {
			t.Fatalf("classes = %v, want only the second project's .world and .spx", classes)
		}
	})

	t.Run("WorkClassClaimedByAnotherProject", func(t *testing.T) {
		classes, err := spxproject.Parse("gox.mod", []byte(`project main.spx Game example.com/first
class *_item.gox Item

project main.world Game example.com/second
class *_item.gox Other
`))
		if err != nil {
			t.Fatal(err)
		}
		if len(classes) != 1 || classes[".spx"] == nil {
			t.Fatalf("classes = %v, want only .spx", classes)
		}
	})

	t.Run("ReservedSuffixes", func(t *testing.T) {
		classes, err := spxproject.Parse("gox.mod", []byte(`project main.xgo Game example.com/game
class *.spx Sprite
class *.go Actor
class *.gop Item
`))
		if classes != nil || err == nil {
			t.Fatalf("Parse() = %v, %v, want errors for all reserved suffixes", classes, err)
		}
		lines := strings.Split(err.Error(), "\n")
		if len(lines) != 3 ||
			!strings.HasPrefix(lines[0], `gox.mod:1: invalid class framework suffix ".xgo"`) ||
			!strings.HasPrefix(lines[1], `gox.mod:3: invalid class framework suffix ".go"`) ||
			!strings.HasPrefix(lines[2], `gox.mod:4: invalid class framework suffix ".gop"`) {
			t.Fatalf("expected errors in declaration order, got %v", err)
		}
	})

	const project = "project main.spx Game example.com/game\n"
	for _, tt := range []struct {
		name string
		data string
		want string
	}{
		{"BareGoxPattern", project + "class *.gox Sprite\n", `gox.mod:2: invalid class framework suffix ".gox"`},
		{"DottedGoxPattern", project + "class *.actor.gox Sprite\n", `gox.mod:2: invalid class framework suffix ".actor.gox"`},
		{"InvalidAutoLambda", project + "autolambda (\n\tonStart(\n)\n", "gox.mod:"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			classes, err := spxproject.Parse("gox.mod", []byte(tt.data))
			if classes != nil || err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Parse() = %v, %v, want error containing %q", classes, err, tt.want)
			}
		})
	}
}

func TestClassesIsSource(t *testing.T) {
	classes, err := spxproject.Parse("gox.mod", []byte("project main.spx Game example.com/game\nclass *.actor Sprite\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name string
		want bool
	}{
		{"main.spx", true},
		{"Hero.actor", true},
		{"Info.gox", true},
		{"Other_tool.gox", true},
		{"helper.xgo", true},
		{"helper.gop", true},
		{"helper.go", false},
		{"gox.mod", false},
		{"hero.png", false},
	} {
		if got := classes.IsSource(tt.name); got != tt.want {
			t.Errorf("IsSource(%q) = %t, want %t", tt.name, got, tt.want)
		}
	}
}
