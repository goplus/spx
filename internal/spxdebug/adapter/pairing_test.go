// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"bytes"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/google/go-dap"
	"github.com/goplus/spx/v4/internal/spxdebug/debugtest"
)

func TestPairingRequiresInitialize(t *testing.T) {
	for _, tc := range []struct {
		name, command, want string
		args                any
	}{
		{"disconnected before initialize", "", "EOF", nil},
		{"attach before initialize", "attach", "expected initialize", map[string]string{"pairingToken": "test-code"}},
		{"unsupported path format", "initialize", "could not initialize", map[string]string{"pathFormat": "uri"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in bytes.Buffer
			if tc.command != "" {
				debugtest.NewDAPClient(t, &in, nil).Send(tc.command, tc.args)
			}
			err := serve(t.Context(), &in, io.Discard, t.TempDir(), nil, func(string) bool {
				t.Fatal("claimed a session before initialization")
				return false
			})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("pairing returned %v, want %q", err, tc.want)
			}
		})
	}
}

func TestFullPairingListener(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	root := t.TempDir()
	done := make(chan error, 1)
	go func() { done <- ServePaired(t.Context(), ln, "test-code", root, nil) }()
	dial := func() net.Conn {
		t.Helper()
		c, err := net.DialTimeout("tcp4", ln.Addr().String(), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		if err := c.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// Each initialize reply confirms the editor owns a handshake slot.
	// The ninth connection closes while those eight can still pair.
	var waiting []*debugtest.DAPClient
	for range 8 {
		c := dial()
		peer := debugtest.NewDAPClient(t, c, c)
		peer.Send("initialize", nil)
		_ = peer.ReadSuccess().(*dap.InitializeResponse)
		waiting = append(waiting, peer)
	}
	if _, err := dial().Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("extra connection read: got %v, want EOF", err)
	}
	winner := waiting[0]
	winner.Send("attach", map[string]string{"pairingToken": "test-code"})
	_ = winner.ReadSuccess().(*dap.InitializedEvent)
	for _, peer := range waiting[1:] {
		if _, err := peer.ReadByte(); err != io.EOF {
			t.Fatalf("pending editor after pairing: got %v, want EOF", err)
		}
	}
	winner.Send("disconnect", nil)
	_ = winner.ReadMessage().(*dap.ErrorResponse) // attach was awaiting configuration
	_ = winner.ReadSuccess().(*dap.DisconnectResponse)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
