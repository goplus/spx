// SPDX-License-Identifier: Apache-2.0

package spxdebug

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Controller retains editor breakpoints across engine restarts. Its zero value
// is ready to use. Each Serve call connects one engine to this controller.
type Controller struct {
	mu          sync.Mutex
	breakpoints map[string][]int
	active      *bridgeCommands
}

// Updates are coalesced. A pending resume always follows the latest snapshot.
type bridgeCommands struct {
	changed            chan struct{}
	breakpointsChanged bool
	resume             string
	supportsStep       bool
}

func (c *Controller) SetBreakpoints(path string, lines []int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.Equal(c.breakpoints[path], lines) {
		return
	}
	if len(lines) == 0 {
		delete(c.breakpoints, path)
	} else {
		if c.breakpoints == nil {
			c.breakpoints = make(map[string][]int)
		}
		c.breakpoints[path] = slices.Clone(lines)
	}
	if c.active != nil {
		c.active.breakpointsChanged = true
		c.active.notify()
	}
}

func (c *Controller) Resume(action string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.active == nil:
		return errors.New("the script debugger is disconnected")
	case !IsResume(action):
		return fmt.Errorf("unknown script resume command %q", action)
	case action != Continue && !c.active.supportsStep:
		return errors.New("this native runtime bridge only supports continue; reinstall the SPX CLI and runtime bridge together to enable stepping")
	case c.active.resume != "":
		return errors.New("a script resume command is already pending")
	}
	c.active.resume = action
	c.active.notify()
	return nil
}

// Serve accepts a matching native bridge, closing the listener once connected.
// The result distinguishes an engine that exited before its hello from one that
// finished running scripts. Cancellation interrupts both Accept and socket I/O.
func (c *Controller) Serve(ctx, editor context.Context, ln *net.TCPListener, token, project string, events Events) (connected bool, err error) {
	defer ln.Close()
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()
	for {
		conn, err := ln.Accept()
		if errors.Is(err, os.ErrDeadlineExceeded) && ctx.Err() == nil {
			if err := ln.SetDeadline(time.Time{}); err != nil {
				return false, err
			}
			if editor.Err() == nil {
				events.Output("console", "Still waiting for the script debugger. Continue the Go host if it is paused, or check that the native runtime bridge matches the SPX CLI.\n")
			}
			continue
		}
		if err != nil {
			return false, fmt.Errorf("waiting for the script debugger (use a matching native runtime bridge): %w", err)
		}
		connected, err := c.servePeer(ctx, editor, conn, ln, token, project, events)
		if connected || err != nil {
			return connected, err
		}
	}
}

func (c *Controller) servePeer(ctx, editor context.Context, conn net.Conn, ln net.Listener, token, project string, events Events) (bool, error) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	dec := json.NewDecoder(conn)
	var hello Message
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := dec.Decode(&hello); err != nil || hello.Type != Hello || hello.Token != token {
		return false, nil
	}
	conn.SetReadDeadline(time.Time{})
	ln.Close()
	return true, c.exchange(ctx, editor, conn, dec, project, events, hello.SupportsStep)
}

func (c *Controller) exchange(ctx, editor context.Context, conn net.Conn, dec *json.Decoder, project string, events Events, supportsStep bool) error {
	commands := &bridgeCommands{
		changed: make(chan struct{}, 1), supportsStep: supportsStep,
	}
	c.mu.Lock()
	if c.active != nil {
		c.mu.Unlock()
		return errors.New("a script debugger is already connected")
	}
	c.active = commands
	var initial map[string][]int
	if editor.Err() == nil {
		initial = c.snapshotLocked(project)
	}
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.active = nil
		c.mu.Unlock()
	}()

	// Even after an early editor disconnect the native probe needs its first
	// snapshot to finish startup. After that, EOF releases old and new probes.
	enc := json.NewEncoder(conn)
	if err := enc.Encode(Message{Type: Breakpoints, Breakpoints: initial}); err != nil {
		return err
	}
	closeOnDetach := context.AfterFunc(editor, func() { conn.Close() })
	defer closeOnDetach()
	ctx, cancel := context.WithCancel(ctx)
	written := make(chan error, 1)
	go func() {
		err := c.writeCommands(ctx, enc, project, commands)
		conn.Close() // Wake the reader on cancellation or a failed write.
		written <- err
	}()
	err := readEvents(dec, project, events)
	cancel()
	conn.Close() // Interrupt a write even if the peer never reads its commands.
	writeErr := <-written
	if errors.Is(err, net.ErrClosed) && writeErr != nil {
		return writeErr
	}
	return err
}

func (c *Controller) writeCommands(ctx context.Context, enc *json.Encoder, project string, commands *bridgeCommands) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-commands.changed:
		}
		for _, msg := range c.takeCommands(project, commands) {
			if err := enc.Encode(msg); err != nil {
				return err
			}
		}
	}
}

// Send breakpoint edits (including a cleared last breakpoint) before resume.
func (c *Controller) takeCommands(project string, commands *bridgeCommands) []Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	var batch []Message
	if commands.breakpointsChanged {
		batch = append(batch, Message{Type: Breakpoints, Breakpoints: c.snapshotLocked(project)})
		commands.breakpointsChanged = false
	}
	if commands.resume != "" {
		batch = append(batch, Message{Type: commands.resume})
		commands.resume = ""
	}
	return batch
}

func (c *Controller) snapshotLocked(project string) map[string][]int {
	points := make(map[string][]int)
	for path, lines := range c.breakpoints {
		if rel, err := filepath.Rel(project, path); err == nil && filepath.IsLocal(rel) {
			points[filepath.ToSlash(rel)] = lines
		}
	}
	return points
}

func (b *bridgeCommands) notify() {
	select {
	case b.changed <- struct{}{}:
	default:
	}
}

func readEvents(dec *json.Decoder, project string, events Events) error {
	for {
		var msg struct {
			Message
			Frame // Older bridges put the single stopped frame at the top level.
		}
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		switch msg.Type {
		case Locations:
			locations := make(map[string][]int, len(msg.Locations))
			for file, lines := range msg.Locations {
				if path, ok := sourcePath(project, file); ok {
					locations[path] = lines
				}
			}
			events.Loaded(locations)
		case Stopped:
			if len(msg.Frames) == 0 {
				if msg.Source == "" || msg.Line < 1 {
					return errors.New("script debugger stop has no frames. Rebuild the CLI and native bridge together")
				}
				msg.Frames = []Frame{msg.Frame}
			}
			for i, frame := range msg.Frames {
				path, ok := sourcePath(project, frame.Source)
				if !ok {
					return fmt.Errorf("invalid script source %q", frame.Source)
				}
				msg.Frames[i].Source = path
			}
			if msg.Reason == "" {
				msg.Reason = "breakpoint"
			}
			events.Stopped(msg.Stop)
		default:
			return fmt.Errorf("unexpected script debugger event %q", msg.Type)
		}
	}
}

func sourcePath(project, wirePath string) (string, bool) {
	path := filepath.FromSlash(wirePath)
	if !filepath.IsLocal(path) {
		return "", false
	}
	return filepath.Join(project, path), true
}
