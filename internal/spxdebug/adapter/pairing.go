// SPDX-License-Identifier: Apache-2.0

package adapter

import (
	"bufio"
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"math"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/go-dap"
)

// ServePaired serves the terminal's game to the first editor that supplies its
// one-time token in an attach request. Idle peers cannot reserve the session.
func ServePaired(ctx context.Context, listener net.Listener, token, project string, backend Backend) error {
	waiting, cancel := context.WithCancel(ctx)
	stopAccept := context.AfterFunc(ctx, func() { listener.Close() })
	defer stopAccept()
	defer listener.Close()
	var peers sync.WaitGroup
	defer peers.Wait()
	defer cancel()

	var claimed atomic.Bool
	done := make(chan error, 1)
	slots := make(chan struct{}, 8)
	for {
		conn, err := listener.Accept()
		if err != nil {
			if claimed.Load() {
				return <-done
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		peers.Go(func() {
			defer func() { <-slots }()
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(5 * time.Second))
			closePeer := context.AfterFunc(waiting, func() { conn.Close() })
			defer closePeer()
			paired := false
			err := serve(ctx, conn, conn, project, backend, func(candidate string) bool {
				if candidate == "" || subtle.ConstantTimeCompare([]byte(candidate), []byte(token)) != 1 {
					return false
				}
				if !closePeer() || !claimed.CompareAndSwap(false, true) {
					return false
				}
				paired = true
				listener.Close()
				cancel() // Release all other pending handshakes.
				conn.SetDeadline(time.Time{})
				return true
			})
			if paired {
				done <- err
			}
		})
	}
}

// VS Code learns the adapter capabilities in initialize, then sends its
// configuration in attach. Only these two messages are accepted before pairing.
func (s *session) pair(in io.Reader, claim func(string) bool) (*bufio.Reader, error) {
	limit := &io.LimitedReader{R: in, N: 64 << 10}
	r := bufio.NewReader(limit)
	first, err := dap.ReadProtocolMessage(r)
	if err != nil {
		return nil, err
	}
	init, ok := first.(*dap.InitializeRequest)
	if !ok {
		return nil, errors.New("expected initialize before pairing")
	}
	s.initialize(init)
	if !s.initialized || s.writeErr != nil {
		return nil, errors.New("could not initialize the pairing session")
	}
	next, err := dap.ReadProtocolMessage(r)
	if err != nil {
		return nil, err
	}
	if attach, ok := next.(*dap.AttachRequest); ok {
		var args struct {
			launchArguments
			PairingToken string
		}
		err = decodeArguments(attach.Arguments, &args)
		if err == nil && claim(args.PairingToken) {
			limit.N = math.MaxInt64
			s.begin(attach, args.launchArguments)
			return r, s.writeErr
		}
	}
	if err == nil {
		err = errors.New("enter the pairing code printed by spx run --debug")
	}
	if req, ok := next.(dap.RequestMessage); ok {
		s.reject(req, err.Error())
	}
	return nil, err
}
