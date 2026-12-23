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

package command

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/goplus/spx/v4/internal/spxcli"
)

type ExtraArgs = spxcli.Options

// ShowHelpInfo prints usage.
func (cmd *CmdTool) ShowHelpInfo() {
	cmdName := cmd.AppName
	version := cmd.Version
	fmt.Printf("%s Version = %s\n\nUsage:\n\n    %s <command> [arguments]\n\nAvailable commands:\n", cmdName, version, cmdName)
	group := ""
	for _, spec := range commandSpecs {
		if spec.hidden {
			continue
		}
		if spec.group != group {
			group = spec.group
			fmt.Printf("\n    %s:\n", group)
		}
		fmt.Printf("    - %-17s # %s\n", spec.name, spec.summary)
	}
	msg := `
Examples:

    #CMDNAME init                         # Create a project in current path
    #CMDNAME init ./test/demo01           # Create a project at path ./test/demo01
    #CMDNAME run --path ./myproject       # Run project in interpreted mode
    #CMDNAME runnative --path ./myproject # Run project with the native PC runtime
    #CMDNAME build --servermode           # Build in server mode
    #CMDNAME runweb ./myproject           # Preview a project in a browser
    #CMDNAME runweb --watch               # Reload after project edits
    #CMDNAME runweb --port 8107 --no-browser
    #CMDNAME use ./spx-dev                # Choose the default SPX worktree
    #CMDNAME which                        # Show the selected CLI
    #CMDNAME buildtinygo                  # Build TinyGo static library for ESP32
    #CMDNAME buildlauncher --path ./game # Build ./game/.builds/game
    #CMDNAME exportminigame -build=fast   # Export minigame without compression (faster)
    #CMDNAME export --fullscreen          # Export with fullscreen mode
	`
	fmt.Println(strings.ReplaceAll(msg, "#CMDNAME", cmdName))

	fmt.Println("Available Arguments:")
	flag.PrintDefaults()
}

// initializeFlags binds CLI flags.
func (cmd *CmdTool) initializeFlags() *bool {
	return cmd.Args.Bind(flag.CommandLine)
}

// parseCommandLineArgs parses flags and selects the command.
func (cmd *CmdTool) parseCommandLineArgs(help *bool) error {
	if len(os.Args) < 2 {
		cmd.Args.CmdName = "help"
		return nil
	}
	name := os.Args[1]
	switch name {
	case "h", "-h", "--help":
		name = "help"
	case "--version":
		name = "version"
	}
	if err := cmd.Args.Parse(flag.CommandLine, name, os.Args[2:]); err != nil {
		return err
	}
	if *help {
		cmd.Args.CmdName = "help"
		return nil
	}
	if cmd.Args.Watch && name != "runweb" {
		return fmt.Errorf("--watch is only supported by runweb")
	}
	if cmd.Args.Port != 0 && cmd.Args.ServerAddr != "" {
		return fmt.Errorf("choose either --port or --serveraddr")
	}
	return nil
}
