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

package main

import (
	"embed"
	"os"

	"github.com/goplus/spx/v4/cmd/spx/internal/command"
	"github.com/goplus/spx/v4/internal/release"
	"github.com/goplus/spx/v4/internal/scaffold"
	"github.com/goplus/spx/v4/internal/spxdebug/adapter"
)

//go:generate go run ../../.github/cmd/generate-runtime-templates

var (
	//go:embed template/platform/*
	platformFS embed.FS

	//go:embed template/project/*
	projectFS embed.FS

	//go:embed appname.txt
	appName string
)

func main() {
	cmd := &command.CmdTool{
		ServerPort:    8005,
		PlatformFS:    platformFS,
		GoModTemplate: scaffold.GoMod(),
	}
	err := cmd.RunCmd(appName, appName, release.DefaultRuntimeLock().RuntimeVersion, projectFS, "template/project", "project")
	if err != nil {
		if cmd.Args.CmdName == "run" && cmd.Args.ScriptDebug {
			os.Exit(adapter.ExitCode(err))
		}
		os.Exit(1)
	}
}
