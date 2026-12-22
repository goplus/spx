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
	"os"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/webmode"
)

func TestDoctorWebOnly(t *testing.T) {
	cmd := newWebExportFixture(t, webmode.Normal)
	if err := cmd.doctor(); err != nil {
		t.Fatalf("Web-only setup: %v", err)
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
