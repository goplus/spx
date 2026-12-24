//go:build js && !packmode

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

package ispx

import (
	"errors"
	"io/fs"
	"slices"
	"testing"

	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/wrap"
	"github.com/goplus/spx/v4/pkg/ispx/internal/memfs"
	gdx "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

type fileLookupSpy struct {
	gdx.IResMgr
	lookups []string
	found   bool
}

func (m *fileLookupSpy) HasFile(name string) bool {
	m.lookups = append(m.lookups, name)
	return m.found
}

func TestWebMountedFileVerification(t *testing.T) {
	mount := &fileLookupSpy{found: true}
	previous := gdx.ResMgr
	gdx.ResMgr = mount
	wrap.Init(func(call func()) { call() })
	t.Cleanup(func() {
		gdx.ResMgr = previous
		wrap.Init(engine.WaitMainThread)
	})

	const root = "preview/assets"
	dir := newResourceDir(memfs.FS{root + "/index.json": []byte("{}")}, root)
	if err := spxfs.VerifyFile(dir, "index.json"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../escape", `..\escape`, `../escape\file`, `C:\escape`, "C:relative", "res://assets/other.ttf"} {
		if err := spxfs.VerifyFile(dir, name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	for _, prefix := range []string{"../outside", "C:assets"} {
		if err := spxfs.VerifyFile(newResourceDir(memfs.FS{}, prefix), "font.ttf"); err == nil {
			t.Errorf("accepted invalid mount prefix %q", prefix)
		}
	}
	if len(mount.lookups) != 0 {
		t.Fatalf("unexpected engine lookups: %q", mount.lookups)
	}
	for _, name := range []string{"fonts/Plain/font.ttf", `fonts/字\体/font\1.ttf`, "fonts/字%5C体/font%5C1.ttf"} {
		for _, wantErr := range []error{nil, fs.ErrNotExist} {
			mount.lookups = nil
			mount.found = wantErr == nil
			if err := spxfs.VerifyFile(dir, name); !errors.Is(err, wantErr) {
				t.Errorf("VerifyFile(%q) = %v, want %v", name, err, wantErr)
			}
			if !slices.Equal(mount.lookups, []string{root + "/" + name}) {
				t.Errorf("lookup for %q = %q", name, mount.lookups)
			}
		}
	}
}
