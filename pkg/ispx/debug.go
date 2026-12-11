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

package ispx

import (
	"github.com/goplus/ixgo"
	"golang.org/x/tools/go/ssa"
)

// ScriptDebugger observes each executed SSA debug reference. A debugger may
// implement Bind([]byte, *ssa.Package) to inspect a successful build, or
// LoadScript(*ixgo.Context, []byte) (*ssa.Package, func(), error) to instrument
// the source and return a callback that binds its final, optimized SSA.
// Enter and Leave track interpreted calls. A debugger that pauses execution
// should implement Unbind() to release its callbacks on shutdown or rebuild.
type ScriptDebugger interface {
	Debug(info *ixgo.DebugInfo)
}

type debuggerBinding struct {
	unbind  func()
	started bool // Run can leave script callbacks installed after it returns.
}

// WithScriptDebugger generates SSA debug references for this interpreter.
func WithScriptDebugger(debugger ScriptDebugger) InitOption {
	return func(options *initOptions) { options.debugger = debugger }
}

func installScriptDebugger(ctx *ixgo.Context, debugger ScriptDebugger) {
	if debugger == nil {
		return
	}
	ctx.SetDebug(debugger.Debug)
	if hooks, ok := debugger.(interface {
		Enter(*ixgo.FuncInfo)
		Leave(*ixgo.FuncInfo)
	}); ok {
		ctx.SetFuncHook(hooks.Enter, hooks.Leave)
	}
}

func loadScript(ctx *ixgo.Context, source []byte, debugger ScriptDebugger) (*ssa.Package, func(), error) {
	if loader, ok := debugger.(interface {
		LoadScript(*ixgo.Context, []byte) (*ssa.Package, func(), error)
	}); ok {
		return loader.LoadScript(ctx, source)
	}
	pkg, err := ctx.LoadFile("main.go", source)
	return pkg, nil, err
}

func (b *debuggerBinding) publish(debugger ScriptDebugger, source []byte, pkg *ssa.Package, bind func()) {
	if bind != nil {
		bind()
	} else if d, ok := debugger.(interface{ Bind([]byte, *ssa.Package) }); ok {
		d.Bind(source, pkg)
	}
	if d, ok := debugger.(interface{ Unbind() }); ok {
		*b = debuggerBinding{unbind: d.Unbind}
	}
}
