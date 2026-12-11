// SPDX-License-Identifier: Apache-2.0

//go:build linux || darwin

// spxgodebug serves Delve's DAP over stdio for the Go library in an SPX engine.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/go-delve/delve/pkg/proc"
	"github.com/go-delve/delve/service"
	"github.com/go-delve/delve/service/dap"
	"github.com/go-delve/delve/service/debugger"
)

var errNotLoaded = errors.New("engine has not loaded the SPX Go bridge")

type stdio struct {
	io.Reader
	io.Writer
}

func (stdio) Close() error { return nil }

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "--supervise" {
		code, err := supervise(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, "spxgodebug:", err)
		}
		os.Exit(code)
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: spxgodebug <engine-pid>")
		os.Exit(2)
	}
	pid, err := strconv.ParseInt(os.Args[1], 10, 32)
	if err != nil || pid <= 0 {
		fmt.Fprintln(os.Stderr, "invalid SPX engine PID")
		os.Exit(2)
	}
	if err := serve(int(pid), stdio{os.Stdin, os.Stdout}); err != nil {
		fmt.Fprintln(os.Stderr, "spxgodebug:", err)
		os.Exit(1)
	}
}

func serve(pid int, conn io.ReadWriteCloser) error {
	if err := waitForBridge(pid); err != nil {
		return err
	}

	config := &service.Config{Debugger: debugger.Config{AttachPid: pid, Backend: "default"}}
	d, err := debugger.New(&config.Debugger, nil)
	if err != nil {
		return err
	}
	// Resolve the mapping again while the process is stopped.
	if err := loadBridge(d); err != nil {
		return errors.Join(err, d.Detach(false))
	}
	session := dap.NewSession(conn, &dap.Config{Config: config, StopTriggered: make(chan struct{})}, d)
	defer session.Close() // Delve detaches from an attached process on EOF.
	session.ServeDAPCodec()
	return nil
}

func waitForBridge(pid int) error {
	// On hot attach the CLI may have announced the engine before it loaded
	// the bridge. Let the engine reach that point before asking Delve to halt it.
	until := time.Now().Add(15 * time.Second)
	for {
		_, _, err := findBridge(pid)
		if !errors.Is(err, errNotLoaded) || !time.Now().Before(until) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func loadBridge(d *debugger.Debugger) error {
	path, address, err := findBridge(d.AttachPid())
	if err != nil {
		return err
	}
	group, unlock := d.LockTargetGroup()
	defer unlock()
	if err := loadGoImage(group.Selected.BinInfo(), path, address); err != nil {
		return fmt.Errorf("load Go symbols from %s: %w (build the bridge with SPX_GO_DEBUG=1 make install)", path, err)
	}
	// Delve may also report missing symbols for the native Godot executable.
	fmt.Fprintln(os.Stderr, "Loaded SPX Go symbols from", path)
	return nil
}

func loadGoImage(binary *proc.BinaryInfo, path string, address uint64) error {
	// The Linux backend can already have loaded this image through the
	// dynamic linker, possibly via a different spelling of the same path.
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	var image *proc.Image
	for _, candidate := range binary.Images {
		if candidate.Path == path {
			image = candidate
			break
		}
		if stat, err := os.Stat(candidate.Path); err == nil && os.SameFile(info, stat) {
			image = candidate
			break
		}
	}
	if image == nil {
		if err := binary.AddImage(path, address); err != nil {
			return err
		}
		image = binary.Images[len(binary.Images)-1]
	}
	if err := image.LoadError(); err != nil {
		return err
	}
	if image.Stripped() || !image.IsGo {
		return errors.New("bridge has no Go DWARF")
	}
	return nil
}
