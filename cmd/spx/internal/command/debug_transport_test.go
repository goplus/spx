// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin || windows

package command

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

func TestDebugSignalContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("cannot send a POSIX SIGTERM to the test process")
	}
	// Keep a missing subscription from terminating the test runner.
	guard := make(chan os.Signal, 1)
	signal.Notify(guard, syscall.SIGTERM)
	defer signal.Stop(guard)
	ctx, stop := debugSignalContext()
	defer stop()
	process, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	defer process.Release()
	if err := process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the adapter did not cancel its engine context on SIGTERM")
	}
}

func TestDebugStdio(t *testing.T) {
	in, requests, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer requests.Close()
	responses, out, err := os.Pipe()
	if err != nil {
		in.Close()
		t.Fatal(err)
	}
	defer responses.Close()

	stdin, stdout := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = in, out
	defer func() { os.Stdin, os.Stdout = stdin, stdout }()
	client := debugtest.NewDAPClient(t, requests, responses)
	seq := client.Send("disconnect", nil)
	if err := (&CmdTool{Args: ExtraArgs{Path: t.TempDir()}}).runDebugAdapter(); err != nil {
		t.Fatal(err)
	}
	if res := client.ReadSuccess().(*dap.DisconnectResponse); res.RequestSeq != seq {
		t.Fatalf("disconnect reply = %+v", res)
	}
}

func TestDebugAttach(t *testing.T) {
	occupied, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	cmd := CmdTool{Args: ExtraArgs{ScriptDebug: true, DebugPort: occupied.Addr().(*net.TCPAddr).Port}}
	if err := cmd.runDebugAdapter(); err == nil {
		t.Fatal("opened a second listener on the occupied debug port")
	}
	cmd.Args.DebugPort = 0
	t.Run("cannot write pairing code", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		reader, status := io.Pipe()
		reader.Close()
		defer status.Close()
		if err := cmd.serveDebugAttach(ctx, status); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("pairing code write failure: %v", err)
		}
	})
	for _, action := range []string{"pair and disconnect", "cancel listener", "cancel during pairing"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			r, w := io.Pipe()
			defer r.Close()
			defer w.Close()
			done := make(chan error, 1)
			go func() {
				err := cmd.serveDebugAttach(ctx, w)
				w.CloseWithError(err)
				done <- err
			}()
			status := bufio.NewReader(r)
			line, err := status.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			var addr string
			if _, err := fmt.Sscanf(line, "Waiting for an SPX debugger at %s", &addr); err != nil {
				t.Fatal(line, err)
			}
			code, err := status.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			port, token, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(code), "Pairing code: "), "/")
			if !ok || token == "" || addr != net.JoinHostPort("127.0.0.1", port) {
				t.Fatal("missing pairing code for the listening port")
			}
			dial := func() *debugtest.DAPClient {
				t.Helper()
				conn, err := net.DialTimeout("tcp4", addr, 3*time.Second)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { conn.Close() })
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				client := debugtest.NewDAPClient(t, conn, conn)
				client.Send("initialize", nil)
				_ = client.ReadSuccess().(*dap.InitializeResponse)
				return client
			}
			if action != "cancel listener" {
				_ = dial() // An initialized editor without a credential still has no claim.
			}
			if action != "pair and disconnect" {
				cancel()
				if err := <-done; !errors.Is(err, net.ErrClosed) {
					t.Fatalf("canceled attach = %v", err)
				}
				return
			}
			for _, req := range []struct {
				command string
				args    any
				want    string
			}{
				{"setBreakpoints", nil, "pairing code"},
				{"attach", nil, "pairing code"},
				{"attach", map[string]string{"pairingToken": "wrong"}, "pairing code"},
				{"attach", map[string]string{"pairingToken": token, "headless": "true"}, "headless"},
			} {
				client := dial()
				client.Send(req.command, req.args)
				if res := client.ReadMessage().(dap.ResponseMessage).GetResponse(); res.Success || !strings.Contains(strings.ToLower(res.Message), req.want) {
					t.Fatalf("pairing rejection = %+v", res)
				}
			}
			client := dial()
			client.Send("attach", map[string]string{"pairingToken": token})
			_ = client.ReadSuccess().(*dap.InitializedEvent)
			if other, err := net.DialTimeout("tcp4", addr, time.Second); err == nil {
				other.Close()
				t.Fatal("paired listener accepted another editor")
			}
			seq := client.Send("disconnect", nil)
			_ = client.ReadMessage().(*dap.ErrorResponse) // The pending attach never started its game.
			if res := client.ReadSuccess().(*dap.DisconnectResponse); res.RequestSeq != seq {
				t.Fatalf("disconnect reply = %+v", res)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}
