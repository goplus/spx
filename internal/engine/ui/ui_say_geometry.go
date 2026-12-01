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

package ui

import (
	"math"

	"github.com/goplus/spbase/mathf"
)

func validWindowScale(windowScale float64) float64 {
	if windowScale <= 0 {
		return 1
	}
	return windowScale
}

func calculateSayRenderScale(
	winSize mathf.Vec2,
	baseSize mathf.Vec2,
	cameraZoom mathf.Vec2,
	windowScale float64,
) mathf.Vec2 {
	windowScale = validWindowScale(windowScale)
	uniformScale := 1.0
	if baseSize.X > 0 && baseSize.Y > 0 {
		scaleVec := winSize.Div(baseSize)
		uniformScale = math.Min(float64(scaleVec.X), float64(scaleVec.Y))
	}
	return cameraZoom.Divf(windowScale).Mulf(uniformScale)
}

func clampFloat64(value, minimum, maximum float64) float64 {
	if maximum < minimum {
		return minimum
	}
	return math.Max(minimum, math.Min(value, maximum))
}
