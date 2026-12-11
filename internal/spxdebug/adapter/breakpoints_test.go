// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug"
)

type breakpointBackend struct {
	testBackend
	lines map[string][]int
}

func (b *breakpointBackend) SetBreakpoints(path string, lines []int) {
	b.lines[path] = slices.Clone(lines)
}

func setEditorBreakpoints(t *testing.T, s *session, path string, lines ...int) []dap.Breakpoint {
	t.Helper()
	msg := requestResponse(t, s, &dap.SetBreakpointsRequest{
		Request:   dap.Request{Command: "setBreakpoints"},
		Arguments: dap.SetBreakpointsArguments{Source: source(path), Lines: lines},
	})
	return msg.(*dap.SetBreakpointsResponse).Body.Breakpoints
}

func TestSetBreakpointsKeepsOnlyDistinctUnconditionalLines(t *testing.T) {
	root := realDir(t.TempDir())
	path := filepath.Join(root, "Game.spx")
	b := &breakpointBackend{lines: make(map[string][]int)}
	s := session{backend: b, config: RunConfig{Mode: "launch"}, breakpoints: make(map[string]fileBreakpoints)}
	s.setProject(root)
	s.setLocations(executableLines{path: {3, 4}})
	requested := []dap.SourceBreakpoint{
		{Line: 3}, {Line: 3}, {Line: 0},
		{Line: 4, Condition: "flag"}, {Line: 4, HitCondition: "2"}, {Line: 4, LogMessage: "hit"},
	}
	msg := requestResponse(t, &s, &dap.SetBreakpointsRequest{Request: dap.Request{Command: "setBreakpoints"},
		Arguments: dap.SetBreakpointsArguments{Source: source(path), Breakpoints: requested},
	})
	points := msg.(*dap.SetBreakpointsResponse).Body.Breakpoints
	if len(points) != len(requested) || !points[0].Verified || !points[1].Verified || points[0].Id == 0 || points[0].Id != points[1].Id {
		t.Fatalf("duplicate breakpoint responses: %+v", points)
	}
	for i, bp := range points[2:] {
		if bp.Line != requested[i+2].Line || bp.Id != 0 || bp.Verified || bp.Message == "" {
			t.Errorf("rejected breakpoint: %+v", bp)
		}
	}
	if !slices.Equal(b.lines[path], []int{3}) {
		t.Fatalf("engine breakpoints: %v", b.lines[path])
	}
}

func TestFileAliasBreakpoints(t *testing.T) {
	root, external := realDir(t.TempDir()), realDir(t.TempDir())
	script := filepath.Join(root, "Calf.spx")
	if err := os.WriteFile(script, []byte("source"), 0600); err != nil {
		t.Fatal(err)
	}
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
	}
	// XGo compiles these two directory entries as distinct sprite classes.
	internal := filepath.Join(root, "Bull.spx")
	link("Calf.spx", internal)
	first := filepath.Join(external, "one.spx")
	second := filepath.Join(external, "two.spx")
	link(internal, first)
	link("one.spx", second)

	b := &breakpointBackend{lines: make(map[string][]int)}
	s := &session{write: recordMessages(io.Discard), backend: b, config: RunConfig{Mode: "launch"}, breakpoints: make(map[string]fileBreakpoints)}
	s.setProject(root)
	// A file opened from outside the project maps to the parser's Bull.spx.
	a := setEditorBreakpoints(t, s, first, 3, 5)
	c := setEditorBreakpoints(t, s, second, 5, 6)
	if a[0].Verified || a[1].Id == c[0].Id || a[1].Source.Path != first || c[0].Source.Path != second {
		t.Fatalf("pending breakpoints by editor: %+v, %+v", a, c)
	}
	if got := b.lines[internal]; !slices.Equal(got, []int{3, 5, 6}) {
		t.Fatalf("engine breakpoints %v", got)
	}
	s.setLocations(executableLines{internal: {3, 5, 6}})
	if got := setEditorBreakpoints(t, s, second, 5, 6); !got[0].Verified || got[0].Id != c[0].Id {
		t.Fatalf("verified breakpoints: %+v", got)
	}
	if ids := s.breakpoints[internal].hitIDs(5); !slices.Equal(ids, []int{a[1].Id, c[0].Id}) {
		t.Fatalf("shared line hit IDs %v", ids)
	}
	frame := s.inspect([]spxdebug.Frame{{Source: internal, Line: 6}}).frames[0]
	if frame.Source.Path != second {
		t.Fatalf("step focused %q", frame.Source.Path)
	}
	setEditorBreakpoints(t, s, first)
	if got := b.lines[internal]; !slices.Equal(got, []int{5, 6}) {
		t.Fatalf("clearing one editor removed another's breakpoints: %v", got)
	}

	setEditorBreakpoints(t, s, script, 9)
	if !slices.Equal(b.lines[script], []int{9}) || !slices.Equal(b.lines[internal], []int{5, 6}) {
		t.Fatalf("distinct compiled sources: %v", b.lines)
	}
	// Retarget an editor alias: the previous script must drop its old stops.
	if err := os.Remove(second); err != nil {
		t.Fatal(err)
	}
	link(script, second)
	setEditorBreakpoints(t, s, second, 8)
	if len(b.lines[internal]) != 0 || !slices.Equal(b.lines[script], []int{8, 9}) {
		t.Fatalf("retargeted alias: %v", b.lines)
	}

	outside := filepath.Join(external, "Other.spx")
	if err := os.WriteFile(outside, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	escape := filepath.Join(root, "Escape.spx")
	link(outside, escape)
	for _, path := range []string{outside, escape} {
		if bp := setEditorBreakpoints(t, s, path, 12)[0]; bp.Verified || bp.Id != 0 || bp.Message == "" {
			t.Fatalf("external source %+v", bp)
		}
		if _, exists := b.lines[path]; exists {
			t.Fatalf("sent external source to engine: %s", path)
		}
	}
}

