// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-delve/delve/pkg/proc"
)

func TestAttachWaitsForBridge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		err := serve(os.Getpid(), stdio{Reader: strings.NewReader(""), Writer: io.Discard})
		if elapsed := time.Since(start); !errors.Is(err, errNotLoaded) || elapsed != 15*time.Second {
			t.Fatalf("waiting for an unloaded bridge took %v: %v", elapsed, err)
		}
	})
}

func TestBridgeSymbols(t *testing.T) {
	dir := t.TempDir()
	binary := proc.NewBinaryInfo(runtime.GOOS, runtime.GOARCH, true)
	t.Cleanup(func() { binary.Close() })
	// Delve requires an executable as its first image, before any libraries.
	if err := binary.LoadBinaryInfo(buildGoHost(t), 0x100000000, nil); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join("..", "..", "tools", "vscode-spx-debug", "test", "testdata", "bridge.go")
	build := func(name, flags string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		cmd := exec.CommandContext(t.Context(), "go", "build", "-buildmode=c-shared", "-ldflags="+flags, "-o", path, fixture)
		runTestCommand(t, cmd)
		return path
	}
	bridge := build("bridge", "-w=false -compressdwarf=false")
	if err := loadGoImage(binary, bridge, 0x200000000); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(dir, "linked-bridge")
	if err := os.Symlink(bridge, alias); err != nil {
		t.Fatal(err)
	}
	// Both a repeated attach and an editor alias must reuse the mapped image.
	for _, path := range []string{bridge, alias} {
		if err := loadGoImage(binary, path, 0x200000000); err != nil || len(binary.Images) != 2 {
			t.Fatalf("reuse %s: %v, images %d", path, err, len(binary.Images))
		}
	}
	stripped := build(bridgeName, "-s -w")
	if err := loadGoImage(binary, stripped, 0x300000000); err == nil {
		t.Fatal("accepted a stripped Go bridge")
	}
	if os.Getenv("SPX_TEST_GO_HOST") == "1" {
		t.Run("detach from a stripped host", func(t *testing.T) { checkStrippedAttach(t, fixture, stripped) })
	}
	broken := filepath.Join(dir, "broken")
	if err := loadGoImage(binary, broken, 0); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing bridge: %v", err)
	}
	if err := os.WriteFile(broken, []byte("not a native image"), 0600); err != nil {
		t.Fatal(err)
	}
	// Delve caches image load errors. Both attempts must report the failure.
	for range 2 {
		if err := loadGoImage(binary, broken, 0); err == nil {
			t.Fatal("accepted an unreadable bridge")
		}
	}
	// A C library can have valid DWARF without containing any Go functions.
	cBridge := filepath.Join(dir, "native")
	buildMarkerLibrary(t, cBridge, "-g")
	if err := loadGoImage(binary, cBridge, 0x400000000); err == nil {
		t.Fatal("accepted a C bridge as Go DWARF")
	}
}

func checkStrippedAttach(t *testing.T, fixture, bridge string) {
	t.Helper()
	dir := t.TempDir()
	host := filepath.Join(dir, "host")
	cc := exec.CommandContext(t.Context(), "cc", "-g0", filepath.Join(filepath.Dir(fixture), "host.c"), "-ldl", "-o", host)
	runTestCommand(t, cc)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	engine := exec.CommandContext(ctx, host, bridge)
	engine.Dir = dir
	startTestHost(t, engine)
	err := serve(engine.Process.Pid, stdio{Reader: strings.NewReader(""), Writer: io.Discard})
	realBridge, pathErr := filepath.EvalSymlinks(bridge)
	if pathErr != nil {
		t.Fatal(pathErr)
	}
	if err == nil || !strings.Contains(err.Error(), realBridge) || !strings.Contains(err.Error(), "SPX_GO_DEBUG=1 make install") {
		t.Fatalf("attach diagnostic: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "quit"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := engine.Wait(); err != nil {
		t.Fatalf("host did not resume after rejected attach: %v", err)
	}
}
