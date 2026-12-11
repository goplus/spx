// SPDX-License-Identifier: Apache-2.0

package debugtest

import (
	"bufio"
	"encoding/json"
	"io"
	"testing"

	"github.com/google/go-dap"
)

// DAPClient exchanges framed requests, responses and events with a debug adapter.
type DAPClient struct {
	*bufio.Reader
	t   *testing.T
	out io.Writer
	seq int
}

func NewDAPClient(t *testing.T, requests io.Writer, responses io.Reader) *DAPClient {
	return &DAPClient{Reader: bufio.NewReader(responses), t: t, out: requests}
}

func (c *DAPClient) Send(command string, args any) int {
	c.t.Helper()
	c.seq++
	data, err := json.Marshal(map[string]any{"seq": c.seq, "type": "request", "command": command, "arguments": args})
	if err != nil {
		c.t.Fatal(err)
	}
	if err := dap.WriteBaseMessage(c.out, data); err != nil {
		c.t.Fatal(err)
	}
	return c.seq
}

// ReadMessage also accepts failed responses so callers can check their diagnostics.
func (c *DAPClient) ReadMessage() dap.Message {
	c.t.Helper()
	msg, err := dap.ReadProtocolMessage(c.Reader)
	if err != nil {
		c.t.Fatal(err)
	}
	return msg
}

func (c *DAPClient) ReadSuccess() dap.Message {
	c.t.Helper()
	msg := c.ReadMessage()
	if r, ok := msg.(dap.ResponseMessage); ok && !r.GetResponse().Success {
		c.t.Fatal(r.GetResponse().Message)
	}
	return msg
}
