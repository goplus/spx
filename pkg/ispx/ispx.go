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
	"sync"

	"github.com/goplus/ixgo"
	"github.com/goplus/ixgo/transform"
	"github.com/goplus/ixgo/xgobuild"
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
// [NewContext]. A nil ctx.Lookup adds no external import directories.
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
		ctx.Lookup = func(string, string) (string, bool) { return "", false }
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
// It selects the class framework as described in [BuildFS].
func Build(files map[string][]byte) error {
	return BuildFS(memfs.FS(files))
}

// BuildFS builds from a borrowed file system that must remain usable while the
// Engine can load project resources.
//
// BuildFS uses the last project that declares .spx as a project or work
// class in the root gox.mod. It reads gop.mod only if gox.mod is absent.
// Without a .spx declaration it uses the spx module's embedded framework.
// Global xgobuild registrations do not apply. Hosts that customize the
// framework must supply the complete declaration, including automatic imports.
func BuildFS(fsys fs.FS) error {
	return buildFS(fsys, nil)
}

// buildFS lets the Web bridge copy additional sources after resolving the
// framework, without parsing the project metadata twice.
func buildFS(fsys fs.FS, loadSources func(spxproject.Classes) error) error {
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

	classes, err := loadProject(fsys)
	if err != nil {
		return fmt.Errorf("failed to load XGo project metadata: %w", err)
	}
	if loadSources != nil {
		if err := loadSources(classes); err != nil {
			return fmt.Errorf("failed to load source files: %w", err)
		}
	}

	source, err := buildSource(ixgoCtx, fsys, classes)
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
func loadProject(fsys fs.FS) (spxproject.Classes, error) {
	for _, name := range []string{"gox.mod", "gop.mod"} {
		data, err := fs.ReadFile(fsys, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		classes, err := spxproject.Parse(name, data)
		if err != nil || classes != nil {
			return classes, err
		}
		break
	}
	return spxproject.Default(), nil
}

// buildSource scopes classfile lookup to one compilation.
func buildSource(ctx *ixgo.Context, fsys fs.FS, classes spxproject.Classes) ([]byte, error) {
	compiler := xgobuild.NewContext(ctx)
	compiler.LookupClass = classes.LookupClass
	return compiler.BuildFSDir(parserFS{fsys}, ".")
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
