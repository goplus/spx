// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func runTestCommand(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", cmd, err, out)
	}
}

func buildMarkerLibrary(t *testing.T, path string, flags ...string) {
	t.Helper()
	link := "-dynamiclib"
	if runtime.GOOS == "linux" {
		link = "-shared"
	}
	cmd := exec.CommandContext(t.Context(), "cc", append([]string{link, "-fPIC", "-x", "c", "-", "-o", path}, flags...)...)
	cmd.Stdin = strings.NewReader("void marker(void) {}")
	runTestCommand(t, cmd)
}

// Both native fixtures announce readiness before the test inspects their mappings.
func startTestHost(t *testing.T, cmd *exec.Cmd) *bufio.Reader {
	t.Helper()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	})
	r := bufio.NewReader(out)
	if line, err := r.ReadString('\n'); line != "ready\n" || err != nil {
		t.Fatalf("fixture startup: %q, %v", line, err)
	}
	return r
}

func TestFindBridge(t *testing.T) {
	// Compare the kernel's mapping with the dynamic loader's own address.
	dir, err := os.MkdirTemp(t.TempDir(), "engine with spaces")
	if err != nil {
		t.Fatal(err)
	}
	ext := ".dylib"
	var flags []string
	if runtime.GOOS == "linux" {
		// A nonzero ELF virtual address distinguishes the load bias Delve
		// expects from the address of the ELF header in memory.
		ext, flags = ".so", []string{"-Wl,-Ttext-segment=0x2000000"}
	}
	image := filepath.Join(dir, "gdspx-"+runtime.GOOS+"-"+runtime.GOARCH+ext)
	buildMarkerLibrary(t, image, flags...)
	host := filepath.Join(dir, "engine")
	cc := exec.CommandContext(t.Context(), "cc", "-x", "c", "-", "-o", host, "-ldl")
	cc.Stdin = strings.NewReader(`#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdio.h>
#ifdef __linux__
#include <link.h>
#endif
int main(int argc, char **argv) {
    puts("ready");
    fflush(stdout);
    if (getchar() == EOF) return 1;
    void *lib = dlopen(argv[1], RTLD_NOW);
#ifdef __linux__
    struct link_map *map;
    if (!lib || dlinfo(lib, RTLD_DI_LINKMAP, &map)) return 1;
    printf("0x%lx\n", (unsigned long)map->l_addr);
#else
    Dl_info info;
    if (!lib || !dladdr(dlsym(lib, "marker"), &info)) return 1;
    printf("%p\n", info.dli_fbase);
#endif
    fflush(stdout);
    getchar();
    return 0;
}`)
	runTestCommand(t, cc)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	engine := exec.CommandContext(ctx, host, image)
	in, err := engine.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	r := startTestHost(t, engine)
	defer func() { in.Close(); engine.Wait() }()
	if _, _, err := findBridge(engine.Process.Pid); !errors.Is(err, errNotLoaded) {
		t.Fatalf("before dlopen: %v", err)
	}
	if _, err := fmt.Fprint(in, "x"); err != nil {
		t.Fatal(err)
	}
	var base uint64
	if _, err := fmt.Fscanf(r, "0x%x\n", &base); err != nil {
		t.Fatal(err)
	}
	path, address, err := findBridge(engine.Process.Pid)
	resolved, _ := filepath.EvalSymlinks(image)
	if err != nil || path != resolved || address != base {
		t.Fatalf("got (%q, %#x, %v), want (%q, %#x)", path, address, err, resolved, base)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

var (
	goHostPath     string
	goHostBuild    sync.Once
	goHostBuildErr error
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "spxgodebug-test-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	goHostPath = filepath.Join(dir, "spxgodebug")
	m.Run()
}

func buildGoHost(t *testing.T) string {
	t.Helper()
	goHostBuild.Do(func() {
		args := []string{goHostPath}
		if mode := testing.CoverMode(); mode != "" {
			// go test collects the child process counters from its GOCOVERDIR.
			args = append(args, "-covermode="+mode)
		}
		cmd := exec.CommandContext(t.Context(), "./build.sh", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			goHostBuildErr = fmt.Errorf("building helper: %w\n%s", err, out)
		}
	})
	if goHostBuildErr != nil {
		t.Fatal(goHostBuildErr)
	}
	return goHostPath
}

func TestGoHostCommand(t *testing.T) {
	helper := buildGoHost(t)
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{nil, 2, "usage: spxgodebug <engine-pid>"},
		{[]string{"0"}, 2, "invalid SPX engine PID"},
		{[]string{"main"}, 2, "invalid SPX engine PID"},
		{[]string{"2147483648"}, 2, "invalid SPX engine PID"},
		// Both kernels reserve PIDs well below the largest signed 32-bit value.
		{[]string{"2147483647"}, 1, "spxgodebug:"},
		{[]string{"--supervise"}, 2, "supervis"},
	} {
		cmd := exec.CommandContext(t.Context(), helper, tc.args...)
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code || !strings.Contains(string(out), tc.want) {
			t.Errorf("spxgodebug %v: %v, %q", tc.args, err, out)
		}
	}
}

// The native CI runners permit debugger attachment. Sandboxed unit-test
// environments can still check the loader's path and address independently.
func TestHostGoDAP(t *testing.T) {
	if os.Getenv("SPX_TEST_GO_HOST") != "1" {
		t.Skip("set SPX_TEST_GO_HOST=1 to exercise native debugger attachment")
	}
	helper := buildGoHost(t)
	driver := filepath.Join("..", "..", "tools", "vscode-spx-debug", "test", "host_dap.py")
	cmd := exec.CommandContext(t.Context(), "python3", driver, helper)
	runTestCommand(t, cmd)
}
