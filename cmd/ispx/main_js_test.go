//go:build js && wasm

package main

import (
	"strings"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx"
)

func TestMain(m *testing.M) {
	// Initialize once per process, including when tests repeat with -count.
	initInterpreter()
	m.Run()
}

func TestRebuildSPX(t *testing.T) {
	build := func(source string) error {
		return ispx.Build(map[string][]byte{"main.spx": []byte(source)})
	}
	if err := build(`import "strings"
onStart => { println(strings.ToUpper("hello")) }
`); err != nil {
		t.Fatal(err)
	}
	// Even under Node.js, the Web interpreter only sees embedded packages.
	if err := build(`import _ "net/http"`); err == nil || !strings.Contains(err.Error(), "not found package net/http") {
		t.Fatalf("build with unavailable import: %v", err)
	}
	if err := build(`onStart => { println("rebuilt") }`); err != nil {
		t.Fatalf("rebuild after invalid import: %v", err)
	}
}
