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
	"encoding/json"
	"errors"
	"flag"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"

	"github.com/goplus/spbase/mathf"
	spxfs "github.com/goplus/spx/v4/fs"
	_ "github.com/goplus/spx/v4/fs/asset"
	"github.com/goplus/spx/v4/internal/core/collision"
)

type fakeGdDir struct {
	path string
}

type localDir struct {
	base string
}

func TestLoadConfigRejectsTrailingContent(t *testing.T) {
	for _, input := range []string{`{} {}`, `{} trailing`} {
		var config ProjectConfig
		if err := LoadConfig(&config, nil, strings.NewReader(input)); err == nil {
			t.Fatalf("LoadConfig(%q) error = nil", input)
		}
	}
}

func TestDirectoryResourceNamesUsePOSIXSegments(t *testing.T) {
	// Virtual paths exercise the format without relying on host filename rules.
	for _, name := range []string{"Bell:1", `Bell\1`, "铃 声"} {
		t.Run(name, func(t *testing.T) {
			dir := projectMapDir{fstest.MapFS{
				"sprites/" + name + "/index.json": {Data: []byte(`{}`)},
				"sounds/" + name + "/index.json":  {Data: []byte(`{"path":"sound.wav"}`)},
				"fonts/" + name + "/index.json":   {Data: []byte(`{"faces":[{"path":"font.ttf"}]}`)},
				"fonts/" + name + "/font.ttf":     {Data: []byte("font")},
			}}
			if _, err := LoadSpriteConfig(dir, name); err != nil {
				t.Fatal(err)
			}
			sound, err := LoadSoundConfig(dir, name)
			if want := "sounds/" + name + "/sound.wav"; err != nil || sound.Path != want {
				t.Fatalf("sound path = %q, %v; want %q", sound.Path, err, want)
			}
			fonts, err := LoadProjectFonts(dir, nil)
			wantFonts := []ProjectFontFamily{{Name: name, Faces: []ProjectFontFace{{Path: "fonts/" + name + "/font.ttf"}}}}
			if err != nil || !reflect.DeepEqual(fonts.Families, wantFonts) {
				t.Fatalf("font families = %+v, %v; want %+v", fonts.Families, err, wantFonts)
			}
		})
	}
}

func TestDirectoryResourceNamesRejectInvalidSegments(t *testing.T) {
	for _, name := range []string{"", ".", "..", "a/b", "bad\x00name"} {
		if _, err := LoadSpriteConfig(panicPathDir{}, name); err == nil {
			t.Errorf("LoadSpriteConfig(%q) accepted an invalid path segment", name)
		}
		if _, err := LoadSoundConfig(panicPathDir{}, name); err == nil {
			t.Errorf("LoadSoundConfig(%q) accepted an invalid path segment", name)
		}
		if _, err := validateFontFamilyName(name); err == nil {
			t.Errorf("validateFontFamilyName(%q) accepted an invalid path segment", name)
		}
	}
}

func assertAssetContent(t *testing.T, dir spxfs.Dir, name, want string) {
	t.Helper()
	f, err := dir.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil || string(data) != want {
		t.Fatalf("read %q = %q, %v, want %q", name, data, err, want)
	}
}

func TestProjectAssetPathsPreserveLiteralBackslashes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows filesystems cannot store literal backslashes")
	}
	root := t.TempDir()
	writeProjectFile(t, root, "index.json", `{}`)
	writeProjectFile(t, root, "sprites/TextEngine/index.json", `{"costumes":[
		{"name":"\\_", "path":"costume-\\_.png"},
		{"name":"%5C_", "path":"costume-%5C_.png"},
		{"name":"/_", "path":"costume-/_.png"}
	]}`)
	names := []string{`\_`, "%5C_", "/_"}
	for _, name := range names {
		writeProjectFile(t, root, "sprites/TextEngine/costume-"+name+".png", name)
	}
	writeProjectFile(t, root, `fonts/Bell\1/index.json`, `{"faces":[{"path":"font\\1.ttf"}]}`)
	writeProjectFile(t, root, `fonts/Bell\1/font\1.ttf`, "font")

	opened, err := OpenBuilderResources(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.FS.Close()
	if families := opened.Fonts.Families; len(families) != 1 || len(families[0].Faces) != 1 || families[0].Faces[0].Path != `fonts/Bell\1/font\1.ttf` {
		t.Fatalf("unexpected font families: %+v", families)
	}
	sprite, err := LoadSpriteConfig(opened.FS, "TextEngine")
	if err != nil {
		t.Fatal(err)
	}
	if len(sprite.Costumes) != len(names) {
		t.Fatalf("got %d costumes, want %d", len(sprite.Costumes), len(names))
	}
	for i, costume := range sprite.Costumes {
		if costume.Name != names[i] || costume.Path != "sprites/TextEngine/costume-"+names[i]+".png" {
			t.Fatalf("costume %d = %+v, want literal %q", i, costume, names[i])
		}
		assertAssetContent(t, opened.FS, costume.Path, costume.Name)
	}
}

func TestSpriteConfigKeepsColonFilename(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("colon filenames are not supported on Windows")
	}
	const dir = "sprites/Media/"
	for _, tt := range []struct{ path, want string }{
		{"costume-Animation:1.svg", dir + "costume-Animation:1.svg"},
		{"./res:image.png", dir + "res:image.png"},
		{"media/res:image.png", dir + "media/res:image.png"},
		{"../res:media/image.png", "sprites/res:media/image.png"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			src := projectMapDir{fstest.MapFS{
				dir + "index.json": {Data: []byte(`{"costumes":[{"path":"` + tt.path + `"}]}`)},
			}}
			conf, err := LoadSpriteConfig(src, "Media")
			if err != nil {
				t.Fatal(err)
			}
			if len(conf.Costumes) != 1 || conf.Costumes[0].Path != tt.want {
				t.Fatalf("costumes = %+v, want path %q", conf.Costumes, tt.want)
			}
		})
	}
}

