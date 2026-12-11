// SPDX-License-Identifier: Apache-2.0

// Package debugtest drives the native probe's wire protocol in integration tests.
package debugtest

import (
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/goplus/spx/v4/internal/spxdebug"
)

const timeout = 10 * time.Second

// Peer reads probe events and sends editor commands.
type Peer struct {
	*json.Decoder
	t    *testing.T
	conn net.Conn
	enc  *json.Encoder
}

// NewPeer wraps the editor end of a test connection.
func NewPeer(t *testing.T, conn net.Conn) *Peer {
	return &Peer{t: t, conn: conn, Decoder: json.NewDecoder(conn), enc: json.NewEncoder(conn)}
}

// Listen returns the probe environment and accepts its hello when the test is ready.
func Listen(t *testing.T) (env []string, accept func(initial spxdebug.Message) *Peer) {
	t.Helper()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	const token = "test"
	env = []string{spxdebug.AddrEnv + "=" + ln.Addr().String(), spxdebug.TokenEnv + "=" + token}
	return env, func(initial spxdebug.Message) *Peer {
		t.Helper()
		ln.SetDeadline(time.Now().Add(timeout))
		conn, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		peer := NewPeer(t, conn)
		if hello := peer.Read(spxdebug.Hello); hello.Token != token || !hello.SupportsStep {
			t.Fatalf("invalid debugger hello: %+v", hello)
		}
		peer.Send(initial)
		return peer
	}
}

func (p *Peer) Read(kind string) spxdebug.Message {
	p.t.Helper()
	p.conn.SetReadDeadline(time.Now().Add(timeout))
	var msg spxdebug.Message
	if err := p.Decode(&msg); err != nil || msg.Type != kind {
		p.t.Fatalf("waiting for %s: got %s, %v", kind, msg.Type, err)
	}
	return msg
}

func (p *Peer) Send(msg spxdebug.Message) {
	p.t.Helper()
	p.conn.SetWriteDeadline(time.Now().Add(timeout))
	if err := p.enc.Encode(msg); err != nil {
		p.t.Fatal(err)
	}
}
