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

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinkPreservesUnmanagedCommands(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "spx")
	if err := os.WriteFile(dst, []byte("existing"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := installDispatcher(root, dst); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing CLI: %v", err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(dst, link); err != nil {
		t.Skip(err)
	}
	if err := installDispatcher(root, link); err == nil {
		t.Fatal("replaced a symlink")
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "existing" {
		t.Fatalf("modified command: %q, %v", data, err)
	}
}
