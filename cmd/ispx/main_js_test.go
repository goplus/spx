//go:build js && wasm

package main

import (
	"os"
	"syscall/js"
	"testing"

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

func TestWebInterpreterBuildsAndRebuildsSPX(t *testing.T) {
	for _, source := range []string{
		"onStart => { println(\"hello\") }\n",
		"onStart => { println(\"rebuilt\") }\n",
	} {
		if err := ispx.Build(map[string][]byte{"main.spx": []byte(source)}); err != nil {
			t.Fatalf("build a game with the base interpreter: %v", err)
		}
	}
}
