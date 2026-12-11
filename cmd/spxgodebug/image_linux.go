// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bufio"
	"bytes"
	"debug/elf"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const bridgeName = "gdspx-linux-" + runtime.GOARCH + ".so"

// Delve expects the ELF load bias for a shared library. The kernel lists
// mapping addresses in /proc/PID/maps, which include the ELF virtual address.
func findBridge(pid int) (string, uint64, error) {
	maps, err := os.Open(fmt.Sprintf("/proc/%d/maps", pid))
	if err != nil {
		return "", 0, err
	}
	defer maps.Close()
	return findMappedBridge(maps)
}

func findMappedBridge(maps io.Reader) (string, uint64, error) {
	suffix := []byte("/" + bridgeName)
	s := bufio.NewScanner(maps)
	for s.Scan() {
		line, deleted := bytes.CutSuffix(s.Bytes(), []byte(" (deleted)"))
		if !bytes.HasSuffix(line, suffix) {
			continue
		}
		// Only split the matching mapping. Paths may contain whitespace.
		pathStart := bytes.IndexByte(line, '/')
		path := string(line[pathStart:])
		if deleted {
			return "", 0, fmt.Errorf("the loaded SPX bridge %q was deleted; restart the game with the current SPX CLI", path)
		}
		metadata := string(line[:pathStart])
		fields := strings.Fields(metadata)
		if len(fields) != 5 {
			return "", 0, fmt.Errorf("invalid Linux mapping for %s: %s", path, metadata)
		}
		offset, err := strconv.ParseUint(fields[2], 16, 64)
		if err != nil {
			return "", 0, err
		}
		if offset != 0 {
			continue
		}
		start, _, _ := strings.Cut(fields[0], "-")
		addr, err := strconv.ParseUint(start, 16, 64)
		if err != nil {
			return "", 0, err
		}
		f, err := os.Open(path)
		if err != nil {
			return "", 0, err
		}
		defer f.Close()
		// The pathname may have been replaced since the kernel emitted this
		// mapping. Only inspect the actual device and inode mapped by the game.
		var stat unix.Stat_t
		if err := unix.Fstat(int(f.Fd()), &stat); err != nil {
			return "", 0, err
		}
		dev := fmt.Sprintf("%02x:%02x", unix.Major(uint64(stat.Dev)), unix.Minor(uint64(stat.Dev)))
		if fields[3] != dev || fields[4] != strconv.FormatUint(stat.Ino, 10) {
			return "", 0, fmt.Errorf("the SPX bridge at %q no longer matches the loaded image", path)
		}
		image, err := elf.NewFile(f)
		if err != nil {
			return "", 0, err
		}
		for _, prog := range image.Progs {
			if prog.Type == elf.PT_LOAD && prog.Off == 0 {
				return path, addr - prog.Vaddr, nil
			}
		}
		return "", 0, fmt.Errorf("no ELF load segment at offset zero in %s", path)
	}
	if err := s.Err(); err != nil {
		return "", 0, err
	}
	return "", 0, errNotLoaded
}
