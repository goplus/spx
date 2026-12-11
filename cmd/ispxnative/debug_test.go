// SPDX-License-Identifier: Apache-2.0
//go:build !js || !wasm

package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

func TestDebuggerSurvivesNativeEntryReturn(t *testing.T) {
	if !nativeDebuggerChild(t) {
		return
	}
	const script = `package main
import "net/http"
func setStatus(w http.ResponseWriter, code int) {
    w.WriteHeader(code)
}
func onMessage(w http.ResponseWriter, r *http.Request) {
    setStatus(w, 202)
    w.Write([]byte("done"))
}
func main() {
    http.HandleFunc("/spx-debug-probe", onMessage)
}
`
	roots := nativeRunTestRoots(t)
	writeNativeTestFile(t, filepath.Join(roots.ProjectDir, "main.xgo"), script)
	writeNativeTestFile(t, filepath.Join(roots.AssetDir, "index.json"), "{}")
	debugEnv, accept := debugtest.Listen(t)
	env := append(nativeRunTestEnv(t, roots), debugEnv...)
	done := make(chan error, 1)
	go func() {
		if code, err := run(env); code != 0 || err != nil {
			done <- fmt.Errorf("run() = %d, %v", code, err)
			return
		}
		response := httptest.NewRecorder()
		http.DefaultServeMux.ServeHTTP(response, httptest.NewRequest("GET", "/spx-debug-probe", nil))
		if response.Code != 202 || response.Body.String() != "done" {
			done <- fmt.Errorf("callback response = %d %q", response.Code, response.Body.String())
			return
		}
		done <- nil
	}()
	peer := accept(spxdebug.Message{Type: spxdebug.Breakpoints, Breakpoints: map[string][]int{"main.xgo": {7}}})
	peer.Read(spxdebug.Locations)
	for _, want := range []struct {
		line    int
		reason  string
		command string
	}{{7, "breakpoint", "stepIn"}, {4, "step", "stepOut"}, {8, "step", "stepOut"}} {
		if m := peer.Read(spxdebug.Stopped); len(m.Frames) == 0 || m.Frames[0].Source != "main.xgo" || m.Frames[0].Line != want.line || m.Reason != want.reason {
			t.Fatalf("callback stopped at %+v, want %s on line %d", m, want.reason, want.line)
		}
		peer.Send(spxdebug.Message{Type: want.command})
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNativeDebuggerClosesOnStartupError(t *testing.T) {
	for _, tc := range []struct{ name, initial, want string }{
		{"invalid handshake", spxdebug.Continue, "expected initial breakpoints"},
		{"invalid project", spxdebug.Breakpoints, "build project:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !nativeDebuggerChild(t) {
				return
			}
			roots := nativeRunTestRoots(t)
			writeNativeTestFile(t, filepath.Join(roots.AssetDir, "index.json"), "{}")
			writeNativeTestFile(t, filepath.Join(roots.ProjectDir, "main.xgo"), "package main\nfunc main(){ missingFunction() }")
			debugEnv, accept := debugtest.Listen(t)
			env := append(nativeRunTestEnv(t, roots), debugEnv...)
			type result struct {
				code int
				err  error
			}
			done := make(chan result, 1)
			go func() { code, err := run(env); done <- result{code, err} }()
			peer := accept(spxdebug.Message{Type: tc.initial})
			r := <-done
			if r.code != 1 || r.err == nil || !strings.Contains(r.err.Error(), tc.want) {
				t.Fatalf("run = (%d, %v), want exit 1 with %q", r.code, r.err, tc.want)
			}
			if err := peer.Decode(new(spxdebug.Message)); !errors.Is(err, io.EOF) {
				t.Fatalf("debug connection after failed startup: %v, want EOF", err)
			}
		})
	}
}

// The interpreter and native callbacks have process-wide lifetimes.
func nativeDebuggerChild(t *testing.T) bool {
	t.Helper()
	if os.Getenv("SPX_NATIVE_DEBUG_TEST") == "1" {
		return true
	}
	cmd := nativeTestCommand(t, t.Name())
	cmd.Env = append(cmd.Env, "SPX_NATIVE_DEBUG_TEST=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	return false
}
