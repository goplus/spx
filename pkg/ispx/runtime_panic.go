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
	"io"
	"log/slog"
	"os"

	"github.com/goplus/ixgo"
)

var logRuntimePanic = newPanicHandler(os.Stdout)

func newPanicHandler(w io.Writer) func(*ixgo.PanicInfo) {
	logger := slog.New(slog.NewJSONHandler(w, nil))
	return func(info *ixgo.PanicInfo) {
		if info == nil {
			return
		}
		if fatal, ok := info.Error.(ixgo.FatalError); ok {
			// ixgo already reported the underlying interpreted panic.
			switch fatal.Value.(type) {
			case ixgo.RuntimeError, ixgo.PlainError, ixgo.PanicError:
				return
			}
		}
		var function string
		if fn := info.Parent(); fn != nil {
			function = fn.String()
		} else {
			function = info.String()
		}
		pos := info.Position()
		logger.Error("panic",
			"error", info.Error,
			"function", function,
			"file", pos.Filename,
			"line", pos.Line,
			"column", pos.Column,
		)
	}
}
