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

package spxpath

import (
	"os"
	"path/filepath"

	"golang.org/x/mod/modfile"
)

// CheckoutRoot returns the SPX checkout containing an absolute project path.
// A nested game module may have its own go.mod.
func CheckoutRoot(dir string) string {
	for dir != "" {
		if info, err := os.Stat(filepath.Join(dir, "cmd", "spx", "install.sh")); err == nil && info.Mode().IsRegular() {
			if mod, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil && modfile.ModulePath(mod) == "github.com/goplus/spx/v4" {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}
