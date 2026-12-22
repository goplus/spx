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

package tool

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/goplus/spx/v4/internal/release"
)

// A custom bin directory can also contain unrelated programs and data.
const runtimeVersion = `[0-9]+\.[0-9]+\.[0-9]+(?:[-+][0-9A-Za-z.-]+)?`

var (
	engineBinary  = regexp.MustCompile(`^gdspx(?:rt(?:dbg)?)?` + runtimeVersion + `(?:\.exe)?$`)
	runtimePack   = regexp.MustCompile(`^gdspxrt` + runtimeVersion + `\.pck$`)
	bridgeLibrary = regexp.MustCompile(`^gdspx-(?:darwin-(?:amd64|arm64)\.dylib|windows-(?:386|amd64|arm64)\.dll|linux-(?:386|amd64|arm64)\.so)$`)
	webTemplate   = regexp.MustCompile(`^gdspx` + runtimeVersion + `_web(?:pack|minigame|miniprogram)\.zip$`)
	webRuntime    = regexp.MustCompile(`^gdspxrt` + runtimeVersion + `_web(?:normal|minigame|miniprogram)$`)
)

func isInstalledAsset(binDir string, entry os.DirEntry) bool {
	name := entry.Name()
	if entry.IsDir() {
		if name == "ispx" {
			return checkInterpreterDir(filepath.Join(binDir, name)) == nil
		}
		return name == release.LocalRuntimeDirName || webRuntime.MatchString(name)
	}
	switch name {
	case "spx", "spx.exe", "ispx.wasm", "ispx.wasm.br", "runtime.gdextension", release.RuntimeAssetZipName:
		return true
	}
	return engineBinary.MatchString(name) || runtimePack.MatchString(name) ||
		bridgeLibrary.MatchString(name) || webTemplate.MatchString(name)
}

func cleanInstalledAssets(binDir string) error {
	entries, err := os.ReadDir(binDir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	removed := false
	for _, entry := range entries {
		if !isInstalledAsset(binDir, entry) {
			continue
		}
		path := filepath.Join(binDir, entry.Name())
		remove := os.Remove
		if entry.IsDir() {
			remove = os.RemoveAll
		}
		if err := remove(path); err != nil {
			return err
		}
		fmt.Println("Removed", path)
		removed = true
	}
	if !removed {
		fmt.Println("No installed SPX assets found under", binDir)
	}
	return nil
}
