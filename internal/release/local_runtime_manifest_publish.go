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

package release

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/goplus/spx/v4/internal/base/fileutil"
)

// PublishLocalRuntimeManifest copies the verified local Engine and PCK beside
// path, then writes the manifest last. The snapshot remains self-contained
// when a subsequent build replaces the installed files.
func PublishLocalRuntimeManifest(path string, manifest LocalRuntimeManifest, enginePath, packPath string) error {
	lock, err := RuntimeLockForVersion(manifest.RuntimeVersion)
	if err != nil {
		return err
	}
	if err := manifest.ValidateForLock(lock, manifest.GOOS, manifest.GOARCH); err != nil {
		return err
	}
	// Verify both sources before publishing either content-addressed object.
	// The copy below repeats this check while holding each source open.
	if err := manifest.verifySources(enginePath, packPath); err != nil {
		return fmt.Errorf("before publishing local runtime: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create local runtime manifest directory: %w", err)
	}
	if err := copyVerifiedLocalRuntimeFile(enginePath, filepath.Join(dir, manifest.Engine.Name), manifest.Engine, 0o755); err != nil {
		return fmt.Errorf("publish local runtime Engine: %w", err)
	}
	if err := copyVerifiedLocalRuntimeFile(packPath, filepath.Join(dir, manifest.Pack.Name), manifest.Pack, 0o644); err != nil {
		return fmt.Errorf("publish local runtime PCK: %w", err)
	}
	if err := writeLocalRuntimeManifest(path, manifest); err != nil {
		return err
	}
	if err := manifest.VerifyFiles(dir); err != nil {
		return fmt.Errorf("verify published local runtime: %w", err)
	}
	return nil
}

// NewLocalRuntimeManifest constructs a manifest for two already-built files.
func NewLocalRuntimeManifest(lock RuntimeLock, goos, goarch, enginePath, packPath string) (LocalRuntimeManifest, error) {
	lockSHA, err := lock.SHA256()
	if err != nil {
		return LocalRuntimeManifest{}, err
	}
	spec, err := HostRuntimeSpecFor(lock, goos, goarch)
	if err != nil {
		return LocalRuntimeManifest{}, err
	}
	if filepath.Base(enginePath) != spec.RuntimeName || filepath.Base(packPath) != spec.PackName {
		return LocalRuntimeManifest{}, fmt.Errorf("release: local runtime source file names do not match locked host runtime")
	}
	engine, err := hashLocalRuntimeFile(enginePath)
	if err != nil {
		return LocalRuntimeManifest{}, fmt.Errorf("hash local Engine: %w", err)
	}
	pack, err := hashLocalRuntimeFile(packPath)
	if err != nil {
		return LocalRuntimeManifest{}, fmt.Errorf("hash local runtime PCK: %w", err)
	}
	engine.Name = localRuntimeObjectName(spec.RuntimeName, engine.SHA256)
	pack.Name = localRuntimeObjectName(spec.PackName, pack.SHA256)
	manifest := LocalRuntimeManifest{
		Schema: localRuntimeManifestSchema, Mode: "local", RuntimeVersion: lock.RuntimeVersion,
		RuntimeABI: lock.RuntimeABI, LockSHA256: lockSHA, GOOS: goos, GOARCH: goarch,
		Engine: engine, Pack: pack,
	}
	if err := manifest.ValidateForLock(lock, goos, goarch); err != nil {
		return LocalRuntimeManifest{}, err
	}
	return manifest, nil
}

func writeLocalRuntimeManifest(path string, manifest LocalRuntimeManifest) error {
	data, err := manifest.JSON()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".engine-manifest-*")
	if err != nil {
		return fmt.Errorf("create local runtime manifest: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write local runtime manifest: %w", err)
	}
	if err := installLocalRuntimeFile(tmp, path, 0o644); err != nil {
		return fmt.Errorf("install local runtime manifest: %w", err)
	}
	return nil
}

func localRuntimeObjectName(name, digest string) string {
	extension := filepath.Ext(name)
	base := strings.TrimSuffix(name, extension)
	return base + "." + digest + extension
}

func copyVerifiedLocalRuntimeFile(src, dst string, want LocalRuntimeFile, mode os.FileMode) error {
	var tmp *os.File
	got, err := readVerifiedLocalRuntimeFile(src, func() (io.Writer, error) {
		var err error
		tmp, err = os.CreateTemp(filepath.Dir(dst), ".local-runtime-file-*")
		return tmp, err
	})
	if tmp == nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err == nil {
		err = want.verifyContent(src, got)
	}
	if err != nil {
		_ = tmp.Close()
		return err
	}
	if err := installLocalRuntimeFile(tmp, dst, mode); err != nil {
		return err
	}
	return verifyLocalRuntimeFile(dst, want)
}

// installLocalRuntimeFile closes tmp on every path before replacing dst.
func installLocalRuntimeFile(tmp *os.File, dst string, mode os.FileMode) error {
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := errors.Join(tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	return fileutil.ReplaceRegularFile(tmp.Name(), dst, mode)
}
