// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"debug/dwarf"
	"debug/elf"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--" {
		os.Args = append(os.Args[:1], os.Args[2:]...)
		main()
		return
	}
	m.Run()
}

func TestBridgeDWARF(t *testing.T) {
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(t.Context(), os.Args[0], append([]string{"--"}, args...)...)
		if f := flag.Lookup("test.gocoverdir"); f != nil && f.Value.String() != "" {
			cmd.Env = append(os.Environ(), "GOCOVERDIR="+f.Value.String())
		}
		return cmd
	}
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module github.com/goplus/spx/v4\n\ngo 1.26\n")
	if err := os.Mkdir(filepath.Join(dir, "cmd"), 0700); err != nil {
		t.Fatal(err)
	}
	write("cmd/main.go", `package main
import spx "github.com/goplus/spx/v4"
func main() { println(new(spx.SpriteImpl).Move__0(3)) }
`)
	const filename = "sprite_transform.go"
	const body = `package spx
type SpriteImpl struct{}
//go:noinline
func (*SpriteImpl) Move__0(step float64) float64 {
	return step + 1
}
`
	source := filepath.Join(dir, filename)
	build := func(goos, ext string, flags ...string) string {
		t.Helper()
		image := filepath.Join(dir, "bridge"+ext)
		args := append([]string{"build", "-o", image}, flags...)
		cmd := exec.CommandContext(t.Context(), filepath.Join(runtime.GOROOT(), "bin", "go"), append(args, "./cmd")...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "CGO_ENABLED=0", "GOOS="+goos, "GOARCH=amd64")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s DWARF fixture: %v\n%s", goos, err, out)
		}
		return image
	}

	write(filename, body)
	args := []string{source}
	for _, target := range []struct{ goos, ext string }{{"linux", ".so"}, {"darwin", ".dylib"}, {"windows", ".dll"}} {
		args = append(args, build(target.goos, target.ext))
	}
	out, err := command(args...).CombinedOutput()
	if err != nil {
		t.Fatalf("check installed bridge symbols: %v\n%s", err, out)
	}
	for _, path := range args[1:] {
		if !strings.Contains(string(out), path+": "+method+" has a breakpoint at "+source+":5") {
			t.Fatalf("missing breakpoint confirmation for %s: %s", path, out)
		}
	}

	t.Run("damaged debug sections", func(t *testing.T) {
		// Keep the executable headers and code intact. A damaged symbol table
		// or line table must still fail the installed-bridge check.
		path := build("linux", ".so", "-ldflags=-compressdwarf=false")
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		image, err := elf.NewFile(bytes.NewReader(original))
		if err != nil {
			t.Fatal(err)
		}
		for _, section := range []string{".debug_abbrev", ".debug_line"} {
			s := image.Section(section)
			if s == nil || s.Size == 0 {
				t.Fatalf("missing fixture section %s", section)
			}
			damaged := bytes.Clone(original)
			clear(damaged[s.Offset : s.Offset+s.Size])
			bad := filepath.Join(dir, section+".so")
			if err := os.WriteFile(bad, damaged, 0600); err != nil {
				t.Fatal(err)
			}
			var decodeErr dwarf.DecodeError
			var stdout bytes.Buffer
			err := run([]string{source, bad}, &stdout)
			if !errors.As(err, &decodeErr) || !strings.Contains(err.Error(), bad) || stdout.Len() != 0 {
				t.Errorf("damaged %s: got %v, stdout %q", section, err, &stdout)
			}
		}
	})

	wantError := func(contains string, args ...string) {
		t.Helper()
		if err := run(args, io.Discard); err == nil || !strings.Contains(err.Error(), contains) {
			t.Fatalf("run(%v) = %v, want %q", args, err, contains)
		}
	}
	var stderr bytes.Buffer
	cmd := command()
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(stdout) != 0 || !strings.Contains(stderr.String(), "usage: check-bridge-dwarf") {
		t.Fatalf("no arguments: exit %v, stdout %q, stderr %q", err, stdout, &stderr)
	}
	wantError("usage:", source)
	wantError("missing.go", filepath.Join(dir, "missing.go"), args[1])
	wantError("missing.so", source, filepath.Join(dir, "missing.so"))
	wantError("unknown bridge format", source, source)
	write(filename, strings.Replace(body, "return step", "\nreturn step", 1))
	wantError("no executable statement", source, args[1])
	write(filename, strings.ReplaceAll(body, "float64", "int"))
	wantError("missing float64 parameter step", source, build("linux", ".so"))
	write(filename, strings.Replace(body, "Move__0", "Other", 1))
	wantError("missing from", source, args[1])
	write("cmd/main.go", "package main\nfunc main() {}")
	write(filename, body)
	wantError("missing DWARF function", source, build("linux", ".so"))
	if err := run([]string{source, build("linux", ".so", "-ldflags=-w")}, io.Discard); err == nil {
		t.Fatal("stripped executable passed the DWARF check")
	}
	for _, ext := range []string{".so", ".dylib", ".dll"} {
		write("invalid"+ext, "invalid binary")
		wantError("invalid"+ext+":", source, filepath.Join(dir, "invalid"+ext))
	}
}

func TestUnavailableParameterLocation(t *testing.T) {
	e := &dwarf.Entry{Tag: dwarf.TagFormalParameter, Field: []dwarf.Field{
		{Attr: dwarf.AttrType, Val: dwarf.Offset(0)}, {Attr: dwarf.AttrName, Val: "step"},
		{Attr: dwarf.AttrLocation, Val: []byte{}},
	}}
	if hasStepParameter(nil, e) {
		t.Fatal("an empty DWARF location expression cannot be inspected")
	}
}
