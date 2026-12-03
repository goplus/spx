//go:build unix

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

package command

import (
	"errors"
	"os"
	"testing"
)

func TestValidateInitLockDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	uid := os.Geteuid()
	if err := validateInitLockDir(dir, uid); err != nil {
		t.Fatalf("validate current owner's private directory: %v", err)
	}
	if err := validateInitLockDir(dir, uid+1); err == nil {
		t.Fatal("accepted a private lock directory owned by a different UID")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := validateInitLockDir(dir, uid); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("validate removed lock directory: got %v, want %v", err, os.ErrNotExist)
	}
}
