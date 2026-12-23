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
	"flag"
	"fmt"
	"os"

	"github.com/goplus/spx/v4/internal/base/webmode"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/tool"
)

func Run(args []string) error {
	run, err := parseCommand(args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	root, err := shared.FindRepoRoot()
	if err != nil {
		return err
	}
	return run(shared.CommandRunner{RepoRoot: root})
}

// Parse and validate flags before looking up the checkout or installing tools.
func parseCommand(args []string) (func(shared.ScriptRunner) error, error) {
	if len(args) == 0 {
		printRuntimeUsage()
		return nil, shared.ErrUsage
	}
	name := args[0]
	fs := flag.NewFlagSet("runtime "+name, flag.ContinueOnError)
	var run func(shared.ScriptRunner) error
	var usage string
	var mode *string
	switch name {
	case "build-wasm":
		usage = " [--opt]"
		compress := fs.Bool("opt", false, "compress wasm artifacts with brotli after building")
		run = func(r shared.ScriptRunner) error {
			root := r.RepoRootDir()
			if err := tool.InstallWeb(root); err != nil || !*compress {
				return err
			}
			return compressWasmArtifacts(root)
		}
	case "compress-wasm":
		run = func(r shared.ScriptRunner) error { return compressWasmArtifacts(r.RepoRootDir()) }
	case "export-pack":
		usage = " [--engine-asset-dir path]"
		dir := fs.String("engine-asset-dir", "", "read Linux/amd64 engine assets from a local directory")
		run = func(r shared.ScriptRunner) error { return exportPackFromAssets(*dir, r) }
	case "export-web", "export-web-template":
		usage = " [--mode normal|minigame|miniprogram]"
		mode = fs.String("mode", webmode.Normal, "web mode: normal, minigame, or miniprogram")
		run = func(r shared.ScriptRunner) error {
			if name == "export-web-template" {
				return ExportWebTemplate(*mode, r)
			}
			if err := tool.InstallWeb(r.RepoRootDir()); err != nil {
				return err
			}
			return ExportWebBundle(*mode, r)
		}
	case "help", "-h", "--help":
		printRuntimeUsage()
		return nil, flag.ErrHelp
	default:
		printRuntimeUsage()
		return nil, fmt.Errorf("unknown runtime command %q", name)
	}
	fs.Usage = func() { fmt.Fprintln(fs.Output(), "Usage: buildctl "+fs.Name()+usage) }
	if err := shared.ParseFlags(fs, args[1:]); err != nil {
		return nil, err
	}
	if mode != nil {
		if err := webmode.Validate(*mode); err != nil {
			return nil, err
		}
	}
	return run, nil
}

func printRuntimeUsage() {
	fmt.Fprintln(os.Stderr, `Usage: buildctl runtime <build-wasm|compress-wasm|export-pack|export-web|export-web-template> [options]

Commands:
  build-wasm           Build ispx.wasm assets
  compress-wasm        Compress prebuilt web wasm assets with brotli
  export-pack          Export runtime asset bundle
  export-web           Export web runtime bundles
  export-web-template  Export web runtime template bundles`)
}
