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

// Package spxproject loads class framework declarations for spx.
package spxproject

import (
	"fmt"
	"sync"

	"github.com/goplus/mod/modfile"
)

// goxMod holds the configuration embedded by the root package.
var goxMod string

// defaultProject parses the embedded class framework on its first use.
var defaultProject = sync.OnceValue(func() *modfile.Project {
	file, err := Parse("gox.mod", []byte(goxMod), modfile.Parse)
	if err != nil {
		panic("spxproject: invalid embedded gox.mod: " + err.Error())
	}
	if len(file.Projects) != 1 || file.Projects[0].Ext != ".spx" {
		panic("spxproject: embedded gox.mod must declare exactly one project with extension .spx")
	}
	return file.Projects[0]
})

// SetGoxMod installs the spx module's gox.mod during root package initialization.
func SetGoxMod(content string) {
	goxMod = content
}

// Default returns the spx class framework. The returned project is read-only.
func Default() *modfile.Project {
	return defaultProject()
}

// Parse reads class framework metadata and reports parser panics as file errors.
func Parse(name string, data []byte, parse func(string, []byte, modfile.VersionFixer) (*modfile.File, error)) (_ *modfile.File, err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("%s: %v", name, value)
		}
	}()
	return parse(name, data, nil)
}
