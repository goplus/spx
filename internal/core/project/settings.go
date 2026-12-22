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
	"path/filepath"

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

type RuntimeConfig struct {
	Title          string
	FullScreen     bool
	PhysicsEnabled bool
	WindowWidth    int
	WindowHeight   int
	ScreenshotKey  string
}

// LayerSortMode uses the numeric values accepted by SetLayerSorterMode.
type LayerSortMode int64

const (
	LayerSortNone LayerSortMode = iota
	LayerSortVertical
)

type SystemSettings struct {
	LayerSortMode           LayerSortMode
	PathCellSizeX           int
	PathCellSizeY           int
	AudioAttenuation        float64
	AudioMaxDistance        float64
	TouchByShape            bool
	PixelCollisionPrecision int64
	AutoSetCollisionLayer   bool
	GlobalGravity           float64
	GlobalFriction          float64
	GlobalAirDrag           float64
}

func LoadBuilderProject(fs spxfs.Dir, gameConf *Config) (LoadedBuilderProject, error) {
	var loaded LoadedBuilderProject
	var index any
	if gameConf != nil {
		loaded.Config = *gameConf
		index = loaded.Config.Index
	}

	if err := LoadConfig(&loaded.Project, fs, index); err != nil {
		return LoadedBuilderProject{}, err
	}
	if err := ValidateBackgroundSoundName(loaded.Project.Bgm); err != nil {
		return LoadedBuilderProject{}, err
	}
	indexFile, _ := index.(string)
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

func ResolveRuntimeConfig(conf *Config, proj *ProjectConfig, projectDir string, screenshotEnv string) RuntimeConfig {
	title := conf.Title
	if title == "" {
		title = filepath.Base(projectDir) + " (by spx)"
	}

	key := conf.ScreenshotKey
	if key == "" {
		key = screenshotEnv
	}

	return RuntimeConfig{
		Title:          title,
		FullScreen:     proj.FullScreen || conf.FullScreen,
		PhysicsEnabled: proj.Physics,
		WindowWidth:    conf.Width,
		WindowHeight:   conf.Height,
		ScreenshotKey:  key,
	}
}

// ResolveSystemSettings validates the project settings before any engine calls.
func ResolveSystemSettings(proj *ProjectConfig) (SystemSettings, error) {
	autoLayer := base.OrDefault(proj.AutoSetCollisionLayer, true)
	if autoLayer == proj.Physics {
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
		LayerSortMode:           mode,
		PathCellSizeX:           base.OrDefault(proj.PathCellSizeX, DefaultPathCellSize),
		PathCellSizeY:           base.OrDefault(proj.PathCellSizeY, DefaultPathCellSize),
		AudioAttenuation:        base.OrDefault(proj.AudioAttenuation, 0),
		AudioMaxDistance:        base.OrDefault(proj.AudioMaxDistance, float64(DefaultAudioMaxDistance)),
		TouchByShape:            base.OrDefault(proj.TouchByShape, false),
		PixelCollisionPrecision: collision.ParsePixelCollisionPrecision(proj.PixelCollisionPrecision),
		AutoSetCollisionLayer:   autoLayer,
		GlobalGravity:           base.OrDefault(proj.GlobalGravity, 1),
		GlobalFriction:          base.OrDefault(proj.GlobalFriction, 1),
		GlobalAirDrag:           base.OrDefault(proj.GlobalAirDrag, 1),
	}, nil
}
