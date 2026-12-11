// SPDX-License-Identifier: Apache-2.0

// A minimal game process using a continue-only probe. The test controls
// when it connects and when the detached game finishes over a separate socket.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"time"

	"github.com/goplus/spx/v4/internal/spxdebug"
)

func main() {
	control, err := net.Dial("tcp", os.Getenv("SPX_TEST_GAME_CONTROL"))
	check(err)
	defer control.Close()
	if len(os.Args) == 2 && os.Args[1] == "hold-output" {
		// The test keeps this connection open until it receives the engine exit.
		_, _ = io.Copy(io.Discard, control)
		return
	}
	dir, err := os.Getwd()
	check(err)
	check(json.NewEncoder(control).Encode(dir))
	var gate [1]byte
	_, err = io.ReadFull(control, gate[:])
	check(err)
	if gate[0] == 'F' {
		os.Exit(23) // The engine failed before loading the script bridge.
	}
	if os.Getenv(spxdebug.AddrEnv) == "" && os.Getenv(spxdebug.TokenEnv) == "" {
		_, err = fmt.Fprintln(os.Stdout, os.Getpid())
		check(err)
		_, err = fmt.Fprintln(os.Stderr, "plain game")
		check(err)
		_, err = io.ReadFull(control, gate[:])
		check(err)
		if gate[0] == 'F' {
			os.Exit(23)
		}
		return
	}
	wire, err := net.Dial("tcp", os.Getenv(spxdebug.AddrEnv))
	check(err)
	defer wire.Close()
	enc, dec := json.NewEncoder(wire), json.NewDecoder(wire)
	check(enc.Encode(spxdebug.Message{Type: spxdebug.Hello, Token: os.Getenv(spxdebug.TokenEnv)}))
	var msg spxdebug.Message
	check(dec.Decode(&msg))
	if msg.Type != spxdebug.Breakpoints {
		panic("missing initial breakpoints")
	}
	marker := []byte("E") // No breakpoints when the editor already detached.
	if len(msg.Breakpoints["Calf.spx"]) != 0 {
		marker[0] = 'R'
		check(enc.Encode(spxdebug.Message{Type: spxdebug.Stopped, Stop: spxdebug.Stop{Reason: "breakpoint", Frames: []spxdebug.Frame{{Source: "Calf.spx", Line: 2}}}}))
	}
	for {
		err := dec.Decode(&msg)
		if errors.Is(err, io.EOF) || err == nil && msg.Type == spxdebug.Continue {
			break
		}
		check(err)
	}
	_, err = control.Write(marker)
	check(err)
	_, err = io.ReadFull(control, gate[:])
	check(err)
	switch gate[0] {
	case 'M':
		check(enc.Encode(spxdebug.Message{Type: "unknown-event"}))
	case 'O':
		_, err = os.Stdout.WriteString("game stdout\xe7") // Truncated UTF-8 at EOF.
		check(err)
		_, err = os.Stderr.WriteString("game stderr")
		check(err)
	case 'L':
		// Confirm the adapter has seen bridge EOF while the game is alive.
		check(wire.(*net.TCPConn).CloseWrite())
		_, err = io.Copy(io.Discard, wire)
		check(err)
		_, err = control.Write(gate[:])
		check(err)
		_, err = io.ReadFull(control, gate[:])
		check(err)
	case 'R', 'Z':
		// Model an engine whose bridge disappears before the OS reports its
		// exit. Windows can also reset an open socket during os.Exit.
		check(wire.(*net.TCPConn).SetLinger(0))
		check(wire.Close())
		time.Sleep(100 * time.Millisecond)
	case 'P', 'Q':
		child := exec.Command(os.Args[0], "hold-output")
		child.Dir = os.TempDir()
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		check(child.Start())
		check(child.Process.Release())
	}
	if gate[0] == 'F' || gate[0] == 'R' || gate[0] == 'Q' {
		os.Exit(23)
	}
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
