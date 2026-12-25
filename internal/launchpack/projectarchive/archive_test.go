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

package projectarchive

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type archiveTestWriter struct{ err error }

func TestArchiveCanonicalAndDeterministic(t *testing.T) {
	projectDir := t.TempDir()
	outputDir := t.TempDir()

	writeArchiveTestFile(t, filepath.Join(projectDir, "z.go"), "z", 0o700)
	writeArchiveTestFile(t, filepath.Join(projectDir, "main.go"), "main", 0o600)
	writeArchiveTestFile(t, filepath.Join(projectDir, ".config"), "config", 0o600)
	writeArchiveTestFile(t, filepath.Join(projectDir, "assets", "z.txt"), "asset-z", 0o600)
	writeArchiveTestFile(t, filepath.Join(projectDir, "assets", "nested", "a.txt"), "asset-a", 0o700)

	output := filepath.Join(outputDir, "output.zip")
	finalOutput := filepath.Join(outputDir, "final.zip")
	writeArchiveTestFile(t, output, "keep-output", 0o600)
	writeArchiveTestFile(t, finalOutput, "keep-final", 0o600)

	const metadata = "xgo 1.8.0\n"
	config := Config{
		ProjectDir:    projectDir,
		ProjectFiles:  []string{"z.go", "main.go"},
		Metadata:      &Metadata{Name: "gop.mod", Data: []byte(metadata)},
		IncludeConfig: true,
		PackDir:       "assets",
		Output:        output,
		FinalOutput:   finalOutput,
	}
	snapshot, err := collect(config)
	if err != nil {
		t.Fatal(err)
	}
	wantNames := []string{".config", "assets/nested/a.txt", "assets/z.txt", "gop.mod", "main.go", "z.go"}
	wantSizes := []int64{6, 7, 7, int64(len(metadata)), 4, 1}
	if len(snapshot.entries) != len(wantNames) {
		t.Fatalf("entries = %#v, want %d entries", snapshot.entries, len(wantNames))
	}
	for i, entry := range snapshot.entries {
		if entry.name != wantNames[i] || int64(len(entry.data)) != wantSizes[i] {
			t.Errorf("entry %d = (%q, %d), want (%q, %d)", i, entry.name, len(entry.data), wantNames[i], wantSizes[i])
		}
	}

	var archive bytes.Buffer
	digest, err := snapshot.writeZIP(&archive)
	if err != nil {
		t.Fatal(err)
	}
	data := archive.Bytes()
	if want := Digest(sha256.Sum256(data)); digest != want {
		t.Fatalf("digest = %s, want %s", digest, want)
	}
	if len(digest.String()) != sha256.Size*2 {
		t.Fatalf("digest string length = %d, want %d", len(digest.String()), sha256.Size*2)
	}

	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	contents := make(map[string]string, len(reader.File))
	for i, file := range reader.File {
		if file.Name != wantNames[i] {
			t.Fatalf("ZIP entry %d = %q, want %q", i, file.Name, wantNames[i])
		}
		if strings.ContainsRune(file.Name, '\\') {
			t.Fatalf("ZIP entry %q contains a host separator", file.Name)
		}
		if file.Method != zip.Deflate {
			t.Fatalf("ZIP entry %q method = %d, want Deflate", file.Name, file.Method)
		}
		if !file.Modified.Equal(canonicalZipTime) {
			t.Fatalf("ZIP entry %q time = %s, want %s", file.Name, file.Modified, canonicalZipTime)
		}
		if got := file.Mode(); got != 0o644 {
			t.Fatalf("ZIP entry %q mode = %s, want 0644", file.Name, got)
		}
		input, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, readErr := io.ReadAll(input)
		closeErr := input.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		if closeErr != nil {
			t.Fatal(closeErr)
		}
		contents[file.Name] = string(content)
	}
	if contents["assets/nested/a.txt"] != "asset-a" || contents["gop.mod"] != metadata {
		t.Fatalf("unexpected ZIP contents: %#v", contents)
	}

	reordered := config
	reordered.ProjectFiles = []string{"main.go", "z.go"}
	secondData, secondDigest, err := archiveBytes(reordered)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, secondData) || digest != secondDigest {
		t.Fatal("archive changed when allowlist order changed")
	}

	changedTime := time.Date(2037, time.August, 9, 10, 11, 12, 0, time.UTC)
	if err := os.Chmod(filepath.Join(projectDir, "main.go"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(projectDir, "main.go"), changedTime, changedTime); err != nil {
		t.Fatal(err)
	}
	thirdData, thirdDigest, err := archiveBytes(config)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, thirdData) || digest != thirdDigest {
		t.Fatal("archive changed when source metadata changed")
	}

	var streamed bytes.Buffer
	streamDigest, err := WriteArchive(&streamed, config)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, streamed.Bytes()) || digest != streamDigest {
		t.Fatal("WriteArchive output differs from archive")
	}
	assertArchiveTestFile(t, output, "keep-output")
	assertArchiveTestFile(t, finalOutput, "keep-final")
}

