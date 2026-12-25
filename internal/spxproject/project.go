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
	"maps"
	"path"
	"sync"

	"github.com/goplus/mod/modfile"
)

// Classes indexes the selected spx framework by project and work class
// extension. Callers must treat the map and its projects as read-only.
type Classes map[string]*modfile.Project

// LookupClass returns the project registered for ext.
func (c Classes) LookupClass(ext string) (*modfile.Project, bool) {
	project, ok := c[ext]
	return project, ok
}

// IsSource reports whether name has an XGo or framework source extension.
func (c Classes) IsSource(name string) bool {
	ext := path.Ext(name)
	return isXGoSourceExt(ext) || c[ext] != nil
}

// isXGoSourceExt reports whether XGo parses this extension without a framework.
// A .gox file with an unregistered tag is an ordinary classfile.
func isXGoSourceExt(ext string) bool {
	return ext == ".xgo" || ext == ".gop" || ext == ".gox"
}

// goxMod holds the configuration embedded by the root package.
var goxMod string

// SetGoxMod installs the spx module's gox.mod during root package initialization.
func SetGoxMod(content string) {
	goxMod = content
}

// defaultClasses parses the embedded class framework on its first use.
var defaultClasses = sync.OnceValue(func() Classes {
	file, err := modfile.Parse("gox.mod", []byte(goxMod), nil)
	if err != nil {
		panic("spxproject: invalid embedded gox.mod: " + err.Error())
	}
	if len(file.Projects) != 1 || file.Projects[0].Ext != ".spx" {
		panic("spxproject: embedded gox.mod must declare exactly one project with extension .spx")
	}
	classes, err := classesForSpx(file)
	if err != nil {
		panic("spxproject: invalid embedded gox.mod: " + err.Error())
	}
	return classes
})

// Default returns the class framework embedded by the spx module.
func Default() Classes {
	return defaultClasses()
}

// Parse returns the framework registered for .spx, or nil if none is declared.
func Parse(name string, data []byte) (Classes, error) {
	file, err := parseModFile(name, data)
	if err != nil {
		return nil, err
	}
	return classesForSpx(file)
}

// parseModFile confines panic recovery to the parser, which can panic on
// malformed autolambda directives.
func parseModFile(name string, data []byte) (file *modfile.File, err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("%s: %v", name, value)
		}
	}()
	return modfile.ParseLax(name, data, nil)
}

// classesForSpx follows XGo's registration order. A later project can claim
// an extension through either its project pattern or a work class pattern.
func classesForSpx(file *modfile.File) (Classes, error) {
	classes := make(Classes)
	for _, project := range file.Projects {
		if project.Ext != "" {
			classes[project.Ext] = project
		}
		for _, work := range project.Works {
			classes[work.Ext] = project
		}
	}
	spx := classes[".spx"]
	if spx == nil {
		return nil, nil
	}
	maps.DeleteFunc(classes, func(_ string, project *modfile.Project) bool {
		return project != spx
	})

	// Check the active declarations in source order. XGo must be able to
	// recover the suffix from a filename, including a tag such as _actor.gox.
	var errs modfile.ErrorList
	check := func(ext string, line *modfile.Line) {
		if classes[ext] == nil {
			return
		}
		if ext == ".go" || isXGoSourceExt(ext) || modfile.ClassExt("main"+ext) != ext {
			errs.Add(&modfile.Error{
				Filename: file.Syntax.Name,
				Pos:      line.Start,
				Err:      fmt.Errorf("invalid class framework suffix %q, use a dedicated suffix such as *.spx or *_actor.gox", ext),
			})
		}
	}
	check(spx.Ext, spx.Syntax)
	for _, work := range spx.Works {
		check(work.Ext, work.Syntax)
	}
	if len(errs) != 0 {
		return nil, errs
	}
	return classes, nil
}
