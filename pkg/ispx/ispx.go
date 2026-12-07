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

package ispx

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sync"

	"github.com/goplus/ixgo"
	"github.com/goplus/ixgo/transform"
	"github.com/goplus/ixgo/xgobuild"
	"github.com/goplus/mod/modfile"
	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/spxproject"
	"github.com/goplus/spx/v4/pkg/ispx/internal/memfs"
)

var (
	mu          sync.Mutex
	ixgoCtx     *ixgo.Context
	ixgoInterp  *ixgo.Interp
	runDone     chan struct{}
	optimizeSSA bool
)

var preloadImportPaths = []string{
	"fmt",
	"io",
	"io/fs",
	"math",
	"os",
	"reflect",
	"strconv",
	"strings",
	"sync",
	"sync/atomic",
	"time",
	spxPackagePath,
	"github.com/goplus/spx/v4/pkg/scratchcompat",
	"github.com/qiniu/x/osx",
	"github.com/qiniu/x/stringslice",
	"github.com/qiniu/x/stringutil",
	"github.com/qiniu/x/xgo",
	"github.com/qiniu/x/xgo/ng",
}

// ixgo needs an interpreted version of the generic XGo widget lookup hook.
// See https://github.com/goplus/builder/issues/765#issuecomment-2313915805.
const widgetLookupPatch = `
package spx

import . "` + spxPackagePath + `"

func XGot_Game_XGox_GetWidget[T any](sg ShapeGetter, name WidgetName) *T {
	widget, ok := GetWidget(sg, name).(any).(*T)
	if !ok {
		panic("GetWidget: type mismatch - " + name)
	}
	return widget
}
`

// InitOption configures interpreter initialization.
type InitOption func(*initOptions)

type initOptions struct {
	optimizeSSA bool
}

// WithSSAOptimization enables ixgo's default SSA transformation pipeline before
// creating the interpreter.
func WithSSAOptimization() InitOption {
	return func(options *initOptions) {
		options.optimizeSSA = true
	}
}

// ConfigureFilesystemRoots sets strict project and asset roots before Init.
func ConfigureFilesystemRoots(projectDir, assetDir string) error {
	mu.Lock()
	defer mu.Unlock()
	if ixgoCtx != nil {
		return fmt.Errorf("ispx: filesystem roots must be configured before Init")
	}
	return engine.SetFilesystemRoots(projectDir, assetDir)
}

// Init initializes the interpreter once. A nil ctx selects the defaults from
// [NewContext]. If ctx.Lookup is nil, Init installs the platform callback
// for locating the source directory of an import.
// The caller must leave ctx unchanged after initialization.
func Init(ctx *ixgo.Context, options ...InitOption) error {
	mu.Lock()
	defer mu.Unlock()

	if ixgoCtx != nil {
		panic("ispx: already initialized")
	}

	var opts initOptions
	for _, option := range options {
		option(&opts)
	}

	if ctx == nil {
		ctx = NewContext(ixgo.SupportMultipleInterp | ixgo.EnableCachedReg | xgobuild.StaticLoad)
	}
	if ctx.Lookup == nil {
		ctx.Lookup = lookupImportDir
	}
	ctx.SetPanic(logRuntimePanic)

	for _, path := range preloadImportPaths {
		ctx.Loader.Import(path)
	}

	if err := ctx.RegisterPatch(spxPackagePath, widgetLookupPatch); err != nil {
		return fmt.Errorf("failed to register spx patch: %w", err)
	}

	ixgoCtx = ctx
	optimizeSSA = opts.optimizeSSA
	return nil
}

// Build builds the spx code from the provided files into the interpreter.
func Build(files map[string][]byte) error {
	return BuildFS(memfs.FS(files))
}

// BuildFS builds from a borrowed file system that must remain usable while the
// Engine can load project resources.
//
// The last .spx project declaration in the root gox.mod selects the class
// framework for the build. BuildFS reads gop.mod if gox.mod is absent. The
// build defaults to the spx module's class framework.
func BuildFS(fsys fs.FS) error {
	stopRunAndLock()
	defer mu.Unlock()

	if ixgoCtx == nil {
		panic("ispx: not initialized")
	}

	// Release previous interpreter resources if any.
	if ixgoInterp != nil {
		ixgoInterp.UnsafeRelease()
		ixgoInterp = nil
	}

	project, err := loadProject(fsys)
	if err != nil {
		return fmt.Errorf("failed to load XGo project metadata: %w", err)
	}
	compiler := xgobuild.NewContext(ixgoCtx)
	compiler.LookupClass = classLookup(project)
	source, err := compiler.BuildFSDir(parserFS{fsys}, ".")
	if err != nil {
		return fmt.Errorf("failed to build XGo source: %w", err)
	}

	pkg, err := ixgoCtx.LoadFile("main.go", source)
	if err != nil {
		return fmt.Errorf("failed to load XGo source: %w", err)
	}
	if optimizeSSA {
		if err := transform.Transform(pkg); err != nil {
			return fmt.Errorf("failed to transform SSA: %w", err)
		}
	}

	interp, err := ixgoCtx.NewInterp(pkg)
	if err != nil {
		return fmt.Errorf("failed to create interp: %w", err)
	}

	// Project resources are loaded lazily from Engine callbacks, so publish
	// the new schema only after every fallible build step has succeeded. A
	// failed rebuild must not replace a previously working resource source.
	spxfs.RegisterSchema("", func(path string) (spxfs.Dir, error) {
		return newResourceDir(fsys, path), nil
	})
	ixgoInterp = interp
	return nil
}

// loadProject selects the .spx class framework for a build.
func loadProject(fsys fs.FS) (*modfile.Project, error) {
	for _, name := range []string{"gox.mod", "gop.mod"} {
		data, err := fs.ReadFile(fsys, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		metadata, err := spxproject.Parse(name, data, modfile.ParseLax)
		if err != nil {
			return nil, err
		}
		for _, project := range slices.Backward(metadata.Projects) {
			if project.Ext == ".spx" {
				return project, nil
			}
		}
		break
	}
	return spxproject.Default(), nil
}

// classLookup resolves classfile extensions for a single spx build.
func classLookup(project *modfile.Project) func(string) (*modfile.Project, bool) {
	return func(ext string) (*modfile.Project, bool) {
		if ext == project.Ext {
			return project, true
		}
		for _, work := range project.Works {
			if ext == work.Ext {
				return project, true
			}
		}
		return nil, false
	}
}

// Run runs the interpreter. It blocks until the interpreter exits. After it
// returns, the interpreter must be rebuilt before running again.
func Run() (exitCode int, err error) {
	mu.Lock()
	if ixgoInterp == nil {
		mu.Unlock()
		panic("ispx: not built")
	}
	if runDone != nil {
		mu.Unlock()
		panic("ispx: already running")
	}
	ctx, interp := ixgoCtx, ixgoInterp
	runDone = make(chan struct{})
	mu.Unlock()

	defer func() {
		mu.Lock()
		close(runDone)
		runDone = nil
		mu.Unlock()
	}()

	return ctx.RunInterp(interp, "main.go", nil)
}

// Shutdown requests the game to stop and waits for it to exit.
func Shutdown() error {
	stopRunAndLock()
	mu.Unlock()
	return nil
}

// stopRunAndLock requests exit for any active Run and returns with mu held.
func stopRunAndLock() {
	mu.Lock()
	for runDone != nil {
		done := runDone
		mu.Unlock()

		engine.RequestExit(0)
		<-done

		mu.Lock()
	}
}