func TestBreakpointPathFileSpelling(t *testing.T) {
	parent := realDir(t.TempDir())
	project := filepath.Join(parent, "Game")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(project, "Calf.spx")
	if err := os.WriteFile(name, nil, 0600); err != nil {
		t.Fatal(err)
	}
	s := &session{}
	s.setProject(project)
	verify := func(editor, expected string) {
		t.Helper()
		if got, inside := s.breakpointPath(editor); !inside || got != expected {
			t.Fatalf("breakpointPath(%q) = %q, %t; want %q", editor, got, inside, expected)
		}
	}
	lower := filepath.Join(project, "calf.spx")
	if _, err := os.Lstat(lower); os.IsNotExist(err) {
		if err := os.WriteFile(lower, nil, 0600); err != nil {
			t.Fatal(err)
		}
		verify(lower, lower)
		verify(name, name)
	} else {
		verify(lower, name)
		verify(filepath.Join(parent, "game", "calf.spx"), name)
	}
	pending := filepath.Join(project, "New.spx")
	verify(pending, pending)
}

func TestBreakpointPathBrokenLinks(t *testing.T) {
	root := realDir(t.TempDir())
	s := &session{}
	s.setProject(root)
	if err := os.WriteFile(filepath.Join(root, "target.spx"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, target string }{{"Cycle.spx", "Cycle.spx"}, {"Broken.spx", "absent.spx"}, {"Parent.spx", filepath.FromSlash("absent/../target.spx")}} {
		path := filepath.Join(root, tc.name)
		if err := os.Symlink(tc.target, path); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if got, inside := s.breakpointPath(path); inside {
			t.Fatalf("broken link %s resolved to %s", path, got)
		}
	}
}

func TestBreakpointPathThroughLinkBeforeParent(t *testing.T) {
	project, outside := realDir(t.TempDir()), realDir(t.TempDir())
	subdir := filepath.Join(project, "sub")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "source.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, name); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
	}
	script := filepath.Join(project, "Calf.spx")
	link("source.txt", script)
	link(subdir, filepath.Join(outside, "jump"))
	target := filepath.FromSlash("jump/../Calf.spx")
	editor := filepath.Join(outside, "Editor.spx")
	link(target, editor)
	s := &session{}
	s.setProject(project)
	for _, path := range []string{editor, outside + string(filepath.Separator) + target} {
		if got, ok := s.breakpointPath(path); !ok || got != script {
			t.Fatalf("breakpointPath(%q) = %q, %t; want %q", path, got, ok, script)
		}
	}
}

func TestRebindReplacesAllExecutableLines(t *testing.T) {
	root := realDir(t.TempDir())
	a, b, empty := filepath.Join(root, "A.spx"), filepath.Join(root, "B.spx"), filepath.Join(root, "Empty.spx")
	s := &session{write: recordMessages(io.Discard), backend: &breakpointBackend{lines: make(map[string][]int)}, config: RunConfig{Mode: "launch"}, breakpoints: make(map[string]fileBreakpoints)}
	s.setProject(root)
	const waiting = "Waiting for script to load"
	const missing = "No executable script expression on this line"
	first := setEditorBreakpoints(t, s, a, 3)[0]
	if first.Verified || first.Message != waiting {
		t.Fatalf("before bind: %+v", first)
	}
	s.setLocations(executableLines{a: {3}, empty: {}})
	for _, path := range []string{b, empty} {
		bp := setEditorBreakpoints(t, s, path, 3)[0]
		if bp.Verified || bp.Message != missing {
			t.Fatalf("new breakpoint in %s: %+v", path, bp)
		}
		setEditorBreakpoints(t, s, path)
	}
	for _, tt := range []struct {
		files    executableLines
		verified bool
		message  string
	}{
		{executableLines{a: {7}}, false, missing},
		{executableLines{a: {3}}, true, ""},
		{executableLines{}, false, missing},
		{nil, false, waiting},
	} {
		var events bytes.Buffer
		s.write = recordMessages(&events)
		s.setLocations(tt.files)
		msg, err := dap.ReadProtocolMessage(bufio.NewReader(&events))
		if err != nil {
			t.Fatal(err)
		}
		got := msg.(*dap.BreakpointEvent).Body.Breakpoint
		if got.Id != first.Id || got.Source.Path != a || got.Line != 3 || got.Verified != tt.verified || got.Message != tt.message {
			t.Fatalf("after location table %v: %+v", tt.files, got)
		}
		events.Reset()
		s.setLocations(tt.files)
		if events.Len() != 0 {
			t.Fatal("identical table emitted breakpoint changes")
		}
		s.write = recordMessages(io.Discard)
	}
}