func TestCollectUsesImmutableConfigBytes(t *testing.T) {
	for _, tt := range []struct {
		name string
		data []byte
	}{
		{name: "content", data: []byte(`{"name":"validated"}`)},
		{name: "empty", data: []byte{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			projectDir := t.TempDir()
			writeArchiveTestFile(t, filepath.Join(projectDir, ".config"), `{"name":"live"}`, 0o600)

			snapshot, err := collect(Config{
				ProjectDir: projectDir, IncludeConfig: true, ConfigBytes: tt.data,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := snapshot.entries; len(got) != 1 || got[0].name != ".config" || !bytes.Equal(got[0].data, tt.data) {
				t.Fatalf("collected entries = %#v, want immutable .config %q", got, tt.data)
			}
			if len(tt.data) != 0 {
				tt.data[0] ^= 0xff
				if bytes.Equal(snapshot.entries[0].data, tt.data) {
					t.Fatal("snapshot retained caller-owned config storage")
				}
			}
		})
	}
}

func TestCollectRejectsInvalidRelativePaths(t *testing.T) {
	projectDir := t.TempDir()
	writeArchiveTestFile(t, filepath.Join(projectDir, "file.txt"), "file", 0o600)

	tests := []struct {
		name   string
		config Config
	}{
		{name: "project absolute", config: Config{ProjectDir: projectDir, ProjectFiles: []string{filepath.Join(projectDir, "file.txt")}}},
		{name: "project parent", config: Config{ProjectDir: projectDir, ProjectFiles: []string{"../file.txt"}}},
		{name: "project unclean", config: Config{ProjectDir: projectDir, ProjectFiles: []string{"dir/../file.txt"}}},
		{name: "project backslash", config: Config{ProjectDir: projectDir, ProjectFiles: []string{`dir\file.txt`}}},
		{name: "project windows absolute", config: Config{ProjectDir: projectDir, ProjectFiles: []string{"C:/file.txt"}}},
		{name: "project windows ADS", config: Config{ProjectDir: projectDir, ProjectFiles: []string{"file.txt:secret"}}},
		{name: "project DOS device", config: Config{ProjectDir: projectDir, ProjectFiles: []string{"CON.txt"}}},
		{name: "project trailing dot", config: Config{ProjectDir: projectDir, ProjectFiles: []string{"file.txt."}}},
		{name: "project trailing space", config: Config{ProjectDir: projectDir, ProjectFiles: []string{"file.txt "}}},
		{name: "project reserved wildcard", config: Config{ProjectDir: projectDir, ProjectFiles: []string{"file?.txt"}}},
		{name: "pack parent", config: Config{ProjectDir: projectDir, PackDir: "../pack"}},
		{name: "pack dot", config: Config{ProjectDir: projectDir, PackDir: "."}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := collect(test.config)
			if !errors.Is(err, ErrInvalidPath) {
				t.Fatalf("collect() error = %v, want ErrInvalidPath", err)
			}
		})
	}
}

func TestValidateRelativePathRejectsPortableAliases(t *testing.T) {
	rejected := []string{
		"file:stream",
		"dir/file.",
		"dir/file ",
		"dir/bad<name",
		`dir/bad"name`,
		"dir/bad|name",
		"dir/bad?name",
		"dir/bad*name",
		"dir/bad\x1fname",
		"CON",
		"con.txt",
		"PRN.tar.gz",
		"dir/AUX",
		"dir/nul.json",
		"CLOCK$",
		"CONIN$.txt",
		"conout$",
		"COM1",
		"com9.log",
		"LPT1",
		"lpt9.log",
		"COM\u00b9.txt",
		"LPT\u00b2",
	}
	for _, name := range rejected {
		t.Run(name, func(t *testing.T) {
			if _, err := validateRelativePath(name, "test"); !errors.Is(err, ErrInvalidPath) {
				t.Fatalf("validateRelativePath(%q) error = %v, want ErrInvalidPath", name, err)
			}
		})
	}

	// Preserve project archives' Unicode device-name folding policy: Kelvin
	// sign stays distinct from ASCII K even though collision folding is broader.
	allowed := []string{".config", "console.txt", "com0.txt", "com10.txt", "lpt10.txt", "file name.txt", "caf\u00e9.txt", "CLOCK$"}
	for _, name := range allowed {
		if got, err := validateRelativePath(name, "test"); err != nil || got != name {
			t.Errorf("validateRelativePath(%q) = %q, %v", name, got, err)
		}
	}
}

func TestCollectRejectsEntryNameCollisions(t *testing.T) {
	projectDir := t.TempDir()
	writeArchiveTestFile(t, filepath.Join(projectDir, "same.txt"), "same", 0o600)
	writeArchiveTestFile(t, filepath.Join(projectDir, "pack", "same.txt"), "pack", 0o600)

	tests := []struct {
		name   string
		config Config
	}{
		{
			name:   "duplicate declarations",
			config: Config{ProjectDir: projectDir, ProjectFiles: []string{"same.txt", "same.txt"}},
		},
		{
			name:   "project and pack",
			config: Config{ProjectDir: projectDir, ProjectFiles: []string{"pack/same.txt"}, PackDir: "pack"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := collect(test.config)
			if !errors.Is(err, ErrCollision) {
				t.Fatalf("collect() error = %v, want ErrCollision", err)
			}
		})
	}
}

func TestCollectorRejectsCanonicalEntryNameCollisions(t *testing.T) {
	limits, err := resolveLimits(Limits{})
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name, first, second, diagnostic string
	}{
		{"exact", "same.txt", "same.txt", `duplicate path "same.txt" (already declared as "same.txt")`},
		{"case folded", "Shared/File.txt", "shared/file.TXT", `case-folded paths "Shared/File.txt" and "shared/file.TXT"`},
		{"unicode canonical", "café.txt", "cafe\u0301.txt", "Unicode-canonical paths \"café.txt\" and \"cafe\u0301.txt\""},
		{"reverse canonical", "cafe\u0301.txt", "café.txt", "Unicode-canonical paths \"cafe\u0301.txt\" and \"café.txt\""},
		{"unicode fold", "Straße.txt", "STRASSE.TXT", `case-folded paths "Straße.txt" and "STRASSE.TXT"`},
		{"canonical and fold", "CAFÉ.txt", "cafe\u0301.txt", "case-folded paths \"CAFÉ.txt\" and \"cafe\u0301.txt\""},
	} {
		t.Run(test.name, func(t *testing.T) {
			collector := newCollector(limits)
			if err := collector.reserveName(test.first); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				err := collector.reserveName(test.second)
				if want := ErrCollision.Error() + ": " + test.diagnostic; !errors.Is(err, ErrCollision) || err.Error() != want {
					t.Fatalf("reserveName(%q) = %v, want %s", test.second, err, want)
				}
			}
			// A rejected alias must not replace the original spelling.
			err := collector.reserveName(test.first)
			want := fmt.Sprintf("%s: duplicate path %q (already declared as %q)", ErrCollision, test.first, test.first)
			if !errors.Is(err, ErrCollision) || err.Error() != want {
				t.Fatalf("reserveName(%q) after collision = %v, want %s", test.first, err, want)
			}
		})
	}
}