func TestResourceConfigsRejectURI(t *testing.T) {
	const uri = `"res://image.png"`
	for _, tt := range []struct{ name, index, json string }{
		{"costume", "sprites/Media/index.json", `{"costumes":[{"path":` + uri + `}]}`},
		{"costume atlas", "sprites/Media/index.json", `{"costumeSet":{"path":` + uri + `}}`},
		{"multipart costume atlas", "sprites/Media/index.json", `{"costumeMPSet":{"path":` + uri + `}}`},
		{"sound", "sounds/Media/index.json", `{"path":` + uri + `}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := projectMapDir{fstest.MapFS{tt.index: {Data: []byte(tt.json)}}}
			var err error
			if strings.HasPrefix(tt.index, "sounds/") {
				_, err = LoadSoundConfig(dir, "Media")
			} else {
				_, err = LoadSpriteConfig(dir, "Media")
			}
			if err == nil || !strings.Contains(err.Error(), "must be relative") {
				t.Fatalf("URI error = %v, want relative path error", err)
			}
		})
	}
}

func TestNativeResourceConfigLiteralResPrefix(t *testing.T) {
	dir := t.TempDir()
	fs, err := ResourceDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Close()
	if !spxfs.AllowsLiteralResPrefix(fs) {
		t.Skip("only native Unix filesystem mode accepts bare res: filenames")
	}
	writeProjectFile(t, dir, "index.json", `{"backdrops":[{"path":"res:image.png"}]}`)
	writeProjectFile(t, dir, "res:image.png", "root asset")
	writeProjectFile(t, dir, "sprites/Media/index.json", `{"costumes":[{"path":"res::image.png"}]}`)
	writeProjectFile(t, dir, "sprites/Media/res::image.png", "sprite asset")

	opened, err := OpenBuilderResources(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.FS.Close()
	conf, err := LoadSpriteConfig(opened.FS, "Media")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ got, want, data string }{
		{opened.Project.Backdrops[0].Path, "./res:image.png", "root asset"},
		{conf.Costumes[0].Path, "sprites/Media/res::image.png", "sprite asset"},
	} {
		if tt.got != tt.want {
			t.Fatalf("normalized path = %q, want %q", tt.got, tt.want)
		}
		assertAssetContent(t, opened.FS, tt.got, tt.data)
	}

	for _, tt := range []struct{ path, errorText string }{
		{"res://image.png", "must be relative"},
		{"zip:image.png", "must not use a URI scheme"},
		{"missing.png", "missing.png"},
	} {
		writeProjectFile(t, dir, "index.json", `{"backdrops":[{"path":"`+tt.path+`"}]}`)
		if _, err := OpenBuilderResources(dir, nil); err == nil || !strings.Contains(err.Error(), tt.errorText) {
			t.Fatalf("native config %q error = %v, want %q", tt.path, err, tt.errorText)
		}
	}

	writeProjectFile(t, dir, "index.json", `{}`)
	writeProjectFile(t, dir, PackedIndexFile, `{"backdrops":[{"path":"res:image.png"}]}`)
	if _, err := OpenBuilderResources(dir, nil); err == nil || !strings.Contains(err.Error(), "must not use a URI scheme") {
		t.Fatalf("packed config URI error = %v, want scheme error", err)
	}

	writeProjectFile(t, dir, PackedIndexFile, `{"backdrops":[{"path":"./res:image.png"}]}`)
	packed, err := OpenBuilderResources(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer packed.FS.Close()
	if got := packed.Project.Backdrops[0].Path; got != "./res:image.png" {
		t.Fatalf("explicit packed filename normalized to %q", got)
	}
}

func TestLoadProjectFontRejectsMissingAsset(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "fonts/Pixel/index.json", `{"faces":[{"path":"missing.ttf"}]}`)
	fs, err := ResourceDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer fs.Close()
	if _, err := loadProjectFontFamily(fs, "Pixel"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing font error = %v, want file not found", err)
	}
}

func TestLoadProjectFontsFromSourceDirectory(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "index.json", `{"fontPreferences":["basic chinese", "Scratch", "default"]}`)
	writeProjectFile(t, dir, "fonts/Scratch/index.json", `{"faces":[{"path":"Scratch.ttf"}]}`)
	writeProjectFile(t, dir, "fonts/Scratch/Scratch.ttf", "scratch-font")
	writeProjectFile(t, dir, "fonts/Basic Chinese/index.json", `{"faces":[{"path":"basic.ttf"}]}`)
	writeProjectFile(t, dir, "fonts/Basic Chinese/basic.ttf", "basic-font")

	loaded, err := LoadBuilderProject(localDir{base: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantFamilies := []ProjectFontFamily{
		{Name: "Basic Chinese", Faces: []ProjectFontFace{{Path: "fonts/Basic Chinese/basic.ttf"}}},
		{Name: "Scratch", Faces: []ProjectFontFace{{Path: "fonts/Scratch/Scratch.ttf"}}},
	}
	if !reflect.DeepEqual(loaded.Fonts.Families, wantFamilies) {
		t.Fatalf("families = %#v, want %#v", loaded.Fonts.Families, wantFamilies)
	}
	wantPreferences := []string{"Basic Chinese", "Scratch", "default"}
	if !reflect.DeepEqual(loaded.Fonts.Preferences, wantPreferences) {
		t.Fatalf("preferences = %#v, want %#v", loaded.Fonts.Preferences, wantPreferences)
	}
}

func TestOpenBuilderResourcesUsesPackedFonts(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "index.json", `{"fontPreferences":["Source"]}`)
	writeProjectFile(t, dir, "index_pack.json", `{
		"fontPreferences":["Packed", "default"],
		"fonts":{
			"Packed":{"faces":[{"path":"packed.ttf"}]},
			"alpha":{"faces":[{"path":"alpha.ttf"}]}
		}
	}`)
	writeProjectFile(t, dir, "fonts/Packed/packed.ttf", "packed-font")
	writeProjectFile(t, dir, "fonts/alpha/alpha.ttf", "alpha-font")
	writeProjectFile(t, dir, "fonts/Source/index.json", `{"faces":[{"path":"source.ttf"}]}`)
	writeProjectFile(t, dir, "fonts/Source/source.ttf", "source-font")
	writeProjectFile(t, dir, "sprites/Hero/index.json", `{}`)

	opened, err := OpenBuilderResources(localDir{base: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.FS.Close()
	wantFamilies := []ProjectFontFamily{
		{Name: "alpha", Faces: []ProjectFontFace{{Path: "fonts/alpha/alpha.ttf"}}},
		{Name: "Packed", Faces: []ProjectFontFace{{Path: "fonts/Packed/packed.ttf"}}},
	}
	if !reflect.DeepEqual(opened.Fonts.Families, wantFamilies) {
		t.Fatalf("families = %#v, want sorted packed fonts %#v", opened.Fonts.Families, wantFamilies)
	}
	if want := []string{"Packed", "default"}; !reflect.DeepEqual(opened.Fonts.Preferences, want) {
		t.Fatalf("preferences = %#v, want %#v", opened.Fonts.Preferences, want)
	}
	if names, err := spxfs.ListDirectories(opened.FS, "sprites"); err != nil || !reflect.DeepEqual(names, []string{"Hero"}) {
		t.Fatalf("non-font directories = %v, %v; want source directory Hero", names, err)
	}
}

func TestOpenBuilderResourcesScansFontsOnlyWhenPackedFontsAbsent(t *testing.T) {
	for _, tt := range []struct {
		name, packed string
		wantSource   bool
	}{
		{name: "absent", packed: `{"zorder":[]}`, wantSource: true},
		{name: "null", packed: `{"fonts":null,"fontPreferences":[]}`},
		{name: "empty", packed: `{"fonts":{},"fontPreferences":[]}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "index.json", `{"fontPreferences":["Source"]}`)
			writeProjectFile(t, dir, "index_pack.json", tt.packed)
			writeProjectFile(t, dir, "fonts/Source/index.json", `{"faces":[{"path":"source.ttf"}]}`)
			writeProjectFile(t, dir, "fonts/Source/source.ttf", "source-font")

			opened, err := OpenBuilderResources(localDir{base: dir}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer opened.FS.Close()
			wantFamilies, wantPreferences := []ProjectFontFamily{}, []string{}
			if tt.wantSource {
				wantFamilies = []ProjectFontFamily{{Name: "Source", Faces: []ProjectFontFace{{Path: "fonts/Source/source.ttf"}}}}
				wantPreferences = []string{"Source"}
			}
			if !reflect.DeepEqual(opened.Fonts.Families, wantFamilies) || !reflect.DeepEqual(opened.Fonts.Preferences, wantPreferences) {
				t.Fatalf("fonts = %#v, want families %#v and preferences %#v", opened.Fonts, wantFamilies, wantPreferences)
			}
		})
	}
}

func TestPackedFontsValidateFamiliesBeforeCaseConflicts(t *testing.T) {
	for _, tt := range []struct{ name, first, want string }{
		{"case folded duplicate", `{"faces":[{"path":"font.ttf"}]}`, `font family "latin" conflicts with "Latin" after ASCII case folding`},
		{"family error before duplicate", `{"faces":[]}`, `font family "Latin" must contain exactly one face, got 0`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "index_pack.json", `{
				"fonts": {
					"Latin": `+tt.first+`,
					"latin": {"faces":[]}
				}
			}`)
			writeProjectFile(t, dir, "fonts/Latin/font.ttf", "font")
			_, err := OpenBuilderResources(localDir{base: dir}, nil)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("error = %v, want %s", err, tt.want)
			}
		})
	}
}

