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

package assetpath

import "testing"

func TestCleanLookup(t *testing.T) {
	for name, want := range map[string]string{
		".":                              ".",
		"dir/../index.json":              "index.json",
		"sprites/Hero/../A:b/index.json": "sprites/A:b/index.json",
		`sprites/Hero\二/index.json`:      `sprites/Hero\二/index.json`,
		`sprites\Hero\index.json`:        `sprites\Hero\index.json`,
	} {
		if got, ok := CleanLookup(name); !ok || got != want {
			t.Errorf("CleanLookup(%q) = %q, %v, want %q", name, got, ok, want)
		}
	}
	for _, name := range []string{"../outside", "bad\x00/../ok", "C:/../ok", "./C:/asset", `dir/../\\server\share`} {
		if _, ok := CleanLookup(name); ok {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestJoin(t *testing.T) {
	for _, tt := range []struct{ dir, file, want string }{
		{"./res:map", "tilemap.json", "./res:map/tilemap.json"},
		{"./res:map/sub", "../tile.png", "./res:map/tile.png"},
		{"./res:map", "../tile.png", "tile.png"},
		{"./map", "./tile.png", "map/tile.png"},
	} {
		if got := Join(tt.dir, tt.file); got != tt.want {
			t.Errorf("Join(%q, %q) = %q, want %q", tt.dir, tt.file, got, tt.want)
		}
	}
}

func TestHasBackslashTraversal(t *testing.T) {
	for _, name := range []string{`..\file`, `a/..\file`, `a\../file`, `a\..\file`, `dir/a\..`} {
		if !HasBackslashTraversal(name) {
			t.Errorf("missed parent in %q", name)
		}
	}
	for _, name := range []string{`costume-\_.png`, `a\b/../file`, `a/../file`, `a\...\b`, `a..\b`, `a\..png`} {
		if HasBackslashTraversal(name) {
			t.Errorf("unexpected parent in %q", name)
		}
	}
}

func TestParentReferenceRequiresResolution(t *testing.T) {
	const ref = "../shared/a.png"
	for _, syntax := range []Syntax{POSIX, Portable} {
		if !syntax.ValidReference(ref) || syntax.ValidPath(ref) {
			t.Errorf("%q must be resolved before lookup", ref)
		}
	}
}

func TestValidReference(t *testing.T) {
	for _, tt := range []struct {
		name            string
		posix, portable bool
	}{
		{"", false, false},
		{"assets/字%5C.png", true, true},
		{`costume-\_.png`, true, false},
		{"a:b.png", false, false},
		{"name:b.png", true, false},
		{"/file.png", false, false},
		{`\\host\share`, false, false},
		{"res://file.png", false, false},
		{`assets/..\file.png`, false, false},
		{"file\x00.png", false, false},
	} {
		if got := POSIX.ValidReference(tt.name); got != tt.posix {
			t.Errorf("POSIX reference %q: got %v, want %v", tt.name, got, tt.posix)
		}
		if got := Portable.ValidReference(tt.name); got != tt.portable {
			t.Errorf("portable reference %q: got %v, want %v", tt.name, got, tt.portable)
		}
	}
}
