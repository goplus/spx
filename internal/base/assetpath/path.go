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

// Package assetpath checks resource names without consulting the host filesystem.
package assetpath

import (
	"io/fs"
	"path"
	"runtime"
	"strings"
)

// Syntax determines whether colons and backslashes are literal characters.
type Syntax bool

const (
	Portable Syntax = false
	POSIX    Syntax = true
	Native   Syntax = runtime.GOOS != "windows"
)

// IsAbs recognizes POSIX, drive-absolute and UNC paths regardless
// of the host reading the project.
func IsAbs(name string) bool {
	return strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\\`) ||
		(len(name) >= 3 && HasDrivePrefix(name) && (name[2] == '/' || name[2] == '\\'))
}

// CleanLookup normalizes a name for a rooted filesystem, including "." for
// the root itself. A virtual directory can contain literal POSIX names even
// on Windows. Check absolute paths both before and after removing dot segments.
func CleanLookup(name string) (string, bool) {
	if IsAbs(name) || strings.ContainsRune(name, 0) {
		return "", false
	}
	clean := path.Clean(name)
	if IsAbs(clean) || !fs.ValidPath(clean) {
		return "", false
	}
	return clean, true
}

// Join preserves the explicit relative prefix that distinguishes a literal
// res: directory from a Godot resource URI.
func Join(dir, file string) string {
	name := path.Join(dir, file)
	if strings.HasPrefix(dir, "./res:") && strings.HasPrefix(name, "res:") {
		return "./" + name
	}
	return name
}

// HasDrivePrefix recognizes both absolute and drive-relative Windows names.
func HasDrivePrefix(name string) bool {
	return len(name) >= 2 && name[1] == ':' &&
		(name[0] >= 'A' && name[0] <= 'Z' || name[0] >= 'a' && name[0] <= 'z')
}

// HasBackslashTraversal reports parent components that would appear if a
// consumer interpreted a literal POSIX backslash as a directory separator.
// Ordinary slash-separated parents are checked against the caller's root.
func HasBackslashTraversal(name string) bool {
	if !strings.ContainsRune(name, '\\') {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, `..\`) || strings.HasSuffix(part, `\..`) || strings.Contains(part, `\..\`) {
			return true
		}
	}
	return false
}

// ValidReference checks a project reference before resolution. It permits
// relative parents such as "../shared" until the caller checks the joined path.
func (s Syntax) ValidReference(name string) bool {
	if name == "" || strings.ContainsRune(name, 0) || IsAbs(name) || HasDrivePrefix(name) {
		return false
	}
	if s == Portable {
		return !strings.ContainsAny(name, `:\`)
	}
	return !strings.Contains(name, "://") && !HasBackslashTraversal(name)
}

// ValidPath checks that a resolved path is clean and names a child of the root.
func (s Syntax) ValidPath(name string) bool {
	return name != "." && fs.ValidPath(name) && s.ValidReference(name)
}
