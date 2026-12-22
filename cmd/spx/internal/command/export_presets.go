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

import "strings"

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
