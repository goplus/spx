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

package ispx

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/goplus/ixgo"
)

func TestLogRuntimePanic(t *testing.T) {
	for _, test := range []struct {
		name, body, wantError string
		line, column          float64
	}{
		{"runtime error", "var p *int\n\tprintln(*p)", "runtime error: invalid memory address or nil pointer dereference", 4, 10},
		{"explicit panic", `panic("boom")`, "boom", 3, 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			var buf bytes.Buffer
			ctx := ixgo.NewContext(0)
			ctx.SetPanic(newPanicHandler(&buf))
			source := "package main\nfunc foo() {\n\t" + test.body + "\n}\nfunc main() { foo() }\n"
			if _, err := ctx.RunFile("main.go", source, nil); err == nil {
				t.Fatal("RunFile() error = nil, want panic error")
			}
			checkRuntimePanicLog(t, &buf, map[string]any{
				"error": test.wantError, "function": "main.foo", "file": "main.go", "line": test.line, "column": test.column,
			})
		})
	}
}

func TestLogRuntimePanicFromHostCallback(t *testing.T) {
	var buf bytes.Buffer
	ctx := ixgo.NewContext(0)
	ctx.SetPanic(newPanicHandler(&buf))
	i, err := ctx.LoadInterp("host.go", "package main\nfunc Run(callback func()) { callback() }\n")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(i.UnsafeRelease)
	_, err = i.RunFunc("Run", func() { panic("host failure") })
	var fatal ixgo.FatalError
	if !errors.As(err, &fatal) || fatal.Value != "host failure" {
		t.Fatalf("host callback error = %v, want fatal carrying host failure", err)
	}
	checkRuntimePanicLog(t, &buf, map[string]any{
		"error": "host failure", "function": "main.Run", "file": "host.go", "line": float64(2),
	})
}

func TestLogRuntimePanicSkipsAbsentOrAlreadyReportedErrors(t *testing.T) {
	var buf bytes.Buffer
	handle := newPanicHandler(&buf)
	for _, info := range []*ixgo.PanicInfo{
		nil,
		{Error: ixgo.FatalError{Value: ixgo.RuntimeError("runtime error")}},
		{Error: ixgo.FatalError{Value: ixgo.PlainError("plain error")}},
		{Error: ixgo.FatalError{Value: ixgo.PanicError{}}},
	} {
		handle(info)
	}
	if buf.Len() != 0 {
		t.Fatalf("absent or previously reported errors were logged: %s", buf.String())
	}
}

func checkRuntimePanicLog(t *testing.T, buf *bytes.Buffer, want map[string]any) {
	t.Helper()
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}
	want["level"], want["msg"] = "ERROR", "panic"
	for key, value := range want {
		if entry[key] != value {
			t.Errorf("log %s = %v, want %v", key, entry[key], value)
		}
	}
}
