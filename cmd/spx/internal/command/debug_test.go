// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug"
	"github.com/goplus/spx/v4/internal/spxdebug/adapter"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

func TestDebugSessionRequiresMatchingRequest(t *testing.T) {
	for _, tt := range []struct {
		mode     string
		terminal bool
		want     string
	}{
		{"launch", true, "use an attach request"},
		{"attach", false, "use a launch request"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			s := &debugSession{cmd: &CmdTool{Args: ExtraArgs{ScriptDebug: tt.terminal}}}
			err := s.Run(t.Context(), t.Context(), adapter.RunConfig{Mode: tt.mode, Project: t.TempDir()}, nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Run = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestMissingProjectRejectsDAPStart(t *testing.T) {
	for _, mode := range []string{"launch", "attach"} {
		t.Run(mode, func(t *testing.T) {
			missing := filepath.Join(t.TempDir(), "missing")
			project := missing + filepath.FromSlash("/..")
			backend := &debugSession{cmd: &CmdTool{TargetDir: project, Args: ExtraArgs{ScriptDebug: mode == "attach"}}}
			server, editor := net.Pipe()
			defer editor.Close()
			editor.SetDeadline(time.Now().Add(5 * time.Second))
			done := make(chan error, 1)
			go func() { done <- adapter.Serve(t.Context(), server, server, project, backend) }()
			client := debugtest.NewDAPClient(t, editor, editor)
			client.Send("initialize", nil)
			_ = client.ReadSuccess().(*dap.InitializeResponse)
			for _, command := range []string{mode, "restart"} {
				start := client.Send(command, nil)
				if command == mode {
					_ = client.ReadSuccess().(*dap.InitializedEvent)
					client.Send("configurationDone", nil)
					_ = client.ReadSuccess().(*dap.ConfigurationDoneResponse)
				}
				res := client.ReadMessage().(dap.ResponseMessage).GetResponse()
				if res.RequestSeq != start || res.Command != command || res.Success || !strings.Contains(res.Message, missing) {
					t.Fatalf("startup response = %+v", res)
				}
				if diagnostic := client.ReadSuccess().(*dap.OutputEvent).Body; diagnostic.Category != "stderr" || !strings.Contains(diagnostic.Output, missing) {
					t.Fatalf("startup diagnostic = %+v", diagnostic)
				}
				if code := client.ReadSuccess().(*dap.ExitedEvent).Body.ExitCode; code != 1 {
					t.Fatalf("DAP exit code = %d, want 1", code)
				}
				_ = client.ReadSuccess().(*dap.TerminatedEvent)
			}
			client.Send("disconnect", nil)
			_ = client.ReadSuccess().(*dap.DisconnectResponse)
			if err := <-done; (err != nil) != (mode == "attach") {
				t.Fatalf("terminal result = %v", err)
			}
		})
	}
}

func TestDebugExitError(t *testing.T) {
	malformed := errors.New("unexpected script debugger event")
	if err := debugExitError(true, malformed, nil); !errors.Is(err, malformed) {
		t.Fatalf("successful process exit hid wire error: %v", err)
	}
	exitErr := errors.New("engine failed")
	if err := debugExitError(true, malformed, exitErr); !errors.Is(err, malformed) || !errors.Is(err, exitErr) {
		t.Fatalf("wire and engine failed together: %v", err)
	}
	if err := debugExitError(true, net.ErrClosed, exitErr); !errors.Is(err, exitErr) {
		t.Fatalf("socket cleanup hid engine exit: %v", err)
	}
	if err := debugExitError(false, net.ErrClosed, nil); err == nil || !strings.Contains(err.Error(), "before connecting") {
		t.Fatalf("missing bridge diagnostic: %v", err)
	}
}

type recordedDebugOutput struct {
	spxdebug.Events
	text string
}

func (r *recordedDebugOutput) Output(category, s string) { r.text += category + ": " + s }

func TestDebugOutputAfterDetach(t *testing.T) {
	events := new(recordedDebugOutput)
	ctx, detach := context.WithCancel(t.Context())
	defer detach()
	w := newDebugOutput(events, ctx, "stderr")
	for _, chunk := range []string{"one\xe7", "\x8c", "\xab\xf0"} {
		if n, err := io.WriteString(w, chunk); n != len(chunk) || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	detach()
	if n, err := io.WriteString(w, "two"); n != 3 || err != nil {
		t.Fatalf("Write after detach = %d, %v", n, err)
	}
	if err := w.Close(); err != nil || events.text != "stderr: onestderr: 猫" {
		t.Fatalf("Close = %v, editor output = %q", err, events.text)
	}
}
