// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"debug/elf"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"golang.org/x/sys/unix"
)

func TestReplacedMappedBridge(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, bridgeName)
	if err := os.WriteFile(path, make([]byte, os.Getpagesize()), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := unix.Mmap(int(f.Fd()), 0, os.Getpagesize(), unix.PROT_READ, unix.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Munmap(b)
	var format *elf.FormatError
	if _, _, err := findBridge(os.Getpid()); !errors.As(err, &format) {
		t.Fatalf("mapped non-ELF bridge: %v", err)
	}
	before, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(dir, "new-bridge")
	if err := os.WriteFile(replacement, []byte("different image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := findBridge(os.Getpid()); err == nil || !strings.Contains(err.Error(), "was deleted") {
		t.Fatalf("expected kernel's deleted mapping, got %v", err)
	}
	if _, _, err := findMappedBridge(bytes.NewReader(before)); err == nil || !strings.Contains(err.Error(), "no longer matches") {
		t.Fatalf("expected stale mapping to be rejected before reading replacement ELF, got %v", err)
	}
}

func TestInvalidMappingMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "path with spaces", bridgeName)
	for _, tc := range []struct {
		mapping string
		want    string
	}{
		{"bad-fields", "invalid Linux mapping"},
		{"1000-2000 r-xp bad-offset 00:01 1", "bad-offset"},
		{"invalid-2000 r-xp 0000 00:01 1", "invalid syntax"},
		{"1000-2000 r-xp 0000 00:01 1", path},
	} {
		if _, _, err := findMappedBridge(strings.NewReader(tc.mapping + " " + path)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("mapping %q: %v", tc.mapping, err)
		}
	}
	// Similar library names and a later segment of the bridge are not its header.
	other := filepath.Join(filepath.Dir(path), "old-"+filepath.Base(path))
	for _, row := range []string{path + ".bak", other, other + " (deleted)", "1000-2000 r-xp 1000 00:01 1 " + path} {
		if _, _, err := findMappedBridge(strings.NewReader(row)); !errors.Is(err, errNotLoaded) {
			t.Errorf("unexpected bridge match for %q: %v", row, err)
		}
	}
	if _, _, err := findMappedBridge(iotest.ErrReader(os.ErrPermission)); !errors.Is(err, os.ErrPermission) {
		t.Errorf("unreadable maps: %v", err)
	}
}
