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

// Package spxcli defines the flags shared by the launcher and the SPX CLI.
package spxcli

import (
	"flag"
	"fmt"
	"strings"

	"github.com/goplus/spx/v4/internal/webserver"
)

// Options stores CLI values. Bind supplies CLI defaults; the zero
// value represents empty options for direct command callers.
type Options struct {
	CmdName         string
	Path            string
	ServerAddr      string
	Port            int
	NoBrowser       bool
	Watch           bool
	ServerMode      bool
	ControllerName  string
	HeadlessMode    bool
	Arch            string
	OnlyServer      bool
	OnlyClient      bool
	Tags            string
	Target          string
	NoMap           bool
	Install         bool
	DebugWebService bool
	FullScreen      bool
	Build           string
	Mode            string
	Movie           bool
	Verbose         bool
	Output          string
}

// RuntimeArgs returns the arguments forwarded to the runtime, omitting build flags.
func (o *Options) RuntimeArgs() []string {
	var args []string
	if o.Path != "" {
		args = append(args, "--path", o.Path)
	}
	if o.ServerAddr != "" {
		args = append(args, "-serveraddr", o.ServerAddr)
	}
	if o.Port != 0 {
		args = append(args, fmt.Sprintf("--port=%d", o.Port))
	}
	addFlag := func(name string, enabled bool) {
		if enabled {
			args = append(args, name)
		}
	}
	addFlag("--no-browser", o.NoBrowser)
	addFlag("--watch", o.Watch)
	addFlag("-servermode", o.ServerMode)
	if o.ControllerName != "" {
		args = append(args, "-controller", o.ControllerName)
	}
	addFlag("--headless", o.HeadlessMode)
	addFlag("--nomap", o.NoMap)
	addFlag("--debugweb", o.DebugWebService)
	addFlag("--fullscreen", o.FullScreen)
	addFlag("-v", o.Verbose)
	return args
}

func (o *Options) WithBuildTags(args ...string) []string {
	if o.Tags == "" {
		return args
	}
	return append(args, "-tags="+o.Tags)
}

// Bind adds the command flags and returns the help flag.
func (o *Options) Bind(f *flag.FlagSet) *bool {
	help := f.Bool("h", false, "show help information")
	f.BoolVar(help, "help", false, "show help information")

	webserver.RegisterPort(f, &o.Port)
	f.BoolVar(&o.Watch, "watch", false, "reload the Web preview after script or asset changes")
	f.BoolVar(&o.NoBrowser, "no-browser", false, "serve without opening a browser")
	f.StringVar(&o.ServerAddr, "serveraddr", "", "server address")
	o.Path = "."
	var pathSet bool
	f.Func("path", "project path (default: current directory)", func(value string) error {
		if pathSet {
			return fmt.Errorf("specify a project path only once")
		}
		pathSet, o.Path = true, value
		return nil
	})
	f.StringVar(&o.ControllerName, "controller", "", "controller's type name")
	f.BoolVar(&o.ServerMode, "servermode", false, "server mode")
	f.BoolVar(&o.HeadlessMode, "headless", false, "Headless Mode")
	f.StringVar(&o.Arch, "arch", "", "cpu arch")
	f.BoolVar(&o.OnlyServer, "onlys", false, "multiplayer server only")
	f.BoolVar(&o.OnlyClient, "onlyc", false, "multiplayer clients only")
	f.StringVar(&o.Tags, "tags", "", "build tags")
	f.StringVar(&o.Target, "target", "esp32", "target board (default: esp32)")
	f.BoolVar(&o.NoMap, "nomap", false, "no map mode")
	f.BoolVar(&o.Install, "install", false, "install mode")
	f.BoolVar(&o.DebugWebService, "debugweb", false, "open debug web service")
	f.BoolVar(&o.FullScreen, "fullscreen", false, "full screen")
	f.StringVar(&o.Build, "build", "normal", "build mode: normal or fast")
	f.StringVar(&o.Mode, "mode", "none", "Web template mode: normal, minigame, or miniprogram")
	f.BoolVar(&o.Movie, "movie", false, "record movie mode")
	f.BoolVar(&o.Verbose, "v", false, "print verbose information")
	f.StringVar(&o.Output, "o", "", "launcher output path (buildlauncher)")
	return help
}

// Parse accepts a leading project argument for Web preview commands.
func (o *Options) Parse(flags *flag.FlagSet, name string, args []string) error {
	o.CmdName = name
	if (name == "runweb" || name == "stopweb") && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		args = append([]string{"--path"}, args...)
	}
	return flags.Parse(args)
}

func (o *Options) ValidateProjectPath(flags *flag.FlagSet) error {
	if n := flags.NArg(); n > 0 {
		if o.CmdName != "init" {
			return fmt.Errorf("%s: unexpected arguments %q (use --path to select a project)", o.CmdName, flags.Args())
		}
		if n > 1 {
			return fmt.Errorf("init: expected at most one project path, got %d arguments", n)
		}
		var pathFlag bool
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "path" {
				pathFlag = true
			}
		})
		if pathFlag {
			return fmt.Errorf("init: specify a project path either as an argument or with --path")
		}
		o.Path = flags.Arg(0)
	}
	if o.Path == "" {
		return fmt.Errorf("%s: project path is empty", o.CmdName)
	}
	return nil
}