func TestResolveFontPreferences(t *testing.T) {
	value := []string{"Scratch", "basic chinese", "Emoji", "default"}
	families := []ProjectFontFamily{{Name: "Scratch"}, {Name: "Basic Chinese"}, {Name: "Emoji"}}
	got, err := ResolveFontPreferences(value, families)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Scratch", "Basic Chinese", "Emoji", "default"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ResolveFontPreferences() = %#v, want %#v", got, want)
	}
	if got, err := ResolveFontPreferences(nil, families); err != nil || !reflect.DeepEqual(got, []string{"default"}) {
		t.Fatalf("nil preferences = %#v, %v; want default", got, err)
	}
	if got, err := ResolveFontPreferences([]string{}, families); err != nil || len(got) != 0 || got == nil {
		t.Fatalf("empty preferences = %#v, %v; want explicit empty slice", got, err)
	}
	for _, value := range [][]string{{""}, {"unknown"}, {"Scratch", "scratch"}} {
		if _, err := ResolveFontPreferences(value, families); err == nil {
			t.Fatalf("ResolveFontPreferences(%#v) succeeded, want validation error", value)
		}
	}
}

func TestAssetDirFromResource(t *testing.T) {
	if got := AssetDirFromResource("assets"); got != "assets" {
		t.Fatalf("string asset dir = %q", got)
	}
	if got := AssetDirFromResource(fakeGdDir{path: "res://assets/"}); got != "res://assets" {
		t.Fatalf("gd asset dir = %q", got)
	}
}

