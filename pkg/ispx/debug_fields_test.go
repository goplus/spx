// SPDX-License-Identifier: Apache-2.0

//go:build !js

package ispx

import (
	"maps"
	"testing"

	"github.com/goplus/spx/v4/internal/spxdebug"
)

// Exercise the generated SPX sprite and game types without starting Godot.
func startClassScene(t *testing.T, file, script, scene string, lines ...int) func(int) spxdebug.Frame {
	t.Helper()
	client, peer := connectTestProbe(t, map[string][]int{file: lines})
	initTestInterpreter(t, WithScriptDebugger(client))
	files := map[string][]byte{
		"main.spx":  []byte("var gid, id int"),
		"scene.xgo": []byte("func Exercise() {" + scene + "}"),
	}
	files[file] = []byte(script)
	if err := Build(files); err != nil {
		t.Fatal(err)
	}
	peer.Read(spxdebug.Locations)
	done := make(chan error, 1)
	go func() { _, err := ixgoInterp.RunFunc("Exercise"); done <- err }()
	t.Cleanup(func() {
		client.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return func(line int) spxdebug.Frame {
		t.Helper()
		frames := peer.Read(spxdebug.Stopped).Frames
		if len(frames) == 0 || frames[0].Source != file || frames[0].Line != line {
			t.Fatalf("unexpected stop %+v, want %s:%d", frames, file, line)
		}
		if frames[0].Receiver == nil {
			t.Fatalf("missing class receiver at %s:%d: %+v", file, line, frames[0].Variables)
		}
		peer.Send(spxdebug.Message{Type: spxdebug.Continue})
		return frames[0]
	}
}

func scriptValues(vars []spxdebug.Variable) map[string]string {
	values := make(map[string]string, len(vars))
	for _, v := range vars {
		values[v.Name] = v.Value
	}
	return values
}

func TestScriptFieldsAcrossClones(t *testing.T) {
	const calf = `var id, unused int
func OnClone() {
	callback := func() {
		gid++
		id = gid
		Check()
	}
	callback()
}
func Check() {
	_ = id
	func() { // This callback only uses locals, but still belongs to the current clone.
		this, id := 42, 99
		_, _ = this, id
	}()
}
`
	stop := startClassScene(t, "Calf.spx", calf, `
	game := &Game{id: 73} // Each sprite shadows this stage field with its own id.
	first := &Calf{Game: game}
	second := &Calf{Game: game}
	first.OnClone()
	second.OnClone()
	first.Check()
`, 6, 11, 14)
	for _, want := range []struct {
		line    int
		id, gid string
	}{
		{6, "1", "1"}, {11, "1", "1"}, {14, "1", "1"},
		{6, "2", "2"}, {11, "2", "2"}, {14, "2", "2"},
		{11, "1", "2"}, {14, "1", "2"},
	} {
		frame := stop(want.line)
		fields := scriptValues(frame.Receiver.Children)
		if len(frame.Receiver.Children) != 3 || !maps.Equal(fields, map[string]string{"id": want.id, "gid": want.gid, "unused": "0"}) {
			t.Errorf("sprite fields at Calf.spx:%d = %v, want id=%s, gid=%s, unused=0", want.line, fields, want.id, want.gid)
		}
		if want.line == 14 {
			locals := scriptValues(frame.Variables)
			if locals["id"] != "99" || locals["this"] != "42" {
				t.Errorf("shadowing locals = %v, want id=99, this=42", locals)
			}
		}
	}
}

func TestStageCallbackFields(t *testing.T) {
	const stage = `var count int
func Check() {
	callback := func() {
		count++
		println count
	}
	callback()
}`
	stop := startClassScene(t, "main.spx", stage, `new(Game).Check()`, 4, 5)
	for line, want := range []string{"0", "1"} {
		if fields := scriptValues(stop(4 + line).Receiver.Children); !maps.Equal(fields, map[string]string{"count": want}) {
			t.Errorf("stage fields = %v, want count=%s", fields, want)
		}
	}
}

func TestDeferredNativeCallKeepsScriptFields(t *testing.T) {
	const calf = `import "fmt"
var id int
func Check() {
	defer fmt.Println()
	id = 7
	_ = id
}`
	stop := startClassScene(t, "Calf.spx", calf, `(&Calf{Game: new(Game)}).Check()`, 6)
	if id := scriptValues(stop(6).Receiver.Children)["id"]; id != "7" {
		t.Errorf("id = %q, want 7", id)
	}
}

func TestScriptFieldWithConcurrentAliasWriter(t *testing.T) {
	const calf = `var id int
func Write() {
	p := &id
	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ { *p = i }
		close(done)
	}()
	marker := 7
	_ = marker
	<-done
}
`
	stop := startClassScene(t, "Calf.spx", calf, `(&Calf{Game: new(Game)}).Write()`, 10)
	if id := scriptValues(stop(10).Receiver.Children)["id"]; id != "<unavailable>" {
		t.Fatalf("concurrently mutated id = %q, want <unavailable>", id)
	}
}

func TestEscapedScriptFields(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		line         int
		onlyID       bool
	}{
		{"stored field address", `var (
 id int
 slot *int
)
func Check() {
	slot = &id
	*slot = 5
	_ = id
}`, 8, true},
		{"native pointer argument", `import "fmt"
var id int
func Check() {
	fmt.Sscan("5", &id)
	_ = id
}`, 5, false},
		{"published callback", `import "net/http"
var id int
func Check() {
	previous := http.DefaultClient.CheckRedirect
	defer func() { http.DefaultClient.CheckRedirect = previous }()
	http.DefaultClient.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { id++; return nil }
	_ = id
}`, 7, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stop := startClassScene(t, "Calf.spx", tc.script, `(&Calf{Game: new(Game)}).Check()`, tc.line)
			fields := scriptValues(stop(tc.line).Receiver.Children)
			if fields["id"] != "<unavailable>" {
				t.Errorf("exposed id = %q, want <unavailable>", fields["id"])
			}
			if tc.onlyID && fields["gid"] != "0" {
				t.Errorf("unaliased stage gid = %q, want 0", fields["gid"])
			}
		})
	}
}
