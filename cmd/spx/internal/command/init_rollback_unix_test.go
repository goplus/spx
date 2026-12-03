//go:build unix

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
	"flag"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestInitPrepareRejectsIncompleteBackup(t *testing.T) {
	const key = "SPX_TEST_INIT_BACKUP_TARGET"
	target := os.Getenv(key)
	if target == "" {
		target = t.TempDir()
		path := filepath.Join(target, "main.spx")
		writeCommandTestFile(t, path, "original contents")
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), key+"="+target, "TMPDIR="+target)
		if f := flag.Lookup("test.gocoverdir"); f != nil && f.Value.String() != "" {
			cmd.Args = append(cmd.Args, "-test.gocoverdir="+f.Value.String())
			cmd.Env = append(cmd.Env, "GOCOVERDIR="+f.Value.String())
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("limited backup process: %v\n%s", err, out)
		}
		if got := readTestFile(t, path); got != "original contents" {
			t.Errorf("source after failed backup = %q", got)
		}
		if files, err := os.ReadDir(target); err != nil || len(files) != 1 {
			t.Errorf("failed backup left unexpected files: %v, %v", files, err)
		}
		return
	}

	// Allow one byte of the backup, then let the system report EFBIG.
	// Restore the child limit before the test binary writes its coverage data.
	var original unix.Rlimit
	if err := unix.Getrlimit(unix.RLIMIT_FSIZE, &original); err != nil {
		t.Fatal(err)
	}
	limit := original
	limit.Cur = 1
	signal.Ignore(unix.SIGXFSZ)
	if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &limit); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &original); err != nil {
			t.Fatal(err)
		}
	}()
	f := initFile{name: "main.spx"}
	defer f.cleanup()
	if err := f.prepare(target); !errors.Is(err, unix.EFBIG) {
		t.Fatalf("prepare with limited recovery storage = %v, want EFBIG", err)
	}
}