func TestResourceDirAndLoadConfig(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, "index.json")
	if err := os.WriteFile(indexPath, []byte(`{"name":"demo"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	fs, err := ResourceDir(dir)
	if err != nil {
		t.Fatalf("ResourceDir error: %v", err)
	}
	defer fs.Close()
	if fs == nil {
		t.Fatal("ResourceDir returned nil fs")
	}

	loadFS := localDir{base: dir}

	var cfg struct {
		Name string `json:"name"`
	}
	if err := LoadConfig(&cfg, loadFS, nil); err != nil {
		t.Fatalf("LoadConfig(nil) error: %v", err)
	}
	if cfg.Name != "demo" {
		t.Fatalf("cfg.Name = %q, want demo", cfg.Name)
	}

	cfg = struct {
		Name string `json:"name"`
	}{}
	if err := LoadConfig(&cfg, loadFS, strings.NewReader(`{"name":"reader"}`)); err != nil {
		t.Fatalf("LoadConfig(reader) error: %v", err)
	}
	if cfg.Name != "reader" {
		t.Fatalf("cfg.Name = %q, want reader", cfg.Name)
	}
	if err := LoadConfig(&cfg, loadFS, "index.json"); err != nil {
		t.Fatalf("LoadConfig(path) error: %v", err)
	}
	if err := LoadConfig(&cfg, loadFS, 123); err != syscall.EINVAL {
		t.Fatalf("LoadConfig(unsupported index) error = %v, want %v", err, syscall.EINVAL)
	}

	if _, err := ResourceDir(123); err == nil {
		t.Fatal("expected ResourceDir to reject unsupported resource type")
	}
	if opened, err := OpenBuilderResources(123, nil); err == nil || opened.FS != nil {
		t.Fatalf("OpenBuilderResources(unsupported resource) = %+v, %v", opened, err)
	}
}

func TestShapeValue(t *testing.T) {
	shape := StageShape{"x": 1.5}
	if got := ShapeValue(shape, "x", 0.0); got != 1.5 {
		t.Fatalf("ShapeValue(existing) = %#v, want 1.5", got)
	}
	if got := ShapeValue(shape, "y", 2.0); got != 2.0 {
		t.Fatalf("ShapeValue(default) = %#v, want 2.0", got)
	}
	if got := ShapeValue(shape, "z"); got != nil {
		t.Fatalf("ShapeValue(missing) = %#v, want nil", got)
	}
}

func TestToMapMode(t *testing.T) {
	for _, tt := range []struct {
		name string
		want int
	}{
		{"repeat", MapModeRepeat},
		{"fillCut", MapModeFillCut},
		{"fillRatio", MapModeFillRatio},
		{"actualSize", MapModeActualSize},
		{"unknown", MapModeFill},
	} {
		if got := ToMapMode(tt.name); got != tt.want {
			t.Errorf("ToMapMode(%q) = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestResolveDisplaySettings(t *testing.T) {
	settings := ResolveDisplaySettings(&ProjectConfig{
		WindowScale: 2,
		StretchMode: new(false),
		Debug:       true,
	})
	if settings.WindowScale != 2 || settings.StretchMode || !settings.Debug {
		t.Fatalf("unexpected settings: %+v", settings)
	}

	settings = ResolveDisplaySettings(&ProjectConfig{})
	if settings.WindowScale != 1 || !settings.StretchMode || settings.Debug {
		t.Fatalf("unexpected default settings: %+v", settings)
	}

	nilSettings := ResolveDisplaySettings(nil)
	if nilSettings.WindowScale != 1 || !nilSettings.StretchMode || nilSettings.Debug {
		t.Fatalf("unexpected nil settings defaults: %+v", nilSettings)
	}
}

func TestResolveRuntimeFontPlan(t *testing.T) {
	fonts := ProjectFonts{
		Families: []ProjectFontFamily{
			{Name: "Scratch", Faces: []ProjectFontFace{{Path: "fonts/Scratch/font.ttf"}}},
			{Name: "Chinese", Faces: []ProjectFontFace{{Path: "fonts/Chinese/font.ttf"}}},
		},
		Preferences: []string{"Scratch", "Chinese", "default"},
	}
	plan := ResolveRuntimeFontPlan(fonts, func(path string) string { return "asset://" + path })

	if plan.DefaultPath != "res://engine/fonts/default.ttf" {
		t.Fatalf("default font path = %q", plan.DefaultPath)
	}
	if got := plan.Faces; !reflect.DeepEqual(got, []RuntimeFontFace{
		{Family: "Scratch", Path: "asset://fonts/Scratch/font.ttf"},
		{Family: "Chinese", Path: "asset://fonts/Chinese/font.ttf"},
	}) {
		t.Fatalf("project registrations = %#v", got)
	}
	if !reflect.DeepEqual(plan.Preferences, fonts.Preferences) {
		t.Fatalf("preferences = %#v, want %#v", plan.Preferences, fonts.Preferences)
	}

	clone := plan.Clone()
	clone.Faces[0].Path = "mutated"
	clone.Preferences[0] = "mutated"
	if plan.Faces[0].Path == "mutated" || plan.Preferences[0] == "mutated" {
		t.Fatal("RuntimeFontPlan.Clone shared mutable slices")
	}

	empty := ResolveRuntimeFontPlan(ProjectFonts{Preferences: []string{}}, nil)
	if empty.Preferences == nil || empty.Clone().Preferences == nil {
		t.Fatal("explicit empty preferences became nil")
	}
	missing := ResolveRuntimeFontPlan(ProjectFonts{}, nil)
	if missing.Preferences != nil || missing.Clone().Preferences != nil {
		t.Fatal("nil preferences became explicitly empty")
	}
}

func TestResolveMapConfig(t *testing.T) {
	cfg := MapConfig{Width: 640, Mode: "repeat"}
	if got := ResolveMapConfig(cfg, false, 480, 360); got != cfg {
		t.Fatalf("map without tilemap = %+v, want %+v", got, cfg)
	}
	want := MapConfig{Width: 640, Height: 360, Mode: "repeat"}
	if got := ResolveMapConfig(cfg, true, 480, 360); got != want {
		t.Fatalf("map with tilemap = %+v, want %+v", got, want)
	}
}

func TestStageMetricsFitToWorld(t *testing.T) {
	metrics := StageMetrics{WorldWidth: 1000, WorldHeight: 700, WindowWidth: 1200, WindowHeight: 600}
	metrics.FitToWorld()
	if metrics.MinWorldX != -500 || metrics.MinWorldY != -350 {
		t.Fatalf("unexpected min world: %+v", metrics)
	}
	if metrics.WindowWidth != 1000 || metrics.WindowHeight != 600 {
		t.Fatalf("unexpected clamped window: %+v", metrics)
	}
}

func TestResolvePlatformLayout(t *testing.T) {
	tests := []struct {
		name                    string
		mobile, fullscreen, web bool
		want                    PlatformLayout
	}{
		{"windowed", false, false, false, PlatformLayout{1, 400, 200, 400, 200, false}},
		{"fullscreen", false, true, false, PlatformLayout{2.5, 1000, 500, 1000, 500, true}},
		{"mobile", true, false, false, PlatformLayout{2.5, 1000, 500, 1000, 500, true}},
		{"mobile fullscreen", true, true, false, PlatformLayout{2.5, 1000, 500, 1000, 500, true}},
		{"web", false, false, true, PlatformLayout{2.5, 1000, 600, 1000, 500, false}},
		{"web fullscreen", false, true, true, PlatformLayout{2.5, 1000, 600, 1000, 500, true}},
		{"web mobile", true, false, true, PlatformLayout{2.5, 1000, 600, 1000, 500, true}},
		{"web mobile fullscreen", true, true, true, PlatformLayout{2.5, 1000, 600, 1000, 500, true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolvePlatformLayout(PlatformLayoutInput{
				WindowWidth:       400,
				WindowHeight:      200,
				WindowScale:       1,
				Fullscreen:        tt.fullscreen,
				IsMobile:          tt.mobile,
				IsWeb:             tt.web,
				CurrentWindowSize: mathf.Vec2{X: 1000, Y: 600},
			})
			if got != tt.want {
				t.Fatalf("ResolvePlatformLayout() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestResolveBackdropLayout(t *testing.T) {
	for _, tt := range []struct {
		name       string
		imgW, imgH float64
		mode       int
		want       BackdropLayout
	}{
		{"repeat", 100, 50, MapModeRepeat, BackdropLayout{ScaleX: 1, ScaleY: 2, RepeatScale: &mathf.Vec4{X: 1, Y: 2}}},
		{"actual size", 100, 50, MapModeActualSize, BackdropLayout{ScaleX: 1, ScaleY: 1}},
		{"fill wide", 100, 50, MapModeFill, BackdropLayout{ScaleX: 1, ScaleY: 2}},
		{"fill cut wide", 100, 50, MapModeFillCut, BackdropLayout{ScaleX: 1, ScaleY: 1}},
		{"fill cut tall", 50, 100, MapModeFillCut, BackdropLayout{ScaleX: 1, ScaleY: 1}},
		{"fill ratio wide", 100, 50, MapModeFillRatio, BackdropLayout{ScaleX: 2, ScaleY: 2}},
		{"fill ratio tall", 50, 100, MapModeFillRatio, BackdropLayout{ScaleX: 2, ScaleY: 2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveBackdropLayout(tt.imgW, tt.imgH, 100, 100, tt.mode)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ResolveBackdropLayout() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestLoadBuilderProject(t *testing.T) {
	dir := t.TempDir()
	indexPath := filepath.Join(dir, "index.json")
	if err := os.WriteFile(indexPath, []byte(`{"run":{"title":"from-project"},"fullscreen":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := LoadBuilderProject(localDir{base: dir}, nil)
	if err != nil {
		t.Fatalf("LoadBuilderProject(nil) error: %v", err)
	}
	if loaded.Config.Title != "from-project" {
		t.Fatalf("loaded.Config.Title = %q, want from-project", loaded.Config.Title)
	}
	if !loaded.Project.FullScreen {
		t.Fatal("expected project fullscreen to be loaded")
	}

	override := &Config{Title: "override"}
	loaded, err = LoadBuilderProject(localDir{base: dir}, override)
	if err != nil {
		t.Fatalf("LoadBuilderProject(override) error: %v", err)
	}
	if loaded.Config.Title != "override" {
		t.Fatalf("loaded.Config.Title = %q, want override", loaded.Config.Title)
	}
}

func TestOpenBuilderResources(t *testing.T) {
	for _, tt := range []struct {
		name    string
		packed  bool
		listing bool
	}{
		{name: "source with listing", listing: true},
		{name: "source without listing"},
		{name: "packed with listing", packed: true, listing: true},
		{name: "packed without listing", packed: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "index.json", `{"run":{"title":"demo"}}`)
			writeProjectFile(t, dir, "sprites/Hero/index.json", `{}`)
			if tt.packed {
				writeProjectFile(t, dir, PackedIndexFile, `{}`)
			}
			var resource spxfs.Dir = localDir{base: dir}
			if !tt.listing {
				resource = struct{ spxfs.Dir }{resource}
			}
			opened, err := OpenBuilderResources(resource, nil)
			if err != nil {
				t.Fatalf("OpenBuilderResources() error: %v", err)
			}
			defer opened.FS.Close()
			if opened.AssetDir != "" || opened.Config.Title != "demo" || len(opened.Fonts.Families) != 0 {
				t.Fatalf("unexpected loaded project: %+v", opened)
			}
			if tt.packed {
				if got := opened.FS.(spxfs.GdDir).GetPath(); got != "" {
					t.Fatalf("packed directory without path capability returned %q", got)
				}
				reader := opened.FS.(spxfs.ReadDirer)
				entries, err := reader.ReadDir("sprites")
				if err != nil {
					t.Fatal(err)
				}
				if tt.listing {
					if want := []spxfs.DirEntry{{Name: "Hero", IsDir: true}}; !reflect.DeepEqual(entries, want) {
						t.Fatalf("packed directory listing = %#v, want %#v", entries, want)
					}
					if entries, err := reader.ReadDir("missing"); entries != nil || !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("missing directory listing = %#v, %v", entries, err)
					}
				} else if entries != nil {
					t.Fatalf("directory without listing capability returned %#v", entries)
				}
			}
		})
	}
}

