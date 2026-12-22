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

// Package spxproject provides the class framework declared by the spx module.
package spxproject

import "github.com/goplus/mod/modfile"

// goxMod holds the configuration embedded by the root package.
var goxMod string

// SetGoxMod installs the spx module's gox.mod during root package initialization.
func SetGoxMod(content string) {
	goxMod = content
}

// New returns an independent copy of the class framework declared by the spx module.
func New() *modfile.Project {
	file, err := modfile.Parse("gox.mod", []byte(goxMod), nil)
	if err != nil {
		panic("spxproject: invalid embedded gox.mod: " + err.Error())
	}
	if len(file.Projects) != 1 || file.Projects[0].Ext != ".spx" {
		panic("spxproject: embedded gox.mod must declare exactly one project with extension .spx")
	}
	return file.Projects[0]
}
