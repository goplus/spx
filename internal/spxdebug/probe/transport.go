// SPDX-License-Identifier: Apache-2.0

package probe

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/goplus/spx/v4/internal/spxdebug"
)

const transportTimeout = 5 * time.Second

// Connect returns nil when the game was launched without an editor.
func Connect(env []string) (*Client, error) {
	var addr, token string
	for _, entry := range env {
		k, v, _ := strings.Cut(entry, "=")
		switch k {
		case spxdebug.AddrEnv:
			addr = v
		case spxdebug.TokenEnv:
			token = v
		}
	}
	if addr == "" && token == "" {
		return nil, nil
	}
	address, err := netip.ParseAddrPort(addr)
	if err != nil || !address.Addr().IsLoopback() || token == "" {
		return nil, fmt.Errorf("script debugger needs a loopback address and a session token")
	}
	conn, err := net.DialTimeout("tcp", address.String(), transportTimeout)
	if err != nil {
		return nil, err
	}
	return handshake(conn, token)
}

func handshake(conn net.Conn, token string) (*Client, error) {
	c, err := exchangeHello(conn, token)
	var op *net.OpError
	if errors.Is(err, io.EOF) || errors.As(err, &op) && !op.Timeout() {
		// The Go host can pause at handshake entry until the controller
		// closes this unauthenticated socket. Retry once after it resumes.
		peer := conn.RemoteAddr()
		retry, dialErr := net.DialTimeout(peer.Network(), peer.String(), transportTimeout)
		if dialErr != nil {
			return nil, errors.Join(err, dialErr)
		}
		return exchangeHello(retry, token)
	}
	return c, err
}

func exchangeHello(conn net.Conn, token string) (*Client, error) {
	c := &Client{conn: conn, enc: json.NewEncoder(conn)}
	if err := c.send(spxdebug.Message{Type: spxdebug.Hello, Token: token, SupportsStep: true}, nil); err != nil {
		return nil, err
	}
	// Wait for the initial snapshot so a short script cannot run past its
	// first breakpoint while the editor is configuring the target.
	dec := json.NewDecoder(conn)
	var initial spxdebug.Message
	_ = conn.SetReadDeadline(time.Now().Add(transportTimeout))
	if err := dec.Decode(&initial); err != nil {
		c.Close()
		return nil, fmt.Errorf("script debugger handshake: %w", err)
	}
	if initial.Type != spxdebug.Breakpoints {
		c.Close()
		return nil, fmt.Errorf("script debugger: expected initial breakpoints, received %q", initial.Type)
	}
	_ = conn.SetReadDeadline(time.Time{}) // The editor can pause a script indefinitely.
	c.breakpoints = breakpointSet(initial.Breakpoints)
	go c.readCommands(dec)
	return c, nil
}

func (c *Client) send(msg spxdebug.Message, p *pause) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	if c.closed || p != nil && p != c.paused {
		c.mu.Unlock()
		return nil
	}
	// Binding publishes locations synchronously. An unresponsive local adapter
	// must not hold the interpreter's build lock indefinitely.
	_ = c.conn.SetWriteDeadline(time.Now().Add(transportTimeout))
	c.mu.Unlock()
	err := c.enc.Encode(msg)
	if err != nil {
		c.Close()
	}
	return err
}

// Index a breakpoint snapshot once; each executed source line uses one lookup.
func breakpointSet(points map[string][]int) map[location]bool {
	set := make(map[location]bool)
	for file, lines := range points {
		for _, line := range lines {
			set[location{file, line}] = true
		}
	}
	return set
}

func (c *Client) readCommands(dec *json.Decoder) {
	defer c.Close()
	for {
		var msg spxdebug.Message
		if dec.Decode(&msg) != nil {
			return
		}
		c.mu.Lock()
		switch {
		case msg.Type == spxdebug.Breakpoints:
			c.breakpoints = breakpointSet(msg.Breakpoints)
		case spxdebug.IsResume(msg.Type):
			c.resumeLocked(msg.Type)
		}
		c.mu.Unlock()
	}
}