func TestOpenBuilderResourcesFromPackedConfig(t *testing.T) {
	dir := t.TempDir()
	packed := `{
		"run":{"title":"packed-demo"},
		"backdrops":[{"name":"bg","path":"bg.png"}],
		"sprites":{
			"Hero":{
				"costumes":[{"name":"hero","path":"hero.png","x":10,"y":20}],
				"costumeIndex":0,
				"size":80
			}
		},
		"sounds":{
			"Jump":{
				"path":"jump.wav",
				"rate":1
			}
		},
		"zorder":["Hero"]
	}`
	if err := os.WriteFile(filepath.Join(dir, PackedIndexFile), []byte(packed), 0o644); err != nil {
		t.Fatal(err)
	}

	opened, err := OpenBuilderResources(localDir{base: dir}, nil)
	if err != nil {
		t.Fatalf("OpenBuilderResources(packed) error: %v", err)
	}
	defer opened.FS.Close()

	original, err := opened.FS.Open(PackedIndexFile)
	if err != nil {
		t.Fatal(err)
	}
	defer original.Close()
	data, err := io.ReadAll(original)
	if err != nil || string(data) != packed {
		t.Fatalf("original packed config = %s, %v; want %s", data, err, packed)
	}

	if opened.Config.Title != "packed-demo" {
		t.Fatalf("opened.Config.Title = %q, want packed-demo", opened.Config.Title)
	}
	if len(opened.Project.Zorder) != 1 || opened.Project.Zorder[0] != "Hero" {
		t.Fatalf("opened.Project.Zorder = %#v, want [Hero]", opened.Project.Zorder)
	}
	if got := opened.Project.Backdrops[0].Path; got != "bg.png" {
		t.Fatalf("opened.Project.Backdrops[0].Path = %q, want bg.png", got)
	}

	sprite, err := LoadSpriteConfig(opened.FS, "Hero")
	if err != nil {
		t.Fatalf("LoadSpriteConfig(packed) error: %v", err)
	}
	if got := sprite.Costumes[0].Path; got != "sprites/Hero/hero.png" {
		t.Fatalf("sprite.Costumes[0].Path = %q, want sprites/Hero/hero.png", got)
	}

	sound, err := LoadSoundConfig(opened.FS, "Jump")
	if err != nil {
		t.Fatalf("LoadSoundConfig(packed) error: %v", err)
	}
	if got := sound.Path; got != "sounds/Jump/jump.wav" {
		t.Fatalf("sound.Path = %q, want sounds/Jump/jump.wav", got)
	}
}

func TestOpenBuilderResourcesFallsBackToSourceRootConfigWhenPackedRootMissing(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "index.json", `{
		"run":{"title":"source-demo"},
		"backdrops":[{"name":"bg","path":"bg.png"}],
		"bgm":"theme.mp3"
	}`)
	writeProjectFile(t, dir, PackedIndexFile, `{
		"zorder":["Hero"]
	}`)

	opened, err := OpenBuilderResources(localDir{base: dir}, nil)
	if err != nil {
		t.Fatalf("OpenBuilderResources(root fallback) error: %v", err)
	}
	defer opened.FS.Close()

	if opened.Config.Title != "source-demo" {
		t.Fatalf("opened.Config.Title = %q, want source-demo", opened.Config.Title)
	}
	if len(opened.Project.Backdrops) != 1 || opened.Project.Backdrops[0].Path != "bg.png" {
		t.Fatalf("opened.Project.Backdrops = %#v, want [bg.png]", opened.Project.Backdrops)
	}
	if opened.Project.Bgm != "theme.mp3" {
		t.Fatalf("opened.Project.Bgm = %q, want theme.mp3", opened.Project.Bgm)
	}
	if len(opened.Project.Zorder) != 1 || opened.Project.Zorder[0] != "Hero" {
		t.Fatalf("opened.Project.Zorder = %#v, want [Hero]", opened.Project.Zorder)
	}
}

func TestOpenBuilderResourcesPrefersPackedConfigOverSource(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "index.json", `{"run":{"title":"source-demo"}}`)
	writeProjectFile(t, dir, "sprites/Hero/index.json", `{
		"costumes":[{"name":"hero-source","path":"source.png","x":1,"y":2}],
		"size":60
	}`)
	writeProjectFile(t, dir, "sounds/Jump/index.json", `{"path":"source.wav","rate":1}`)
	writeProjectFile(t, dir, PackedIndexFile, `{
		"run":{"title":"packed-demo"},
		"sprites":{
			"Hero":{
				"costumes":[{"name":"hero-packed","path":"packed.png","x":10,"y":20}],
				"size":80
			}
		},
		"sounds":{
			"Jump":{"path":"packed.wav","rate":2}
		}
	}`)

	opened, err := OpenBuilderResources(localDir{base: dir}, nil)
	if err != nil {
		t.Fatalf("OpenBuilderResources(prefer packed) error: %v", err)
	}
	defer opened.FS.Close()

	if opened.Config.Title != "packed-demo" {
		t.Fatalf("opened.Config.Title = %q, want packed-demo", opened.Config.Title)
	}

	sprite, err := LoadSpriteConfig(opened.FS, "Hero")
	if err != nil {
		t.Fatalf("LoadSpriteConfig(prefer packed) error: %v", err)
	}
	if got := sprite.Costumes[0].Path; got != "sprites/Hero/packed.png" {
		t.Fatalf("sprite.Costumes[0].Path = %q, want sprites/Hero/packed.png", got)
	}
	if sprite.Size != 80 {
		t.Fatalf("sprite.Size = %v, want 80", sprite.Size)
	}

	sound, err := LoadSoundConfig(opened.FS, "Jump")
	if err != nil {
		t.Fatalf("LoadSoundConfig(prefer packed) error: %v", err)
	}
	if got := sound.Path; got != "sounds/Jump/packed.wav" {
		t.Fatalf("sound.Path = %q, want sounds/Jump/packed.wav", got)
	}
	if sound.Rate != 2 {
		t.Fatalf("sound.Rate = %d, want 2", sound.Rate)
	}
}

func TestOpenBuilderResourcesFallsBackToSourceChildConfigWhenPackedChildMissing(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "index.json", `{"run":{"title":"source-demo"}}`)
	writeProjectFile(t, dir, "sprites/Hero/index.json", `{
		"costumes":[{"name":"hero-source","path":"source.png","x":1,"y":2}],
		"size":60
	}`)
	writeProjectFile(t, dir, "sounds/Jump/index.json", `{"path":"source.wav","rate":1}`)
	writeProjectFile(t, dir, PackedIndexFile, `{
		"run":{"title":"packed-demo"},
		"zorder":["Hero"]
	}`)

	writeProjectFile(t, dir, "custom/Settings/index.json", `{"name":"custom"}`)
	writeProjectFile(t, dir, "custom/settings.json", `{"name":"custom"}`)
	writeProjectFile(t, dir, "custom/Settings/details.json", `{"name":"custom"}`)
	if err := os.MkdirAll(filepath.Join(dir, "custom", "Broken", "index.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	opened, err := OpenBuilderResources(localDir{base: dir}, nil)
	if err != nil {
		t.Fatalf("OpenBuilderResources(fallback child) error: %v", err)
	}
	defer opened.FS.Close()

	if opened.Config.Title != "packed-demo" {
		t.Fatalf("opened.Config.Title = %q, want packed-demo", opened.Config.Title)
	}

	sprite, err := LoadSpriteConfig(opened.FS, "Hero")
	if err != nil {
		t.Fatalf("LoadSpriteConfig(fallback child) error: %v", err)
	}
	if got := sprite.Costumes[0].Path; got != "sprites/Hero/source.png" {
		t.Fatalf("sprite.Costumes[0].Path = %q, want sprites/Hero/source.png", got)
	}
	if sprite.Size != 60 {
		t.Fatalf("sprite.Size = %v, want 60", sprite.Size)
	}

	sound, err := LoadSoundConfig(opened.FS, "Jump")
	if err != nil {
		t.Fatalf("LoadSoundConfig(fallback child) error: %v", err)
	}
	if got := sound.Path; got != "sounds/Jump/source.wav" {
		t.Fatalf("sound.Path = %q, want sounds/Jump/source.wav", got)
	}
	if sound.Rate != 1 {
		t.Fatalf("sound.Rate = %d, want 1", sound.Rate)
	}
	for _, tt := range []struct {
		path    string
		wantErr string
	}{
		{path: "custom/Settings/index.json"},
		{path: "custom/settings.json"},
		{path: "custom/Settings/details.json"},
		{path: "custom/Missing/index.json", wantErr: "custom/Missing/index.json"},
		{path: "custom/Broken/index.json", wantErr: "custom/Broken/index.json"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			var config struct{ Name string }
			err := LoadJSON(&config, opened.FS, tt.path)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("LoadJSON() error = %v, want %q", err, tt.wantErr)
				}
			} else if err != nil || config.Name != "custom" {
				t.Fatalf("LoadJSON() = %+v, %v; want custom config", config, err)
			}
		})
	}

}

