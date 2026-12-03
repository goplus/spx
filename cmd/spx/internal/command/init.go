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
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goplus/spx/v4/internal/runtimebundle"
)

const initIndex = `
{
	"map":	{
		"width":480,
		"height":360
	}
}`

const initSource = `// SPX Project Main File
// This is the entry point for your SPX project

onStart => {
	println("Hello, SPX!")
	println("Project started successfully!")
}
`

// Init creates a project in the target path.
func (cmd *CmdTool) Init() (err error) {
	target, err := filepath.Abs(cmd.Args.Path)
	if err != nil {
		return fmt.Errorf("failed to resolve target path: %w", err)
	}
	// A shared gate also covers aliases of a directory on case-insensitive
	// filesystems. Keep its sidecar out of project sources and asset archives.
	lease, err := (runtimebundle.CrossProcessLockProvider{}).AcquireExclusive(context.Background(),
		filepath.Join(runtimebundle.DefaultCacheRoot(), "init-locks", "scaffold"))
	if err != nil {
		return fmt.Errorf("lock project initialization: %w", err)
	}
	defer lease.Close()
	if err := os.MkdirAll(target, 0o755); err != nil {
		return fmt.Errorf("failed to create target directory: %w", err)
	}
	logInfof("Initializing SPX project in: %s", target)
	assets := filepath.Join(target, "assets")
	mkdirErr := os.Mkdir(assets, 0o755)
	if mkdirErr == nil {
		created, statErr := os.Lstat(assets)
		if statErr != nil {
			return statErr
		}
		defer func() {
			if err != nil {
				err = errors.Join(err, removeInitPath(assets, created))
			}
		}()
	} else if info, statErr := os.Stat(assets); statErr != nil || !info.IsDir() {
		return fmt.Errorf("failed to create assets directory: %w", mkdirErr)
	}

	files := []initFile{
		{name: "assets/index.json", contents: strings.NewReader(initIndex)},
		{name: "main.spx", contents: strings.NewReader(initSource)},
		{name: "go.mod", contents: strings.NewReader(cmd.GoModTemplate)},
	}
	for i := range files {
		f := &files[i]
		defer f.cleanup()
		if err := f.prepare(target); err != nil {
			return fmt.Errorf("failed to create %s: %w", f.name, err)
		}
	}
	if err := publishInitFiles(files); err != nil {
		return err
	}
	logInfof("Initialized SPX project successfully")
	logInfof("Run 'spx run' to start your project")
	return nil
}
