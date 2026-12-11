// SPDX-License-Identifier: Apache-2.0

package command

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/spxdebug/adapter"
)

type hostSocketEvents struct {
	quietGameEvents
	socket string
}

func (e *hostSocketEvents) ProcessStarted(_ string, _ int, socket string) { e.socket = socket }

func TestSupervisedEngineHandoff(t *testing.T) {
	// Use a private installation so the helper lookup follows the normal CLI path.
	const child = "SPX_TEST_INSTALLED_SUPERVISOR"
	if os.Getenv(child) == "" {
		cli := filepath.Join(t.TempDir(), "spx")
		if err := fileutil.CopyFile(os.Args[0], cli); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), cli, "-test.run=^TestSupervisedEngineHandoff$")
		cmd.Env = append(os.Environ(), child+"=1")
		if f := flag.Lookup("test.gocoverdir"); f != nil && f.Value.String() != "" {
			cmd.Args = append(cmd.Args, "-test.gocoverdir="+f.Value.String())
			cmd.Env = append(cmd.Env, "GOCOVERDIR="+f.Value.String())
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("installed helper: %v\n%s", err, out)
		}
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	helper := filepath.Join(filepath.Dir(os.Args[0]), "spxgodebug")
	if err := os.Symlink("spxgodebug", helper); err != nil {
		t.Fatal(err)
	}
	if _, _, err := startDebugEngine(exec.CommandContext(ctx, "/bin/true")); !errors.Is(err, syscall.ELOOP) {
		t.Fatalf("broken supervisor installation: %v", err)
	}
	if err := os.Remove(helper); err != nil {
		t.Fatal(err)
	}
	const script = `#!/bin/sh
test "$1" = "--supervise" || exit 5
printf '%s\n' "$2"
shift 2
"$@" 3>&- &
engine=$!
printf '%s\n' "$engine" >&3
exec 3>&-
wait "$engine"
`
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	game := exec.CommandContext(ctx, "/bin/sh", "-c", `printf '%s\n' "$1" >&2; exit 17`, "game", "argument with spaces")
	game.Stdout, game.Stderr = &output, &output
	pid, socket, err := startDebugEngine(game)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(socket)
	defer os.RemoveAll(dir)
	var exited *exec.ExitError
	if err := game.Wait(); !errors.As(err, &exited) || exited.ExitCode() != 17 {
		t.Fatalf("game exit = %v", err)
	}
	if pid <= 0 || pid == game.Process.Pid {
		t.Fatalf("game PID %d, helper PID %d", pid, game.Process.Pid)
	}
	if got := strings.Split(strings.TrimSpace(output.String()), "\n"); len(got) != 2 || got[0] != socket || got[1] != "argument with spaces" {
		t.Fatalf("unexpected socket, arguments or redirected output: %q", output.String())
	}
	info, err := os.Stat(dir)
	if err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("private socket directory: %v, %v", info, err)
	}

	t.Run("failed game releases its host socket directory", func(t *testing.T) {
		const version = "test-supervised-session"
		names, err := launchpack.RuntimeNamesFor(version, runtime.GOOS, runtime.GOARCH)
		if err != nil {
			t.Fatal(err)
		}
		install := filepath.Dir(helper)
		for _, name := range []string{names.Pack, names.Bridge} {
			writeCommandTestFile(t, filepath.Join(install, name), "fixture")
		}
		if err := os.WriteFile(filepath.Join(install, names.Engine), []byte("#!/bin/sh\nexit 17\n"), 0700); err != nil {
			t.Fatal(err)
		}
		project := t.TempDir()
		mustWriteAssetIndex(t, project)
		events := new(hostSocketEvents)
		session := debugSession{cmd: &CmdTool{Version: version}}
		err = session.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: "launch", Project: project}, events)
		if code := adapter.ExitCode(err); code != 17 || !filepath.IsAbs(events.socket) {
			t.Fatalf("supervised game exit = %d (%v), host socket = %q", code, err, events.socket)
		}
		if _, err := os.Stat(filepath.Dir(events.socket)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("host socket directory survived game exit: %v", err)
		}
	})
}

func TestSupervisedEngineRejectsBadHandoff(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ name, report string }{
		{"missing helper", ""}, {"missing PID", "exit 0"}, {"bad PID", "echo 0 >&3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			helper := filepath.Join(dir, tc.name)
			if tc.report != "" {
				if err := os.WriteFile(helper, []byte("#!/bin/sh\n"+tc.report+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			game := exec.CommandContext(t.Context(), "/bin/true")
			pid, socket, err := startSupervisedEngine(game, helper)
			if err == nil || pid != 0 || socket != "" {
				t.Fatalf("invalid handoff returned (%d, %q, %v)", pid, socket, err)
			}
			if tc.report == "" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
			} else if !strings.Contains(err.Error(), "invalid PID") || game.ProcessState == nil {
				t.Fatalf("supervisor not reaped or missing diagnostic: %v, %v", game.ProcessState, err)
			}
			if _, err := os.Stat(filepath.Dir(game.Args[2])); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("socket directory survived failed handoff: %v", err)
			}
		})
	}
}

func TestSupervisorReceivesInterrupt(t *testing.T) {
	helper := filepath.Join(t.TempDir(), "spxgodebug")
	// Remain blocked in a shell builtin so the trap runs on the first signal.
	const script = `#!/bin/sh
trap 'exit 19' INT
echo $$ >&3
exec 3>&-
read ignored
`
	if err := os.WriteFile(helper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	engine := exec.CommandContext(ctx, "/bin/true")
	engine.Stdin = r
	_, socket, err := startSupervisedEngine(engine, helper)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(socket))
	cancel()
	var exit *exec.ExitError
	if err := engine.Wait(); !errors.As(err, &exit) || exit.ExitCode() != 19 {
		t.Fatalf("supervisor did not exit from its interrupt handler: %v", err)
	}
}