func TestOpenBuilderResourcesFromStringResourceWithPackedFallback(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "sprites/Hero/source.png", "image")
	writeProjectFile(t, dir, "index.json", `{"run":{"title":"source-demo"}}`)
	writeProjectFile(t, dir, "sprites/Hero/index.json", `{
		"costumes":[{"name":"hero-source","path":"source.png","x":1,"y":2}],
		"size":60
	}`)
	writeProjectFile(t, dir, PackedIndexFile, `{
		"run":{"title":"packed-demo"}
	}`)

	opened, err := OpenBuilderResources(dir, nil)
	if err != nil {
		t.Fatalf("OpenBuilderResources(string resource) error: %v", err)
	}
	defer opened.FS.Close()

	if opened.AssetDir != dir {
		t.Fatalf("opened.AssetDir = %q, want %q", opened.AssetDir, dir)
	}
	if opened.Config.Title != "packed-demo" {
		t.Fatalf("opened.Config.Title = %q, want packed-demo", opened.Config.Title)
	}
	if gdDir, ok := opened.FS.(spxfs.GdDir); !ok {
		t.Fatalf("opened.FS does not implement spxfs.GdDir: %T", opened.FS)
	} else if got, want := gdDir.GetPath(), dir+"/"; got != want {
		t.Fatalf("packed directory path = %q, want %q", got, want)
	}

	sprite, err := LoadSpriteConfig(opened.FS, "Hero")
	if err != nil {
		t.Fatalf("LoadSpriteConfig(string resource) error: %v", err)
	}
	if got := sprite.Costumes[0].Path; got != "sprites/Hero/source.png" {
		t.Fatalf("sprite.Costumes[0].Path = %q, want sprites/Hero/source.png", got)
	}
}

