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

package webmode

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestModeArtifacts(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "custom bin")
	for _, tt := range []struct{ mode, release, local, command, bundle string }{
		{"normal", "web.zip", "gdspx4.0.5_webpack.zip", "exportweb", "spx_web.zip"},
		{"minigame", "web-minigame.zip", "gdspx4.0.5_webminigame.zip", "exportminigame", "spx_web_minigame.zip"},
		{"miniprogram", "web-miniprogram.zip", "gdspx4.0.5_webminiprogram.zip", "exportminiprogram", "spx_web_miniprogram.zip"},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			spec, err := Lookup(tt.mode)
			if err != nil {
				t.Fatal(err)
			}
			if spec.ReleaseTemplate != tt.release || spec.ExportCommand != tt.command || spec.ExportZip != tt.bundle {
				t.Errorf("unexpected Web artifacts: %+v", spec)
			}
			if got := spec.TemplatePath(bin, "4.0.5"); got != filepath.Join(bin, tt.local) {
				t.Errorf("template = %q, want %q in %q", got, tt.local, bin)
			}
		})
	}
	for _, mode := range []string{"", "unknown", "../normal"} {
		if err := Validate(mode); err == nil || !strings.Contains(err.Error(), "unsupported web-mode") {
			t.Errorf("Validate(%q) = %v", mode, err)
		}
	}
}
