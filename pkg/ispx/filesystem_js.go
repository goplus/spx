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

	"github.com/goplus/spx/v4/internal/base/assetpath"
	"github.com/goplus/spx/v4/internal/engine"
)

// VerifyFile implements spxfs.FileVerifier for Web previews. The runner sends
// source and JSON to the interpreter, but mounts binaries under their original
// project paths. Never retry a missing file in Godot's res:// namespace.
func (d *resourceDir) VerifyFile(name string) error {
	resolved, err := d.resolve(name)
	if err != nil {
		return err
	}
	file, err := d.fsys.Open(resolved)
	if err == nil {
		return file.Close()
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// A prefix can hide a drive name, and a valid name can have an unsafe prefix.
	if assetpath.POSIX.ValidPath(name) && assetpath.POSIX.ValidPath(resolved) && engine.HasFile(resolved) {
		return nil
	}
	return err
}