func TestOpenBuilderResourcesFailsOnInvalidConfig(t *testing.T) {
	for _, tt := range []struct {
		name, source, packed, directory, want string
	}{
		{name: "packed root", source: `{}`, packed: `{`, want: PackedIndexFile},
		{name: "source root", source: `{`, packed: `{}`, want: "parse index.json"},
		{name: "zero-byte source root", packed: `{}`, want: "parse index.json"},
		{name: "packed is directory", source: `{}`, directory: PackedIndexFile, want: PackedIndexFile},
		{name: "source is directory", packed: `{}`, directory: "index.json", want: "index.json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.directory != "index.json" {
				writeProjectFile(t, dir, "index.json", tt.source)
			}
			if tt.packed != "" {
				writeProjectFile(t, dir, PackedIndexFile, tt.packed)
			}
			if tt.directory != "" {
				if err := os.Mkdir(filepath.Join(dir, tt.directory), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := OpenBuilderResources(localDir{base: dir}, nil); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("OpenBuilderResources() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestLoadSpriteAndSoundConfigResolvesResourcePaths(t *testing.T) {
	for _, tt := range []struct {
		name, input, spritePath, soundPath string
	}{
		{"relative", "./images/../asset.png", "sprites/Hero/asset.png", "sounds/Jump/asset.png"},
		{"parent", "../shared/asset.png", "sprites/shared/asset.png", "sounds/shared/asset.png"},
		{"empty", "", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			quoted, err := json.Marshal(tt.input)
			if err != nil {
				t.Fatal(err)
			}
			writeProjectFile(t, dir, "sprites/Hero/index.json", `{
                "size":80,
                "costumes":[null,{"path":`+string(quoted)+`}],
                "costumeSet":{"path":`+string(quoted)+`},
                "costumeMPSet":{"path":`+string(quoted)+`}
            }`)
			writeProjectFile(t, dir, "sounds/Jump/index.json", `{"path":`+string(quoted)+`,"rate":1}`)
			fs := localDir{base: dir}
			sprite, err := LoadSpriteConfig(fs, "Hero")
			if err != nil {
				t.Fatal(err)
			}
			if sprite.Size != 80 {
				t.Fatalf("sprite.Size = %v, want 80", sprite.Size)
			}
			if sprite.Costumes[0] != nil {
				t.Fatal("null costume was changed")
			}
			for _, got := range []string{sprite.Costumes[1].Path, sprite.CostumeSet.Path, sprite.CostumeMPSet.Path} {
				if got != tt.spritePath {
					t.Errorf("sprite asset path = %q, want %q", got, tt.spritePath)
				}
			}
			sound, err := LoadSoundConfig(fs, "Jump")
			if err != nil {
				t.Fatal(err)
			}
			if sound.Rate != 1 {
				t.Fatalf("sound.Rate = %v, want 1", sound.Rate)
			}
			if sound.Path != tt.soundPath {
				t.Errorf("sound path = %q, want %q", sound.Path, tt.soundPath)
			}
		})
	}
}

func TestLoadSpriteAndSoundConfigErrorsReturnZeroValues(t *testing.T) {
	for _, tt := range []struct {
		name, content string
	}{
		{"missing", ""},
		{"malformed", `{`},
		{"wrong type", `[1,2,3]`},
		{"trailing value", `{"size":80,"path":"jump.wav"} {}`},
		{"trailing garbage", `{"size":80,"path":"jump.wav"} trailing`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.name != "missing" {
				writeProjectFile(t, dir, "sprites/Hero/index.json", tt.content)
				writeProjectFile(t, dir, "sounds/Jump/index.json", tt.content)
			}
			fs := localDir{base: dir}
			sprite, spriteErr := LoadSpriteConfig(fs, "Hero")
			sound, soundErr := LoadSoundConfig(fs, "Jump")
			if spriteErr == nil || soundErr == nil {
				t.Fatalf("loader errors = %v, %v; want both to fail", spriteErr, soundErr)
			}
			if !reflect.DeepEqual(sprite, SpriteConfig{}) || sound != (SoundConfig{}) {
				t.Fatalf("failed loads returned nonzero configs: sprite=%+v sound=%+v", sprite, sound)
			}
			if tt.name == "missing" && (!errors.Is(spriteErr, os.ErrNotExist) || !errors.Is(soundErr, os.ErrNotExist)) {
				t.Fatalf("missing config errors = %v, %v; want os.ErrNotExist", spriteErr, soundErr)
			}
		})
	}
}

func TestProjectBackgroundSoundIsALogicalName(t *testing.T) {
	const name = `主题\Bell:1`
	for _, index := range []string{"index.json", PackedIndexFile} {
		t.Run(index, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, index, `{"bgm":"主题\\Bell:1"}`)
			opened, err := OpenBuilderResources(dir, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer opened.FS.Close()
			if got := opened.Project.Bgm; got != name {
				t.Fatalf("background sound = %q, want %q", got, name)
			}
			writeProjectFile(t, dir, index, `{"bgm":"sounds/Bell"}`)
			if _, err := OpenBuilderResources(dir, nil); err == nil || !strings.Contains(err.Error(), "background sound") {
				t.Fatalf("invalid background sound error = %v", err)
			}
		})
	}
}

func TestLoadBuilderProjectResolvesResourcePaths(t *testing.T) {
	for _, test := range []struct{ index, prefix string }{
		{"index.json", ""},
		{"levels/first/index.json", "levels/first/"},
	} {
		t.Run(test.index, func(t *testing.T) {
			dir := projectMapDir{fstest.MapFS{test.index: {Data: []byte(`{
				"backdrops":[{"path":"images/../lake.jpg"},null],
				"bgm":"theme.mp3",
				"tilemapPath":"maps/level1.json"
			}`)}}}
			loaded, err := LoadBuilderProject(dir, &Config{Index: test.index})
			if err != nil {
				t.Fatal(err)
			}
			conf := loaded.Project
			if len(conf.Backdrops) != 2 || conf.Backdrops[0] == nil || conf.Backdrops[1] != nil {
				t.Fatalf("unexpected backdrops: %+v", conf.Backdrops)
			}
			got := []string{conf.Backdrops[0].Path, conf.Bgm, conf.TilemapPath}
			want := []string{test.prefix + "lake.jpg", "theme.mp3", test.prefix + "maps/level1.json"}
			if !slices.Equal(got, want) {
				t.Errorf("resolved paths = %q, want %q", got, want)
			}
		})
	}
}

func mustResolveSystemSettings(t *testing.T, config *ProjectConfig) SystemSettings {
	t.Helper()
	settings, err := ResolveSystemSettings(config)
	if err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestResolveLayerSortMode(t *testing.T) {
	for _, test := range []struct {
		name string
		want LayerSortMode
	}{{"", LayerSortNone}, {"none", LayerSortNone}, {"vertical", LayerSortVertical}} {
		settings := mustResolveSystemSettings(t, &ProjectConfig{LayerSortMode: test.name})
		if settings.LayerSortMode != test.want {
			t.Errorf("layerSortMode %q = %d, want %d", test.name, settings.LayerSortMode, test.want)
		}
	}
	for _, name := range []string{"Vertical", "none ", "vertcial"} {
		if _, err := ResolveSystemSettings(&ProjectConfig{LayerSortMode: name}); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("layerSortMode %q error = %v", name, err)
		}
	}
}

func TestResolveSystemSettings(t *testing.T) {
	settings := mustResolveSystemSettings(t, &ProjectConfig{})
	if settings.PathCellSize != mathf.NewVec2(DefaultPathCellSize, DefaultPathCellSize) {
		t.Fatalf("unexpected path defaults: %+v", settings)
	}
	if settings.AudioMaxDistance != DefaultAudioMaxDistance {
		t.Fatalf("unexpected audio defaults: %+v", settings)
	}
	if settings.TouchByShape || settings.PhysicsEnabled {
		t.Fatalf("unexpected collision defaults: %+v", settings)
	}
	if settings.PixelSamplingStep != collision.PixelPrecisionHigh {
		t.Fatalf("default pixel sampling step = %d, want %d", settings.PixelSamplingStep, collision.PixelPrecisionHigh)
	}

	settings = mustResolveSystemSettings(t, &ProjectConfig{
		TouchByShape:            new(true),
		Physics:                 true,
		AutoSetCollisionLayer:   new(false),
		PixelCollisionPrecision: new("medium"),
		GlobalGravity:           new(0.0),
		AudioMaxDistance:        new(0.0),
	})
	if !settings.TouchByShape || !settings.PhysicsEnabled || settings.PixelSamplingStep != collision.PixelPrecisionMedium {
		t.Fatalf("unexpected collision overrides: %+v", settings)
	}
	if settings.GlobalGravity != 0 || settings.AudioMaxDistance != 0 {
		t.Fatalf("explicit zero settings replaced by defaults: %+v", settings)
	}
}

func TestTouchSensingModeIsIndependentOfPhysics(t *testing.T) {
	for _, physics := range []bool{false, true} {
		for _, byShape := range []bool{false, true} {
			settings := mustResolveSystemSettings(t, &ProjectConfig{
				Physics: physics, AutoSetCollisionLayer: new(!physics), TouchByShape: &byShape,
			})
			if settings.TouchByShape != byShape {
				t.Fatalf("physics=%v, touchByShape=%v: shape=%v", physics, byShape, settings.TouchByShape)
			}
		}
	}
}

func TestProjectTouchByShapeRoundTrip(t *testing.T) {
	for _, test := range []struct {
		name      string
		input     string
		want      bool
		wantField string
	}{
		{"missing", `{}`, false, ""},
		{"true", `{"touchByShape":true}`, true, "true"},
		{"false", `{"touchByShape":false}`, false, "false"},
		{"null", `{"touchByShape":null}`, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var config ProjectConfig
			if err := json.Unmarshal([]byte(test.input), &config); err != nil {
				t.Fatal(err)
			}
			if mustResolveSystemSettings(t, &config).TouchByShape != test.want {
				t.Fatalf("resolved shape mode != %v", test.want)
			}
			data, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			// Preserve explicit false; omit absent/null values.
			var output map[string]json.RawMessage
			if err := json.Unmarshal(data, &output); err != nil {
				t.Fatal(err)
			}
			if got := string(output["touchByShape"]); got != test.wantField {
				t.Fatalf("marshaled touchByShape = %q, want %q", got, test.wantField)
			}
			var roundTrip ProjectConfig
			if err := json.Unmarshal(data, &roundTrip); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(config.TouchByShape, roundTrip.TouchByShape) {
				t.Fatalf("round trip changed touchByShape: %v -> %v", config.TouchByShape, roundTrip.TouchByShape)
			}
		})
	}
}

func TestProjectTouchByShapeDecodePreservesOtherSettings(t *testing.T) {
	config := ProjectConfig{TouchByShape: new(true), AutoSetCollisionLayer: new(false), MaxFPS: 30}
	if err := json.Unmarshal([]byte(`{"physics":true,"map":{"width":100},"bgm":"music"}`), &config); err != nil {
		t.Fatal(err)
	}
	if config.TouchByShape == nil || !*config.TouchByShape || config.MaxFPS != 30 || !config.Physics || config.Map.Width != 100 || config.Bgm != "music" {
		t.Fatalf("unexpected decoded settings: %+v", config)
	}
	if err := json.Unmarshal([]byte(`{"touchByShape":null}`), &config); err != nil {
		t.Fatal(err)
	}
	if config.TouchByShape != nil || mustResolveSystemSettings(t, &config).TouchByShape {
		t.Fatal("null must clear the shape setting and restore the pixel default")
	}
	for _, input := range []string{`{"touchByShape":"true"}`, `{"touchByShape":1}`} {
		if err := json.Unmarshal([]byte(input), &config); err == nil {
			t.Fatalf("accepted invalid shape mode: %s", input)
		}
	}
}

func TestFindFieldPtr(t *testing.T) {
	h := struct{ Val int }{Val: 7}
	if got := FindFieldPtr(reflect.ValueOf(&h), "Val", 0).(*int); *got != 7 {
		t.Fatalf("FindFieldPtr = %d, want 7", *got)
	}
	if got := FindFieldPtr(reflect.ValueOf(&h), "missing", 0); got != nil {
		t.Fatalf("missing field = %v, want nil", got)
	}
}

