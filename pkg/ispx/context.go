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
	"go/token"
	"reflect"
	"slices"

	"github.com/goplus/ixgo"
	"github.com/goplus/reflectx"
	"golang.org/x/tools/go/ssa"
)

//go:generate go run gen_private_interface_methods.go

const spxPackagePath = "github.com/goplus/spx/v4"

// NewContext creates an ixgo context for SPX scripts. On icall backends it
// filters private methods promoted from SPX unless a host interface needs them.
func NewContext(mode ixgo.Mode) *ixgo.Context {
	ctx := ixgo.NewContext(mode)
	newChecker := ctx.MethodChecker
	if capacity, _, _ := ixgo.IcallStat(); capacity == 0 || newChecker == nil {
		return ctx
	}
	ctx.MethodChecker = func(ctx *ixgo.Context, prog *ssa.Program) func(reflect.Type, reflectx.Method) bool {
		check := newChecker(ctx, prog)
		return func(recv reflect.Type, m reflectx.Method) bool {
			// reflectx caches positive FuncIds across builds, so the interface
			// list must be the same for every project.
			promotedPrivate := m.FuncId > 0 && m.PkgPath == spxPackagePath && !token.IsExported(m.Name)
			return check(recv, m) && (!promotedPrivate || slices.Contains(spxPrivateInterfaceMethods, m.Name))
		}
	}
	return ctx
}
