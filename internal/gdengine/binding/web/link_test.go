//go:build js && wasm

package webffi

import (
	_ "embed"
	"reflect"
	"regexp"
	"syscall/js"
	"testing"
)

// Use the generated resolver's actual names so the fixture follows ABI additions.
//
//go:embed ffi.gen.go
var generatedResolver string

func TestWebPixelSnapOnLegacyRuntime(t *testing.T) {
	installLinkHost(t)
	const name = "gdspx_sprite_enable_pixel_snap"
	js.Global().Delete(name)
	session := Link()
	API.SpxSpriteEnablePixelSnap.Invoke(1, 0)
	session.Unlink()

	// A later link must pick up the actual engine function.
	calls := 0
	snap := js.FuncOf(func(js.Value, []js.Value) any { calls++; return nil })
	defer snap.Release()
	js.Global().Set(name, snap)
	session = Link()
	defer session.Unlink()
	API.SpxSpriteEnablePixelSnap.Invoke(1, 0)
	if calls != 1 {
		t.Fatalf("pixel snap calls = %d, want 1", calls)
	}
}

func installLinkHost(t *testing.T) {
	t.Helper()
	names := regexp.MustCompile(`resolveJSFunc\("([^"]+)"\)`).FindAllStringSubmatch(generatedResolver, -1)
	if len(names) != reflect.TypeOf(API).NumField() {
		t.Fatal("host fixture does not match generated API fields")
	}
	previousAPI := API
	API = GDExtensionInterface{}
	stub := js.FuncOf(func(js.Value, []js.Value) any { return nil })
	previous := make(map[string]js.Value, len(names))
	for _, name := range names {
		previous[name[1]] = js.Global().Get(name[1])
		js.Global().Set(name[1], stub)
	}
	t.Cleanup(func() {
		API = previousAPI
		for name, value := range previous {
			js.Global().Set(name, value)
		}
		stub.Release()
	})
	for _, entry := range []struct {
		name   string
		handle *js.Func
	}{
		{"go_wasm_init", &goWasmInitCallbackHandle},
		{"gdspx_dispatch", &callbackDispatcherHandle},
		{"gdspx_on_contact_events", &contactEventsHandle},
	} {
		oldHandle, oldGlobal := *entry.handle, js.Global().Get(entry.name)
		*entry.handle = js.Func{}
		js.Global().Delete(entry.name)
		t.Cleanup(func() {
			if entry.handle.Type() == js.TypeFunction {
				entry.handle.Release()
			}
			*entry.handle = oldHandle
			js.Global().Set(entry.name, oldGlobal)
		})
	}
}