func TestParseCommandLineFlags(t *testing.T) {
	for _, tt := range []struct {
		name       string
		args       []string
		conf       Config
		want       CommandLineEffects
		fullscreen bool
		wantErr    bool
	}{
		{name: "verbose fullscreen", args: []string{"-v", "-f"}, want: CommandLineEffects{Verbose: true}, fullscreen: true},
		{name: "fullscreen alias", args: []string{"-fullscreen"}, fullscreen: true},
		{name: "independent fullscreen flags", args: []string{"-f", "-fullscreen=false"}, fullscreen: true},
		{name: "help", args: []string{"-h"}, want: CommandLineEffects{ShowHelp: true}},
		{name: "preserve fullscreen", conf: Config{FullScreen: true}, fullscreen: true},
		{name: "invalid flag", args: []string{"-v", "-f", "-unknown"}, wantErr: true},
		{name: "disabled parsing", args: []string{"-unknown"}, conf: Config{DontParseFlags: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			conf := tt.conf
			effects, err := ParseCommandLineFlags(fs, tt.args, &conf)
			if (err != nil) != tt.wantErr || effects != tt.want || conf.FullScreen != tt.fullscreen {
				t.Fatalf("ParseCommandLineFlags() = (%+v, %v), fullscreen %v; want (%+v, error %v), fullscreen %v", effects, err, conf.FullScreen, tt.want, tt.wantErr, tt.fullscreen)
			}
			if tt.conf.DontParseFlags && fs.Lookup("v") != nil {
				t.Fatal("disabled parsing registered flags")
			}
		})
	}
}

func TestResolveFontFacePathChecksFamilyAndAssetRoots(t *testing.T) {
	got, err := ResolveFontFacePath(`fonts/Bell\1`, "sub/../font.ttf", false)
	if err != nil || got != `fonts/Bell\1/font.ttf` {
		t.Fatalf("resolved font face = %q, %v", got, err)
	}
	if _, err := ResolveFontFacePath(`fonts/A\..`, "font.ttf", false); err == nil {
		t.Fatal("accepted ambiguous parent in font family directory")
	}
}

func TestLoadProjectFontsRejectsInvalidFamilies(t *testing.T) {
	for _, test := range []struct{ name, family, config, want string }{
		{"reserved family", "DEFAULT", `{"faces":[{"path":"font.ttf"}]}`, "reserved"},
		{"escaping face", "Unsafe", `{"faces":[{"path":"../font.ttf"}]}`, "escapes"},
		{"exactly one face", "Empty", `{"faces":[]}`, "exactly one face"},
		{"invalid JSON", "Family", "{", "load font family"},
		{"missing face", "Family", `{"faces":[{"path":"missing.ttf"}]}`, "open font face"},
		{"empty path", "Family", `{"faces":[{"path":""}]}`, "must not be empty"},
		{"absolute path", "Family", `{"faces":[{"path":"/font.ttf"}]}`, "relative POSIX path"},
		{"backslash traversal", "Family", `{"faces":[{"path":"..\\font.ttf"}]}`, "relative POSIX path"},
		{"dot path", "Family", `{"faces":[{"path":"."}]}`, "escapes"},
		{"resource URI", "Family", `{"faces":[{"path":"res://font.ttf"}]}`, "must be relative"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			writeProjectFile(t, dir, "fonts/"+test.family+"/index.json", test.config)
			writeProjectFile(t, dir, "fonts/"+test.family+"/font.ttf", "font")
			if _, err := LoadProjectFonts(localDir{base: dir}, nil); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
	t.Run("font root is file", func(t *testing.T) {
		dir := t.TempDir()
		writeProjectFile(t, dir, "fonts", "not a directory")
		if _, err := LoadProjectFonts(localDir{base: dir}, nil); err == nil || !strings.Contains(err.Error(), "scan fonts") {
			t.Fatalf("LoadProjectFonts() error = %v, want scan fonts error", err)
		}
	})

	dir := t.TempDir()
	writeProjectFile(t, dir, "fonts/Family/index.json", `{"faces":[{"path":"font.ttf"}]}`)
	writeProjectFile(t, dir, "fonts/Family/font.ttf", "font")
	if _, err := LoadProjectFonts(localDir{base: dir}, []string{"unknown"}); err == nil {
		t.Fatal("unknown preference accepted")
	}
	if _, err := validateFontFamilyName(""); err == nil {
		t.Fatal("empty family accepted")
	}
}

func TestLoadBuilderProjectRejectsInvalidIndexWithoutPartialResult(t *testing.T) {
	for _, test := range []struct {
		name, contents string
		wantErr        error
	}{
		{name: "missing", wantErr: os.ErrNotExist},
		{name: "malformed", contents: `{"fullscreen":true,"run":`, wantErr: io.ErrUnexpectedEOF},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if test.contents != "" {
				writeProjectFile(t, dir, "custom.json", test.contents)
			}
			config := &Config{Index: "custom.json", Title: "caller title"}
			before := *config
			loaded, err := LoadBuilderProject(localDir{base: dir}, config)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("invalid index error = %v, want %v", err, test.wantErr)
			}
			if !reflect.DeepEqual(loaded, LoadedBuilderProject{}) {
				t.Fatalf("failed load published partial project: %+v", loaded)
			}
			if !reflect.DeepEqual(*config, before) {
				t.Fatal("failed load mutated caller config")
			}
		})
	}
}

func (d fakeGdDir) Open(string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), nil
}

func (d fakeGdDir) Close() error {
	return nil
}

func (d fakeGdDir) GetPath() string {
	return d.path
}

func (d localDir) Open(name string) (io.ReadCloser, error) {
	return os.Open(filepath.Join(d.base, name))
}

func (d localDir) Close() error {
	return nil
}

func (d localDir) ReadDir(name string) ([]spxfs.DirEntry, error) {
	entries, err := os.ReadDir(filepath.Join(d.base, filepath.FromSlash(name)))
	if err != nil {
		return nil, err
	}
	result := make([]spxfs.DirEntry, 0, len(entries))
	for _, entry := range entries {
		result = append(result, spxfs.DirEntry{Name: entry.Name(), IsDir: entry.IsDir()})
	}
	return result, nil
}

type projectMapDir struct{ fstest.MapFS }

func (d projectMapDir) Open(name string) (io.ReadCloser, error) { return d.MapFS.Open(name) }
func (d projectMapDir) Close() error                            { return nil }
func (d projectMapDir) ReadDir(name string) ([]spxfs.DirEntry, error) {
	entries, err := iofs.ReadDir(d.MapFS, name)
	if err != nil {
		return nil, err
	}
	return spxfs.DirEntriesFromFS(entries), nil
}

func writeProjectFile(t *testing.T, dir, relPath, content string) {
	t.Helper()

	filePath := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolveResourcePathAssetBoundary(t *testing.T) {
	if _, err := ResolveResourcePath(`sprites/A\..`, "image.png", false); err == nil {
		t.Error("accepted ambiguous parent in the resolved asset path")
	}
	for _, tt := range []struct{ base, reference, want string }{
		{"sprites/Hero", "../../shared/image.png", "shared/image.png"},
		{"", "images/../image.png", "image.png"},
		{"", "", ""},
	} {
		got, err := ResolveResourcePath(tt.base, tt.reference, false)
		if err != nil || got != tt.want {
			t.Fatalf("ResolveResourcePath(%q, %q) = %q, %v", tt.base, tt.reference, got, err)
		}
	}
	for _, reference := range []string{
		"../../../outside.png", "/outside.png", "/a/b", `..\outside.png`, "bad\x00.png",
		`nested\../outside.png`, `nested/..\outside.png`, `nested\..\outside.png`,
		`\\server\share`, `C:\a\b`, "C:/image.png", "C:image.png", "d:image.png", "../../C:image.png",
		"res://assets/image.png", "res:image.png", "file:image.png", "http:image.png", "https:image.png",
	} {
		if _, err := ResolveResourcePath("sprites/Hero", reference, false); err == nil {
			t.Errorf("accepted %q", reference)
		}
	}
}
