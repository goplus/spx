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

package runtimecmd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/release"
)

func compressWasmArtifacts(repoRoot string) error {
	binDir, err := shared.ResolveBinDir(repoRoot)
	if err != nil {
		return err
	}
	dir := spxpath.WebRuntimeDir(binDir, release.DefaultRuntimeLock().RuntimeVersion, webmode.Normal)
	engine := filepath.Join(dir, "engine.wasm")
	interpreter := filepath.Join(binDir, "ispx.wasm")
	if err := spxpath.CheckRuntimeFiles(engine, interpreter); err != nil {
		return err
	}
	if err := ensureBrotliAvailable(); err != nil {
		return err
	}
	if err := compressWithBrotli(engine); err != nil {
		return err
	}
	return compressWithBrotli(interpreter)
}

func ensureBrotliAvailable() error {
	if _, err := exec.LookPath("brotli"); err == nil {
		return nil
	}

	fmt.Fprintln(os.Stdout, "Brotli not detected. Installing...")
	switch runtime.GOOS {
	case "linux":
		if err := installBrotliLinux(); err != nil {
			return err
		}
	case "darwin":
		if err := shared.RunStreamingCommand("", "brew", "install", "brotli"); err != nil {
			return err
		}
	default:
		return fmt.Errorf("brotli is not installed and automatic installation is unsupported on %s", runtime.GOOS)
	}

	if _, err := exec.LookPath("brotli"); err != nil {
		return fmt.Errorf("brotli installation failed")
	}
	return nil
}

func installBrotliLinux() error {
	var osRelease string
	if shared.FileExists("/etc/os-release") {
		content, err := os.ReadFile("/etc/os-release")
		if err != nil {
			return err
		}
		osRelease = string(content)
	}
	available := make(map[string]bool)
	for _, name := range []string{"apt-get", "dnf", "yum"} {
		_, err := exec.LookPath(name)
		available[name] = err == nil
	}
	commands, err := brotliLinuxInstallCommands(osRelease, available)
	if err != nil {
		return err
	}
	for _, command := range commands {
		if err := shared.RunStreamingCommand("", "sudo", command...); err != nil {
			return err
		}
	}
	return nil
}

func brotliLinuxInstallCommands(osRelease string, available map[string]bool) ([][]string, error) {
	lower := strings.ToLower(osRelease)
	var manager string
	switch {
	case strings.Contains(lower, "id=ubuntu"), strings.Contains(lower, "id=debian"):
		manager = "apt-get"
	case strings.Contains(lower, "id=fedora"), strings.Contains(lower, "id=rhel"), strings.Contains(lower, "id=centos"):
		manager = "yum"
		if available["dnf"] {
			manager = "dnf"
		}
	default:
		for _, name := range []string{"apt-get", "dnf", "yum"} {
			if available[name] {
				manager = name
				break
			}
		}
	}
	if manager == "" {
		return nil, fmt.Errorf("unable to install brotli automatically on linux: no supported package manager found")
	}
	if manager == "apt-get" {
		return [][]string{{manager, "update"}, {manager, "install", "-y", "brotli"}}, nil
	}
	return [][]string{{manager, "install", "-y", "brotli"}}, nil
}

func compressWithBrotli(input string) error {
	if !shared.FileExists(input) {
		return fmt.Errorf("input file %q does not exist", input)
	}

	output := input + ".br"
	if err := os.Remove(output); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fmt.Printf("Compressing %s with brotli...\n", input)
	if err := shared.RunStreamingCommand("", "brotli", "-q", "11", "-o", output, input); err != nil {
		return err
	}
	fmt.Printf("Created %s\n", output)
	return nil
}
