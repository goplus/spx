// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/google/go-dap"
)

const disconnectGrace = 2 * time.Second

// DAP clients may send implementation-specific requests. Preserve their
// sequence and command so the session can reject them and keep reading.
type incoming struct {
	request           dap.RequestMessage
	terminateDebuggee *bool
	err               error
}

func (s *session) send(m dap.Message) {
	if s.writeErr == nil {
		s.writeErr = s.write(m)
	}
}

func (s *session) respond(req dap.RequestMessage, res dap.ResponseMessage) {
	s.seq++
	r := res.GetResponse()
	r.ProtocolMessage = dap.ProtocolMessage{Type: "response", Seq: s.seq}
	r.RequestSeq, r.Command, r.Success = req.GetSeq(), req.GetRequest().Command, r.Message == ""
	s.send(res)
}

func (s *session) reject(req dap.RequestMessage, reason string) {
	s.respond(req, &dap.ErrorResponse{Response: dap.Response{Message: reason}})
}

func (s *session) event(name string, ev dap.EventMessage) {
	s.seq++
	*ev.GetEvent() = dap.Event{ProtocolMessage: dap.ProtocolMessage{Type: "event", Seq: s.seq}, Event: name}
	s.send(ev)
}

func outputEvent(category, text string) *dap.OutputEvent {
	return &dap.OutputEvent{Body: dap.OutputEventBody{Category: category, Output: text}}
}

func readRequests(ctx context.Context, cancel context.CancelCauseFunc, in io.Reader, requests chan<- incoming) {
	r := bufio.NewReader(in)
	for ctx.Err() == nil {
		data, err := dap.ReadBaseMessage(r)
		var msg dap.Message
		if err == nil {
			msg, err = dap.DecodeProtocolMessage(data)
		}
		var unknown *dap.DecodeProtocolMessageFieldError
		if errors.As(err, &unknown) && unknown.SubType == "Request" && unknown.FieldName == "command" {
			msg = &dap.Request{ProtocolMessage: dap.ProtocolMessage{Type: "request", Seq: unknown.Seq}, Command: unknown.FieldValue}
			err = nil
		}
		req, ok := msg.(dap.RequestMessage)
		if err == nil && !ok {
			continue
		}
		input := incoming{request: req, err: err}
		if _, ok := req.(*dap.DisconnectRequest); ok {
			// go-dap stores this optional argument as a bool. Preserve an
			// explicit false so launch and attach can have different defaults.
			var d struct {
				Arguments struct{ TerminateDebuggee *bool }
			}
			if err := json.Unmarshal(data, &d); err != nil {
				input.err = err
			}
			input.terminateDebuggee = d.Arguments.TerminateDebuggee
		}
		if input.err != nil {
			// A half-closed input still permits the editor to read the last
			// response. Bound the wait if it leaves its output unread as well.
			defer cancelAfterGrace(cancel, input.err).Stop()
		}
		select {
		case requests <- input:
		case <-ctx.Done():
			return
		}
		if input.err != nil {
			return
		}
	}
}

// An inherited stdout pipe may use blocking OS writes that Close cannot wake.
// The session waits for each write and stops sending on the first error.
func messageWriter(ctx context.Context, out io.Writer) (func(dap.Message) error, func()) {
	messages := make(chan dap.Message)
	written := make(chan error, 1)
	go func() {
		for msg := range messages {
			written <- dap.WriteProtocolMessage(out, msg)
		}
	}()
	write := func(msg dap.Message) error {
		messages <- msg
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-written:
			return err
		}
	}
	return write, func() { close(messages) }
}

func cancelAfterGrace(cancel context.CancelCauseFunc, cause error) *time.Timer {
	return time.AfterFunc(disconnectGrace, func() { cancel(cause) })
}
