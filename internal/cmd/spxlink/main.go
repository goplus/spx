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

// Command spxlink is the small global spx dispatcher installed by make link.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxlink"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/spxcli"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	cmd, err := dispatch(args)
	if err == nil && cmd != nil {
		if runtime.GOOS == "windows" {
			err = cmd.Run()
		} else {
			err = syscall.Exec(cmd.Path, cmd.Args, cmd.Environ())
		}
	}
	return exitCode(err)
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		return exit.ExitCode()
	}
	fmt.Fprintln(os.Stderr, "spx:", err)
	return 1
}

// dispatch handles use locally and prepares other commands for the selected CLI.
func dispatch(args []string) (*exec.Cmd, error) {
	registry, err := spxlink.Open()
	if err != nil {
		return nil, err
	}
	cwd, err := fileutil.CanonicalPath(".")
	if err != nil {
		return nil, err
	}
	if len(args) > 0 && args[0] == "use" {
		if len(args) > 2 {
			return nil, errors.New("usage: spx use [worktree]")
		}
		if len(args) == 2 {
			cwd, err = fileutil.CanonicalPath(args[1])
			if err != nil {
				return nil, err
			}
		}
		root := spxpath.CheckoutRoot(cwd)
		if err := registry.Use(root); err != nil {
			return nil, err
		}
		fmt.Println("Default SPX checkout:", root)
		return nil, nil
	}
	target, err := projectDir(projectPath(args))
	if err != nil {
		return nil, err
	}
	cli, err := registry.Resolve(target, cwd, os.Getenv("SPX_BIN"))
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if err := checkDispatchTarget(self, cli); err != nil {
		return nil, err
	}
	cmd := exec.Command(cli, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd, nil
}

// The dispatcher and CLI can be hard links with different names.
func checkDispatchTarget(self, cli string) error {
	src, err := os.Stat(self)
	if err != nil {
		return err
	}
	dest, err := os.Stat(cli)
	if err != nil {
		return err
	}
	if os.SameFile(src, dest) {
		return errors.New("SPX_BIN points to the global dispatcher; select a worktree installation")
	}
	return nil
}

// init can create a project beneath a symlinked worktree.
func projectDir(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	dir, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for {
		real, err := filepath.EvalSymlinks(dir)
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return real, err
		}
		dir = filepath.Dir(dir)
	}
}

func projectPath(args []string) string {
	if len(args) == 0 {
		return ""
	}
	flags := flag.NewFlagSet("spx", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var opts spxcli.Options
	opts.Bind(flags)
	// The selected CLI owns diagnostics and may support newer flags.
	if err := opts.Parse(flags, args[0], args[1:]); err == nil && args[0] == "init" {
		_ = opts.ValidateProjectPath(flags)
	}
	if opts.Path == "." {
		return ""
	}
	return opts.Path
}
