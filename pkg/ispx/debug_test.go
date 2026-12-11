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

package ispx

import (
	"strconv"
	"strings"
	"testing"

	"github.com/goplus/ixgo"
	"golang.org/x/tools/go/ssa"
)

type recordingScriptDebugger struct {
	source     string
	references int
	entered    int
	returned   int
}

func (d *recordingScriptDebugger) Bind(source []byte, _ *ssa.Package) { d.source = string(source) }
func (d *recordingScriptDebugger) Unbind()                            { d.source = "" }
func (d *recordingScriptDebugger) Debug(*ixgo.DebugInfo)              { d.references++ }
func (d *recordingScriptDebugger) Enter(*ixgo.FuncInfo)               { d.entered++ }
func (d *recordingScriptDebugger) Leave(*ixgo.FuncInfo)               { d.returned++ }

func TestScriptDebuggerSurvivesInterpreterRebuild(t *testing.T) {
	d := new(recordingScriptDebugger)
	initTestInterpreter(t, WithScriptDebugger(d))
	for _, text := range []string{"first", "second"} {
		d.references, d.entered, d.returned = 0, 0, 0
		src := "var value string\nfunc main() { value = " + strconv.Quote(text) + " }"
		if err := Build(map[string][]byte{"main.xgo": []byte(src)}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(d.source, strconv.Quote(text)) {
			t.Fatalf("debugger received wrong generated source: %s", d.source)
		}
		if code, err := Run(); err != nil || code != 0 {
			t.Fatalf("Run = %d, %v", code, err)
		}
		if d.references == 0 {
			t.Fatal("interpreter ran without debug references")
		}
		if d.entered == 0 || d.entered != d.returned {
			t.Fatalf("unbalanced debugger hooks: entered %d, returned %d", d.entered, d.returned)
		}
	}
}
