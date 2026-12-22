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

// Package webserver discovers and stops only identified SPX web server processes.
package webserver

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const scriptName = "gdspx_web_server.py"

// Require a complete script basename and both ownership tags at the end of
// the invocation. A script name alone can also appear in an editor or shell.
var scriptCommandLine = regexp.MustCompile(`(?:^|[/\\\s"'])` + regexp.QuoteMeta(scriptName) +
	`["']?\s+(?:.*\s)?(--spx-project=[a-f0-9]{64})\s+(--spx-worktree=[a-f0-9]{64})\s*$`)

// Stopper keeps process discovery and identity checks on the same platform.
// A scoped stopper also checks the owner recorded in the server arguments.
type Stopper struct {
	goos      string
	owners    []string
	output    func(string, ...string) ([]byte, error)
	terminate func(int) error
}

func New(goos string) Stopper {
	return Stopper{goos: goos, output: func(name string, args ...string) ([]byte, error) {
		return exec.Command(name, args...).Output()
	}, terminate: func(pid int) error {
		process, err := os.FindProcess(pid)
		if err != nil {
			return err
		}
		return process.Kill()
	}}
}

// Use a single whitespace-free argument for each owner even on platforms
// where process inspection returns a flat, unquoted command line.
func Project(path string) string  { return "--spx-project=" + pathID(path) }
func Worktree(path string) string { return "--spx-worktree=" + pathID(path) }

func pathID(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(path))))
}

func (s Stopper) For(owners ...string) Stopper {
	s.owners = owners
	return s
}

// Matches checks the current process, even for a PID from a local state file.
func (s Stopper) Matches(pid int) bool {
	if pid <= 0 {
		return false
	}
	var output []byte
	var err error
	if s.goos == "windows" {
		query := fmt.Sprintf("(Get-CimInstance Win32_Process -Filter \"ProcessId = %d\").CommandLine", pid)
		output, err = s.powershell(query)
	} else {
		output, err = s.output("ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid))
	}
	if err != nil {
		return false
	}
	commandLine := string(output)
	if s.goos == "windows" {
		commandLine = strings.ToLower(commandLine)
	}
	match := scriptCommandLine.FindStringSubmatch(commandLine)
	if match == nil {
		return false
	}
	for _, owner := range s.owners {
		if !slices.Contains(match[1:], owner) {
			return false
		}
	}
	return true
}

func (s Stopper) Stop(pid int) (bool, error) {
	if !s.Matches(pid) {
		return false, nil
	}
	var err error
	if s.goos == "windows" {
		_, err = s.output("taskkill", "/F", "/PID", strconv.Itoa(pid))
	} else {
		err = s.terminate(pid)
	}
	if err != nil {
		return false, fmt.Errorf("stop web server %d: %w", pid, err)
	}
	return true, nil
}

// StopAll stops verified SPX servers, never all Python processes.
func (s Stopper) StopAll() error {
	var pids []int
	var err error
	if s.goos == "windows" {
		output, queryErr := s.powershell(fmt.Sprintf("Get-CimInstance Win32_Process -Filter \"CommandLine LIKE '%%%s%%'\" | Select-Object -ExpandProperty ProcessId", scriptName))
		pids, err = parsePIDs(strings.Fields(string(output))), queryErr
	} else {
		pids, err = s.unixPIDs("pgrep", "-f", scriptName)
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, pid := range pids {
		if _, err := s.Stop(pid); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s Stopper) powershell(query string) ([]byte, error) {
	return s.output("powershell", "-NoProfile", "-NonInteractive", "-Command", query)
}

// pgrep uses exit status 1 for an empty result.
func (s Stopper) unixPIDs(name string, args ...string) ([]int, error) {
	output, err := s.output(name, args...)
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok && exitErr.ExitCode() == 1 {
			return nil, nil
		}
		return nil, err
	}
	return parsePIDs(strings.Fields(string(output))), nil
}

func parsePIDs(fields []string) []int {
	var pids []int
	seen := make(map[int]bool)
	for _, field := range fields {
		pid, err := strconv.Atoi(field)
		if err == nil && pid > 0 && !seen[pid] {
			seen[pid] = true
			pids = append(pids, pid)
		}
	}
	return pids
}
