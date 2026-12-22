/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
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

package spxpath

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBinDir(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	override := filepath.Join(t.TempDir(), "other bin")
	for _, tt := range []struct{ root, override, want string }{
		{root, "", filepath.Join(root, ".spx", "bin")},
		{".", "", filepath.Join(root, ".spx", "bin")},
		{"", override + string(os.PathSeparator) + ".", override},
		{root, "./relative", ""},
		{"", "", ""},
	} {
		got, err := BinDir(tt.root, tt.override)
		if got != tt.want || (err != nil) != (tt.want == "") {
			t.Errorf("BinDir(%q, %q) = %q, %v, want %q", tt.root, tt.override, got, err, tt.want)
		}
	}
}

func TestInstallLayout(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "custom bin")
	name := "spx"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if got := Executable(bin, "spx"); got != filepath.Join(bin, name) {
		t.Errorf("executable = %q", got)
	}
	if got := WebRuntimeDir(bin, "4.0.5", "normal"); got != filepath.Join(bin, "gdspxrt4.0.5_webnormal") {
		t.Errorf("Web runtime directory = %q", got)
	}
}