func TestCollectorKeepsNameReservedAfterLimitFailure(t *testing.T) {
	for _, test := range []struct {
		name   string
		limits Limits
	}{
		{"entry count", Limits{MaxEntries: 1}},
		{"file bytes", Limits{MaxFileBytes: 1}},
		{"total bytes", Limits{MaxTotalBytes: 2}},
	} {
		t.Run(test.name, func(t *testing.T) {
			limits, err := resolveLimits(test.limits)
			if err != nil {
				t.Fatal(err)
			}
			collector := newCollector(limits)
			if err := collector.addData("first", []byte("x")); err != nil {
				t.Fatal(err)
			}
			if err := collector.addData("Reserved", []byte("xx")); !errors.Is(err, ErrLimit) {
				t.Fatalf("addData oversized input = %v, want ErrLimit", err)
			}
			assertReservedCollectorName(t, collector)
		})
	}
}

func TestCollectorKeepsNameReservedAfterOpenFailure(t *testing.T) {
	observation, err := observeRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root, err := openSafeRoot(observation.path, observation.info)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	limits, err := resolveLimits(Limits{})
	if err != nil {
		t.Fatal(err)
	}
	collector := newCollector(limits)
	if err := collector.addFile(root, "missing", "Reserved"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("addFile missing input = %v, want not-exist error", err)
	}
	assertReservedCollectorName(t, collector)
}

