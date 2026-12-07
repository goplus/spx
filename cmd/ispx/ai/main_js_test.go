//go:build js && wasm

package main

import (
	"os"
	"strings"
	"syscall/js"
	"testing"

	"github.com/goplus/spx/v4/cmd/ispx/ai/internal/ispxai"
	"github.com/goplus/spx/v4/pkg/ispx"
)

func TestMain(m *testing.M) {
	// Init owns process-wide state, including when tests repeat with -count.
	go main()
	ready := make(chan struct{})
	callback := js.FuncOf(func(js.Value, []js.Value) any {
		close(ready)
		return nil
	})
	// The JS event loop resumes only when no Go goroutine is runnable, after
	// main has completed synchronous initialization and reached select {}.
	js.Global().Call("setTimeout", callback, 0)
	<-ready
	callback.Release()
	os.Exit(m.Run())
}

func TestWebInterpreterAutoImportsAI(t *testing.T) {
	const config = `project main.spx Game github.com/goplus/spx/v4 math

class -embed *.spx SpriteImpl
import ai ` + ispxai.ModulePath + "\n"

	for _, tt := range []struct {
		name   string
		goxMod string
		want   string
	}{
		{name: "NoProjectImport", want: "undefined: ai"},
		{name: "ProjectImport", goxMod: config},
		{name: "ImportDoesNotLeak", want: "undefined: ai"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string][]byte{"main.spx": []byte("var player ai.Player\n")}
			if tt.goxMod != "" {
				files["gox.mod"] = []byte(tt.goxMod)
			}
			err := ispx.Build(files)
			if tt.want != "" {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("Build = %v, want error containing %q", err, tt.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
