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

// Package webmode maps Web build modes to their template and export artifacts.
package webmode

import (
	"fmt"
	"path/filepath"
)

const (
	Normal      = "normal"
	Minigame    = "minigame"
	Miniprogram = "miniprogram"
)

// Spec ties the downloaded template to the command and bundle it produces.
type Spec struct {
	ReleaseTemplate string
	localSuffix     string
	ExportCommand   string
	ExportZip       string
}

var modes = map[string]Spec{
	Normal:      {"web.zip", "webpack.zip", "exportweb", "spx_web.zip"},
	Minigame:    {"web-minigame.zip", "webminigame.zip", "exportminigame", "spx_web_minigame.zip"},
	Miniprogram: {"web-miniprogram.zip", "webminiprogram.zip", "exportminiprogram", "spx_web_miniprogram.zip"},
}

// Lookup requires a mode. Callers choose a default before looking it up.
func Lookup(mode string) (Spec, error) {
	spec, ok := modes[mode]
	if !ok {
		return Spec{}, fmt.Errorf("unsupported web-mode: %s", mode)
	}
	return spec, nil
}

func Validate(mode string) error {
	_, err := Lookup(mode)
	return err
}

// TemplatePath is the local ZIP used by Godot for this export.
func (s Spec) TemplatePath(binDir, version string) string {
	return filepath.Join(binDir, "gdspx"+version+"_"+s.localSuffix)
}

// InterpreterFiles lists the browser files shipped alongside ispx.wasm.
// The standard runner also needs the page, input and capture scripts.
func InterpreterFiles(mode string) []string {
	files := []string{"go.wasm.exec.js", "game.js"}
	if mode == Normal {
		files = append(files, "runner.html", "input-session.js", "capture.js")
	}
	return files
}
