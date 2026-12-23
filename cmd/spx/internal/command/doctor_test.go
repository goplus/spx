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

	"github.com/goplus/spx/v4/internal/base/webmode"
)

func TestDoctorWebOnly(t *testing.T) {
	cmd := newWebExportFixture(t, webmode.Normal)
	if err := cmd.doctor(); err != nil {
		t.Fatalf("Web-only setup: %v", err)
	}
	cmd.Args.Mode = "unknown"
	if err := cmd.doctor(); err == nil || !strings.Contains(err.Error(), "unsupported web-mode") {
		t.Fatalf("invalid Web mode: %v", err)
	}
	cmd.Args.Mode = webmode.Minigame
	if err := cmd.doctor(); err == nil || !strings.Contains(err.Error(), "setup-web MODE=minigame") {
		t.Fatalf("missing mode: %v", err)
	}
	cmd.Args.Mode = "none"
	if err := os.Remove(cmd.webRuntime(webmode.Normal).wasmPath); err != nil {
		t.Fatal(err)
	}
	if err := cmd.doctor(); err == nil || !strings.Contains(err.Error(), "build-wasm") {
		t.Fatalf("missing Web interpreter: %v", err)
	}
}

func TestDoctorDetectsIncompleteDesktopAlongsideWeb(t *testing.T) {
	cmd := newWebExportFixture(t, webmode.Normal)
	names, err := cmd.runtimeNames()
	if err != nil {
		t.Fatal(err)
	}
	// A Web-only setup also installs the native bridge.
	writeCommandTestFile(t, filepath.Join(cmd.BinDir, names.Bridge), "bridge")
	if err := cmd.doctor(); err != nil {
		t.Fatal(err)
	}
	engine := filepath.Join(cmd.BinDir, names.Engine)
	if err := os.Mkdir(engine, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cmd.doctor(); err == nil || !strings.Contains(err.Error(), names.Engine) {
		t.Fatalf("invalid engine hidden by working Web installation: %v", err)
	}
	if err := os.Remove(engine); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{names.Engine, names.Pack} {
		writeCommandTestFile(t, filepath.Join(cmd.BinDir, name), "installed")
	}
	if err := cmd.doctor(); err != nil {
		t.Fatalf("complete desktop and Web runtimes: %v", err)
	}
	for _, missing := range []string{names.Engine, names.Pack, names.Bridge} {
		t.Run(missing, func(t *testing.T) {
			path := filepath.Join(cmd.BinDir, missing)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { writeCommandTestFile(t, path, "restored") })
			if err := cmd.doctor(); !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), missing) {
				t.Fatalf("missing %s with a complete Web runtime: %v", missing, err)
			}
		})
	}
}
