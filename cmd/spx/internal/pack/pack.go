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

package pack

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goplus/spx/v4/internal/base/assetpath"
	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/launchpack/assets"
)

type archiveEntry struct {
	localPath   string // Relative to the project root, using host separators.
	projectPath string // Slash-separated project path before ZIP encoding.
	info        os.FileInfo
}

// SPX Web archives use numbered entries for asset paths that cannot be ZIP
// names. The decoder restores these names only in the POSIX project mount.
const aliasDir = ".spx-archive"

type pathManifest struct {
	Version int      `json:"version"`
	Paths   []string `json:"paths"`
}

// zipName records any required alias and returns the complete ZIP entry name.
// An empty result skips a directory whose children recreate it at mount time.
func (m *pathManifest) zipName(projectPath string, isDir bool) (string, error) {
	top, _, _ := strings.Cut(projectPath, "/")
	if top == aliasDir {
		return "", fmt.Errorf("reserved archive directory %q", aliasDir)
	}
	needsAlias := strings.ContainsRune(projectPath, '\\')
	// fflate decodes the ZIP into a plain JavaScript object.
	if projectPath == "__proto__" || !assetpath.POSIX.ValidPath(projectPath) || (needsAlias && top != "assets") {
		return "", fmt.Errorf("unsafe zip name %q", projectPath)
	}
	switch {
	case needsAlias && isDir:
		return "", nil
	case needsAlias:
		alias := aliasDir + "/" + strconv.Itoa(len(m.Paths))
		m.Paths = append(m.Paths, projectPath)
		return alias, nil
	case isDir:
		return projectPath + "/", nil
	default:
		return projectPath, nil
	}
}

func PackProject(projectDir, dstZipPath string) error {
	projectRoot, err := openPackRoot(projectDir)
	if err != nil {
		return err
	}
	defer projectRoot.Close()
	if err := validatePackDestination(dstZipPath); err != nil {
		return err
	}
	entries, err := collectProjectEntries(projectDir, dstZipPath)
	if err != nil {
		return err
	}
	if err := assets.ValidateLegacy(projectRoot); err != nil {
		return fmt.Errorf("pack: validate asset indexes: %w", err)
	}

	tempName, file, err := createPackOutput(dstZipPath)
	if err != nil {
		return err
	}
	removeTemp := true
	defer func() {
		if removeTemp {
			_ = os.Remove(tempName)
		}
	}()

	zipWriter := zip.NewWriter(file)
	if err := closePackOutput(zipWriter, file, writeZipEntries(zipWriter, projectRoot, entries)); err != nil {
		return err
	}
	if err := publishPackOutput(tempName, dstZipPath); err != nil {
		return err
	}
	removeTemp = false
	return nil
}

func writeZipEntries(zipWriter *zip.Writer, root *os.Root, entries []archiveEntry) error {
	slices.SortFunc(entries, func(a, b archiveEntry) int {
		return strings.Compare(a.projectPath, b.projectPath)
	})
	manifest := pathManifest{Version: 1}
	for i, entry := range entries {
		if i > 0 && entry.projectPath == entries[i-1].projectPath {
			return fmt.Errorf("project entry %s duplicates zip name %q", entry.localPath, entry.projectPath)
		}
		if err := entry.writeTo(zipWriter, root, &manifest); err != nil {
			return err
		}
	}
	if len(manifest.Paths) == 0 {
		return nil
	}
	w, err := zipWriter.Create(aliasDir + "/paths.json")
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(manifest)
}

func (entry archiveEntry) writeTo(zipWriter *zip.Writer, root *os.Root, manifest *pathManifest) error {
	localPath, info := entry.localPath, entry.info
	current, err := root.Lstat(localPath)
	if err != nil {
		return fmt.Errorf("inspect project entry %s before packing: %w", localPath, err)
	}
	if current.IsDir() != info.IsDir() {
		return fmt.Errorf("project entry %s changed type after collection", localPath)
	}
	if (!current.IsDir() && !current.Mode().IsRegular()) || !os.SameFile(info, current) {
		return fmt.Errorf("project entry %s changed after collection", localPath)
	}

	zipName, err := manifest.zipName(entry.projectPath, info.IsDir())
	if err != nil {
		return fmt.Errorf("project entry %s has %w", localPath, err)
	}
	if zipName == "" {
		return nil
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Modified = time.Unix(0, 0)
	header.Name = zipName
	writer, err := zipWriter.CreateHeader(header)
	if err != nil || info.IsDir() {
		return err
	}

	reader := fileutil.StableReader{Expected: info, Lstat: root.Lstat, Open: root.Open}
	_, err = reader.Copy(localPath, writer)
	switch err {
	case fileutil.ErrNotRegular, fileutil.ErrChangedOpening:
		return fmt.Errorf("project entry %s changed while opening", localPath)
	case fileutil.ErrChangedReading:
		return fmt.Errorf("project entry %s changed while packing", localPath)
	}
	return err
}

func openPackRoot(path string) (*os.Root, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.IsDir() {
		return nil, fmt.Errorf("pack root %q must be a real directory", path)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	current, err := os.Lstat(path)
	if err != nil {
		root.Close()
		return nil, err
	}
	if !opened.IsDir() || !os.SameFile(before, opened) || current.Mode()&os.ModeSymlink != 0 || !os.SameFile(opened, current) {
		root.Close()
		return nil, fmt.Errorf("pack root %q changed while it was opened", path)
	}
	return root, nil
}
