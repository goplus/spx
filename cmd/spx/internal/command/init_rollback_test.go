/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package command

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitRollbackKeepsBackupUntilRestored(t *testing.T) {
	for _, outcome := range []string{"manual recovery", "successful retry"} {
		t.Run(outcome, func(t *testing.T) {
			target := t.TempDir()
			path := filepath.Join(target, "main.spx")
			const original = "original script contents"
			writeCommandTestFile(t, path, original)
			f := initFile{name: "main.spx", contents: strings.NewReader("replacement")}
			defer f.cleanup()
			if err := f.prepare(target); err != nil {
				t.Fatal(err)
			}
			backup := f.backup.Name()
			t.Cleanup(func() {
				defer os.Remove(backup)
				if outcome == "manual recovery" {
					if got := readTestFile(t, backup); got != original {
						t.Errorf("manual recovery backup = %q", got)
					}
				} else if _, err := os.Lstat(backup); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("backup after successful recovery: %v, want removed", err)
				}
			})
			if err := f.publish(); err != nil {
				t.Fatal(err)
			}
			// A read-only descriptor fails every write but can still identify its file.
			writable := f.file
			readOnly, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer readOnly.Close()
			f.file = readOnly
			defer func() { f.file = writable }()
			for attempt := 1; attempt <= 2; attempt++ {
				err := f.restore()
				var writeErr *os.PathError
				if !errors.As(err, &writeErr) || !strings.Contains(err.Error(), backup) {
					t.Fatalf("failed restore %d = %v, want recovery path %q", attempt, err, backup)
				}
				if got := readTestFile(t, path); got != "replacement" {
					t.Fatalf("failed restore %d changed the target to %q", attempt, got)
				}
			}
			if outcome == "successful retry" {
				f.file = writable
				for attempt := 1; attempt <= 2; attempt++ {
					if err := f.restore(); err != nil {
						t.Fatal(err)
					}
					if got := readTestFile(t, path); got != original {
						t.Fatalf("successful restore %d = %q, want %q", attempt, got, original)
					}
				}
			}
		})
	}
}

func TestInitRollbackPreservesConcurrentPathChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.spx")
	writeCommandTestFile(t, path, "created by init")
	created, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := removeInitPath(path, created); err != nil {
		t.Fatalf("rollback of already removed entry: %v", err)
	}
	writeCommandTestFile(t, path, "concurrent replacement")
	if err := removeInitPath(path, created); err == nil || !strings.Contains(err.Error(), path) {
		t.Fatalf("rollback = %v, want conflict at %q", err, path)
	}
	if got := readTestFile(t, path); got != "concurrent replacement" {
		t.Errorf("replacement after rollback = %q", got)
	}
}

func TestInitRollbackLeavesFileWhenIdentityCannotBeChecked(t *testing.T) {
	f := initFile{path: filepath.Join(t.TempDir(), "main.spx"), contents: strings.NewReader("created")}
	if err := f.publish(); err != nil {
		t.Fatal(err)
	}
	if err := f.file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.restore(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("rollback with closed descriptor = %v, want ownership check failure", err)
	}
	if got := readTestFile(t, f.path); got != "created" {
		t.Errorf("file after inconclusive ownership check = %q", got)
	}
}

func TestInitRollbackReportsInaccessibleChildPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "assets")
	path := filepath.Join(dir, "index.json")
	writeCommandTestFile(t, path, "created by init")
	created, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+".moved"); err != nil {
		t.Fatal(err)
	}
	writeCommandTestFile(t, dir, "replacement parent")
	_, err = os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("platform reports a child of a non-directory as missing")
	}
	var lookup *os.PathError
	if !errors.As(err, &lookup) {
		t.Fatalf("Lstat of inaccessible child = %v, want lookup error", err)
	}
	if err := removeInitPath(path, created); !errors.Is(err, lookup.Err) {
		t.Fatalf("rollback = %v, want original lookup error %v", err, lookup.Err)
	}
	if got := readTestFile(t, dir); got != "replacement parent" {
		t.Errorf("rollback changed replacement parent to %q", got)
	}
}

func TestWriteInitContentsReportsDestinationErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.spx")
	writeCommandTestFile(t, path, "original")
	dst, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	// Empty input reaches truncate without attempting a write on the descriptor.
	err = writeInitContents(dst, strings.NewReader(""))
	var failure *os.PathError
	if !errors.As(err, &failure) || failure.Op != "truncate" {
		t.Fatalf("write empty contents = %v, want truncate error", err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writeInitContents(dst, strings.NewReader("new contents")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("write to closed destination = %v, want closed descriptor error", err)
	}
	if got := readTestFile(t, path); got != "original" {
		t.Errorf("destination after failed writes = %q", got)
	}
}

func TestInitPrepareFailsWithoutRecoveryStorage(t *testing.T) {
	target := t.TempDir()
	path := filepath.Join(target, "main.spx")
	writeCommandTestFile(t, path, "original")
	missing := filepath.Join(target, "missing")
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, missing)
	}
	if filepath.Clean(os.TempDir()) != missing {
		t.Skip("system temporary directory is fixed")
	}
	f := initFile{name: "main.spx", contents: strings.NewReader("replacement")}
	defer f.cleanup()
	if err := f.prepare(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("prepare with unavailable temp directory = %v, want missing backup directory", err)
	}
	if got := readTestFile(t, path); got != "original" {
		t.Errorf("source before publication = %q", got)
	}
}
