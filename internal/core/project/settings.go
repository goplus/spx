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

package project

import (
	"fmt"
	"path"

	"github.com/goplus/spbase/mathf"
	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/internal/base"
	"github.com/goplus/spx/v4/internal/core/collision"
)

const (
	DefaultPathCellSize     = 16
	DefaultAudioMaxDistance = 2000
)

type LoadedBuilderProject struct {
	Config  Config
	Project ProjectConfig
	Fonts   ProjectFonts
}

// LayerSortMode uses the numeric values accepted by SetLayerSorterMode.
type LayerSortMode int64

const (
	LayerSortNone LayerSortMode = iota
	LayerSortVertical
)

type SystemSettings struct {
	LayerSortMode     LayerSortMode
	PathCellSize      mathf.Vec2
	AudioAttenuation  float64
	AudioMaxDistance  float64
	TouchByShape      bool
	PixelSamplingStep int64
	PhysicsEnabled    bool
	GlobalGravity     float64
	GlobalFriction    float64
	GlobalAirDrag     float64
}

func LoadBuilderProject(fs spxfs.Dir, gameConf *Config) (LoadedBuilderProject, error) {
	var loaded LoadedBuilderProject
	if gameConf != nil {
		loaded.Config = *gameConf
	}

	if err := LoadConfig(&loaded.Project, fs, loaded.Config.Index); err != nil {
		return LoadedBuilderProject{}, err
	}
	if err := ValidateBackgroundSoundName(loaded.Project.Bgm); err != nil {
		return LoadedBuilderProject{}, err
	}
	indexFile, _ := loaded.Config.Index.(string)
	configDir := path.Dir(indexFile)
	if err := resolveResourcePaths(fs, configDir, loaded.Project.ResourcePaths); err != nil {
		return LoadedBuilderProject{}, err
	}
	fonts, err := LoadProjectFonts(fs, loaded.Project.FontPreferences)
	if err != nil {
		return LoadedBuilderProject{}, err
	}
	loaded.Fonts = fonts

	if gameConf == nil && loaded.Project.Run != nil {
		loaded.Config = *loaded.Project.Run
	}
	return loaded, nil
}

// ResolveSystemSettings validates the project settings before any engine calls.
func ResolveSystemSettings(proj *ProjectConfig) (SystemSettings, error) {
	autoTouchLayers := base.OrDefault(proj.AutoSetCollisionLayer, true)
	if autoTouchLayers == proj.Physics {
		return SystemSettings{}, fmt.Errorf("autoSetCollisionLayer and physics must have different enabled states")
	}
	var mode LayerSortMode
	switch proj.LayerSortMode {
	case "", "none":
		mode = LayerSortNone
	case "vertical":
		mode = LayerSortVertical
	default:
		return SystemSettings{}, fmt.Errorf("unknown layerSortMode %q", proj.LayerSortMode)
	}
	return SystemSettings{
		LayerSortMode: mode,
		PathCellSize: mathf.NewVec2(
			float64(base.OrDefault(proj.PathCellSizeX, DefaultPathCellSize)),
			float64(base.OrDefault(proj.PathCellSizeY, DefaultPathCellSize)),
		),
		AudioAttenuation:  base.OrDefault(proj.AudioAttenuation, 0),
		AudioMaxDistance:  base.OrDefault(proj.AudioMaxDistance, DefaultAudioMaxDistance),
		TouchByShape:      base.OrDefault(proj.TouchByShape, false),
		PixelSamplingStep: collision.ParsePixelCollisionPrecision(proj.PixelCollisionPrecision),
		PhysicsEnabled:    proj.Physics,
		GlobalGravity:     base.OrDefault(proj.GlobalGravity, 1),
		GlobalFriction:    base.OrDefault(proj.GlobalFriction, 1),
		GlobalAirDrag:     base.OrDefault(proj.GlobalAirDrag, 1),
	}, nil
}
