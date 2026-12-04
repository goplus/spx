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
	"cmp"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/internal/core/input"
)

func prepareInputRecording(fps float64, options ...spx.InputSessionOptions) (spx.InputSessionPreparation, error) {
	return spx.PrepareInputRecording(cmp.Or(fps, 30), options...)
}

func prepareInputReplayJSON(data []byte, options ...spx.InputSessionOptions) (spx.InputSessionPreparation, error) {
	replay, err := input.DecodeInputReplay(data)
	if err != nil {
		return spx.InputSessionPreparation{}, err
	}
	return spx.PrepareInputReplay(replay, options...)
}
