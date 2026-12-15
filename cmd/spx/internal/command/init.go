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
	lease, err := acquireInitLock(context.Background())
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
		created, statErr := initDirectoryInfo(assets)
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
		if err := f.prepare(target, files[:i]...); err != nil {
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

// Stat the open directory to capture its file ID immediately. On Windows
// Lstat defers that lookup until os.SameFile.
func initDirectoryInfo(path string) (os.FileInfo, error) {
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return dir.Stat()
}

// Share one gate across project aliases and scaffold links for each user.
// Init already uses the temp directory for backups and needs no runtime cache.
func acquireInitLock(ctx context.Context) (runtimebundle.LockLease, error) {
	return acquireProjectLock(ctx, "scaffold")
}

func acquireProjectLock(ctx context.Context, name string) (runtimebundle.LockLease, error) {
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return nil, err
	}
	dir, err := initLockDir(temp)
	if err != nil {
		return nil, err
	}
	return (runtimebundle.CrossProcessLockProvider{}).AcquireExclusive(ctx, filepath.Join(dir, name))
}
