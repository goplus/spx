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

package command

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
)

// A rebuild atomically replaces gdspxrt, leaving Godot's shared hard link on
// the old executable. macOS uses a universal ZIP instead of the host binary.
func (cmd *CmdTool) configureDesktopTemplate(goos, goarch string) error {
	preset, err := desktopExportPlatformName(goos)
	if err != nil || goos == goosDarwin || spxpath.CheckRuntimeFiles(cmd.RuntimePath) != nil {
		return nil
	}
	if goarch == "amd64" {
		goarch = "x86_64"
	}
	return cmd.setExportPresetOptions(preset, map[string]string{
		"custom_template/release":    filepath.ToSlash(cmd.RuntimePath),
		"binary_format/architecture": goarch,
	})
}

func (cmd *CmdTool) setExportPresetOptions(preset string, options map[string]string) error {
	path := filepath.Join(cmd.ProjectDir, "export_presets.cfg")
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	content := string(data)
	for key, value := range options {
		option, ok := findExportPresetOption(content, preset, key)
		if !ok {
			return fmt.Errorf("%s: missing %s preset option %s", path, preset, key)
		}
		content = content[:option.start] + strconv.Quote(value) + content[option.start+len(option.value):]
	}
	return fileutil.WriteFileAtomic(path, func(f *os.File) error {
		if _, err := f.WriteString(content); err != nil {
			return err
		}
		return f.Chmod(0o644)
	}, nil)
}

// Keep the source position so edits preserve other presets and line endings.
type exportPresetOption struct {
	value string
	start int
}

func findExportPresetOption(content, name, key string) (exportPresetOption, bool) {
	var preset, target string
	var options bool
	values := make(map[string]exportPresetOption)
	offset := 0
	for raw := range strings.SplitSeq(content, "\n") {
		start := offset
		offset += len(raw) + 1
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") {
			preset, options, _ = parseExportPresetSection(line)
			continue
		}
		k, value, ok := parseExportPresetAssignment(line)
		if !ok || preset == "" {
			continue
		}
		if !options && k == "name" && target == "" && strings.Trim(value, `"`) == name {
			target = preset
		}
		if options && k == key {
			end := start + strings.Index(raw, line) + len(line)
			values[preset] = exportPresetOption{value, end - len(value)}
		}
	}
	option, ok := values[target]
	return option, ok
}

func parseExportPresetSection(line string) (preset string, options bool, ok bool) {
	section, ok := strings.CutPrefix(line, "[")
	if !ok {
		return "", false, false
	}
	section, ok = strings.CutSuffix(section, "]")
	if !ok {
		return "", false, false
	}
	preset, ok = strings.CutPrefix(strings.TrimSpace(section), "preset.")
	preset, options = strings.CutSuffix(preset, ".options")
	if !ok || preset == "" || strings.Contains(preset, ".") {
		return "", false, false
	}
	return preset, options, true
}

func parseExportPresetAssignment(line string) (key string, value string, ok bool) {
	key, value, ok = strings.Cut(line, "=")
	return strings.TrimSpace(key), strings.TrimSpace(value), ok
}