func TestCollectRejectsSymlinksAndNonRegularFiles(t *testing.T) {
	t.Run("project file symlink", func(t *testing.T) {
		projectDir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "outside.txt")
		writeArchiveTestFile(t, outside, "outside", 0o600)
		if err := os.Symlink(outside, filepath.Join(projectDir, "link.txt")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, err := collect(Config{ProjectDir: projectDir, ProjectFiles: []string{"link.txt"}})
		if !errors.Is(err, ErrUnsafeFile) {
			t.Fatalf("collect() error = %v, want ErrUnsafeFile", err)
		}
	})

	t.Run("project parent symlink", func(t *testing.T) {
		projectDir := t.TempDir()
		outside := t.TempDir()
		writeArchiveTestFile(t, filepath.Join(outside, "outside.txt"), "outside", 0o600)
		if err := os.Symlink(outside, filepath.Join(projectDir, "linked")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, err := collect(Config{ProjectDir: projectDir, ProjectFiles: []string{"linked/outside.txt"}})
		if !errors.Is(err, ErrUnsafeFile) {
			t.Fatalf("collect() error = %v, want ErrUnsafeFile", err)
		}
	})

	t.Run("pack symlink", func(t *testing.T) {
		projectDir := t.TempDir()
		writeArchiveTestFile(t, filepath.Join(projectDir, "pack", "file.txt"), "file", 0o600)
		if err := os.Symlink("file.txt", filepath.Join(projectDir, "pack", "link.txt")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, err := collect(Config{ProjectDir: projectDir, PackDir: "pack"})
		if !errors.Is(err, ErrUnsafeFile) {
			t.Fatalf("collect() error = %v, want ErrUnsafeFile", err)
		}
	})

	t.Run("PackDir symlink", func(t *testing.T) {
		projectDir := t.TempDir()
		realPack := filepath.Join(projectDir, "real-pack")
		writeArchiveTestFile(t, filepath.Join(realPack, "file.txt"), "file", 0o600)
		if err := os.Symlink(realPack, filepath.Join(projectDir, "linked-pack")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, err := collect(Config{ProjectDir: projectDir, PackDir: "linked-pack"})
		if !errors.Is(err, ErrUnsafeFile) {
			t.Fatalf("collect() error = %v, want ErrUnsafeFile", err)
		}
	})

	t.Run("PackDir parent symlink", func(t *testing.T) {
		projectDir := t.TempDir()
		realParent := filepath.Join(projectDir, "real-parent")
		if err := os.MkdirAll(filepath.Join(realParent, "pack"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(realParent, filepath.Join(projectDir, "linked-parent")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		_, err := collect(Config{ProjectDir: projectDir, PackDir: "linked-parent/pack"})
		if !errors.Is(err, ErrUnsafeFile) {
			t.Fatalf("collect() error = %v, want ErrUnsafeFile", err)
		}
	})

	t.Run("listed directory", func(t *testing.T) {
		projectDir := t.TempDir()
		if err := os.Mkdir(filepath.Join(projectDir, "directory"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := collect(Config{ProjectDir: projectDir, ProjectFiles: []string{"directory"}})
		if !errors.Is(err, ErrUnsafeFile) {
			t.Fatalf("collect() error = %v, want ErrUnsafeFile", err)
		}
	})
}

func TestCollectCanonicalizesConfiguredRootPaths(t *testing.T) {
	container := t.TempDir()
	realRoot := filepath.Join(container, "real")
	projectDir := filepath.Join(realRoot, "project")
	writeArchiveTestFile(t, filepath.Join(projectDir, "main.go"), "main", 0o600)
	if err := os.Symlink(realRoot, filepath.Join(container, "alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	snapshot, err := collect(Config{
		ProjectDir:   filepath.Join(container, "alias", "project"),
		ProjectFiles: []string{"main.go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshot.entries; len(got) != 1 {
		t.Fatalf("entries = %#v, want one entry", got)
	}
}

func TestOpenSafeRootRejectsReplacementAfterObservation(t *testing.T) {
	container := t.TempDir()
	rootPath := filepath.Join(container, "root")
	if err := os.Mkdir(rootPath, 0o755); err != nil {
		t.Fatal(err)
	}
	observation, err := observeRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(rootPath, filepath.Join(container, "original-root")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(rootPath, 0o755); err != nil {
		t.Fatal(err)
	}

	root, err := openSafeRoot(observation.path, observation.info)
	if root != nil {
		_ = root.Close()
	}
	if !errors.Is(err, ErrUnsafeFile) {
		t.Fatalf("openSafeRoot() error = %v, want ErrUnsafeFile", err)
	}
}

func TestCollectRejectsOutputsWithinRecursiveRoots(t *testing.T) {
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, "pack"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(projectDir, "pack"), filepath.Join(projectDir, "pack-alias")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	base := Config{
		ProjectDir: projectDir,
		PackDir:    "pack",
	}
	tests := []struct {
		name        string
		output      string
		finalOutput string
	}{
		{name: "pack root", output: filepath.Join(projectDir, "pack")},
		{name: "pack descendant missing", output: filepath.Join(projectDir, "pack", "new", "out.zip")},
		{name: "pack symlink alias", output: filepath.Join(projectDir, "pack-alias", "out.zip")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := base
			config.Output = test.output
			config.FinalOutput = test.finalOutput
			_, err := collect(config)
			if !errors.Is(err, ErrInvalidPath) {
				t.Fatalf("collect() error = %v, want ErrInvalidPath", err)
			}
		})
	}

	allowed := base
	allowed.Output = filepath.Join(t.TempDir(), "out.zip")
	if _, err := collect(allowed); err != nil {
		t.Fatalf("collect() with outside output: %v", err)
	}
}

func TestCollectEnforcesLimits(t *testing.T) {
	projectDir := t.TempDir()
	writeArchiveTestFile(t, filepath.Join(projectDir, "one"), "123", 0o600)
	writeArchiveTestFile(t, filepath.Join(projectDir, "two"), "456", 0o600)

	tests := []struct {
		name   string
		limits Limits
		files  []string
	}{
		{name: "entries", limits: Limits{MaxEntries: 1}, files: []string{"one", "two"}},
		{name: "one file", limits: Limits{MaxFileBytes: 2}, files: []string{"one"}},
		{name: "total", limits: Limits{MaxTotalBytes: 5}, files: []string{"one", "two"}},
		{name: "negative", limits: Limits{MaxEntries: -1}, files: []string{"one"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := collect(Config{ProjectDir: projectDir, ProjectFiles: test.files, Limits: test.limits})
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("collect() error = %v, want ErrLimit", err)
			}
		})
	}

	reference, _, err := archiveBytes(Config{ProjectDir: projectDir, ProjectFiles: []string{"one"}})
	if err != nil {
		t.Fatal(err)
	}
	exactSnapshot, err := collect(Config{
		ProjectDir:   projectDir,
		ProjectFiles: []string{"one"},
		Limits:       Limits{MaxArchiveBytes: int64(len(reference))},
	})
	if err != nil {
		t.Fatal(err)
	}
	var exactArchive bytes.Buffer
	_, err = exactSnapshot.writeZIP(&exactArchive)
	if err != nil {
		t.Fatalf("writeZIP() at exact archive limit: %v", err)
	}
	exact := exactArchive.Bytes()
	if !bytes.Equal(exact, reference) {
		t.Fatal("archive changed when exact archive limit was applied")
	}
	overSnapshot, err := collect(Config{
		ProjectDir:   projectDir,
		ProjectFiles: []string{"one"},
		Limits:       Limits{MaxArchiveBytes: int64(len(reference) - 1)},
	})
	if err != nil {
		t.Fatal(err)
	}
	var overArchive bytes.Buffer
	if _, err := overSnapshot.writeZIP(&overArchive); !errors.Is(err, ErrLimit) {
		t.Fatalf("writeZIP() error = %v, want ErrLimit", err)
	}
}

func TestArchiveRejectsInvalidInputsAndWriterFailures(t *testing.T) {
	if digest, err := WriteArchive(io.Discard, Config{}); err == nil || digest != (Digest{}) {
		t.Fatalf("invalid collection = %s, %v", digest, err)
	}
	limits, err := resolveLimits(Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name     string
		snapshot *snapshot
		writer   io.Writer
		want     string
	}{
		{"nil snapshot", nil, io.Discard, "nil snapshot"},
		{"nil writer", &snapshot{limits: limits}, nil, "nil writer"},
		{"long entry name", &snapshot{limits: limits, entries: []collectedEntry{{name: strings.Repeat("x", 65536)}}}, io.Discard, "create ZIP entry"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if digest, err := tt.snapshot.writeZIP(tt.writer); err == nil || !strings.Contains(err.Error(), tt.want) || digest != (Digest{}) {
				t.Fatalf("writeZIP = %s, %v, want %q", digest, err, tt.want)
			}
		})
	}
	sentinel := errors.New("destination unavailable")
	data := make([]byte, 256<<10)
	_, _ = rand.New(rand.NewSource(1)).Read(data)
	collected := &snapshot{limits: limits, entries: []collectedEntry{{name: "large.bin", data: data}}}
	if digest, err := collected.writeZIP(archiveTestWriter{err: sentinel}); !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "write ZIP entry") || digest != (Digest{}) {
		t.Fatalf("streaming writer failure = %s, %v", digest, err)
	}
	writer := archiveLimitWriter{writer: archiveTestWriter{}, remaining: 10}
	if n, err := writer.Write([]byte("abc")); n != 2 || !errors.Is(err, io.ErrShortWrite) || writer.remaining != 8 {
		t.Fatalf("short write = %d, %v, remaining %d", n, err, writer.remaining)
	}
}

func TestArchiveInputFailuresPreserveErrorKinds(t *testing.T) {
	root := t.TempDir()
	writeArchiveTestFile(t, filepath.Join(root, "file"), "content", 0600)
	for _, cfg := range []Config{
		{ProjectDir: filepath.Join(root, "missing")},
		{ProjectDir: filepath.Join(root, "file")},
		{ProjectDir: root, IncludeConfig: true},
		{ProjectDir: root, PackDir: "missing"},
		{ProjectDir: root, PackDir: "../escape"},
		{ProjectDir: root, IncludeConfig: true, ConfigBytes: []byte("large"), Limits: Limits{MaxFileBytes: 1}},
	} {
		if _, err := collect(cfg); err == nil {
			t.Errorf("invalid config accepted: %#v", cfg)
		}
	}
	for _, limits := range []Limits{{MaxFileBytes: 1<<63 - 1}, {MaxTotalBytes: 1<<63 - 1}} {
		if _, err := resolveLimits(limits); !errors.Is(err, ErrLimit) {
			t.Errorf("overflow allowance accepted: %v", err)
		}
	}
	collector := newCollector(resolvedLimits{maxEntries: 10})
	if err := collector.reserveEntry("../escape"); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("unsafe entry = %v", err)
	}
	for _, name := range []string{"//host/share", `\\host\share`, "c:/file", `C:\file`} {
		if _, err := validateRelativePath(name, "entry"); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("Windows absolute path missed: %q", name)
		}
	}
	if isSameOrWithin("relative", root) {
		t.Fatal("mixed absolute and relative paths considered within")
	}
	for _, tt := range []struct{ output, pack, want string }{
		{filepath.Join(root, "bad\x00"), "", "canonicalize Output"},
		{"", filepath.Join(root, "bad\x00"), "canonicalize input root"},
	} {
		if err := validateOutputs(root, tt.output, "", tt.pack); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Fatalf("output validation = %v", err)
		}
	}
}

func TestReadRegularFileRejectsUnusableHandles(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "source")
	writeArchiveTestFile(t, path, "content", 0600)
	for _, kind := range []string{"closed", "directory", "write only", "partial read"} {
		t.Run(kind, func(t *testing.T) {
			name, flag := path, os.O_RDONLY
			if kind == "directory" {
				name = root
			}
			if kind == "write only" {
				flag = os.O_WRONLY
			}
			f, err := os.OpenFile(name, flag, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if kind == "closed" {
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			if kind == "partial read" {
				if _, err := f.Seek(1, io.SeekStart); err != nil {
					t.Fatal(err)
				}
			}
			_, err = readRegularFile(f, "source", 100, 100)
			if err == nil {
				t.Fatal("unusable source accepted")
			}
			if (kind == "directory" || kind == "partial read") && !errors.Is(err, ErrUnsafeFile) {
				t.Fatalf("unsafe source error = %v", err)
			}
		})
	}
}

func TestArchiveRecursiveFailuresAndRelativeOutput(t *testing.T) {
	root := t.TempDir()
	writeArchiveTestFile(t, filepath.Join(root, "pack", "nested", "asset"), "large", 0600)
	if _, err := collect(Config{ProjectDir: root, PackDir: "pack", Output: "pack/output.zip"}); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("relative output within pack = %v", err)
	}
	if _, err := collect(Config{ProjectDir: root, PackDir: "pack", Limits: Limits{MaxFileBytes: 1}}); !errors.Is(err, ErrLimit) {
		t.Fatalf("nested asset size error = %v", err)
	}
	broken := filepath.Join(root, "broken-link")
	if err := os.Symlink(filepath.Join(root, "missing"), broken); err != nil {
		t.Skip(err)
	}
	if _, err := canonicalFilesystemPath(broken); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dangling output link = %v", err)
	}
}

func (w archiveTestWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	return len(p) - 1, nil
}

func assertReservedCollectorName(t *testing.T, collector *collector) {
	t.Helper()
	for _, test := range []struct{ name, diagnostic string }{
		{"Reserved", `duplicate path "Reserved" (already declared as "Reserved")`},
		{"reserved", `case-folded paths "Reserved" and "reserved"`},
	} {
		err := collector.addData(test.name, nil)
		if want := ErrCollision.Error() + ": " + test.diagnostic; !errors.Is(err, ErrCollision) || err.Error() != want {
			t.Fatalf("addData(%q) after failed addition = %v, want %s", test.name, err, want)
		}
	}
}

func writeArchiveTestFile(t *testing.T, name, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(name, mode); err != nil {
		t.Fatal(err)
	}
}

func archiveBytes(cfg Config) ([]byte, Digest, error) {
	var output bytes.Buffer
	digest, err := WriteArchive(&output, cfg)
	return output.Bytes(), digest, err
}

func assertArchiveTestFile(t *testing.T, name, want string) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(data); got != want {
		t.Fatalf("file %q = %q, want %q", name, got, want)
	}
}
