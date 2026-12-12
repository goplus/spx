//go:build !js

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

package spx

import (
	"slices"
	"testing"

	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/internal/engine/wrap"
	pkgengine "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

func TestDeleteCloneStopsWaitingSoundThroughMainThread(t *testing.T) {
	game := setupCloneLimitGame(t)
	platform := &eventDispatchPlatform{}
	platform.useCurrentAsMainThread()
	previousPlatform := pkgengine.PlatformMgr
	pkgengine.PlatformMgr = platform
	t.Cleanup(func() { pkgengine.PlatformMgr = previousPlatform })
	wrapperBackend := &waitingSoundAudioBackend{playing: make(map[int64]bool)}
	t.Cleanup(wrap.BindManagers([]pkgengine.IManager{wrapperBackend}))
	wrap.Init(engine.WaitMainThread)
	game.soundMgr.Init(&engine.Managers().AudioMgr)
	game.sounds = map[string]sound{"voice": &coreproject.SoundConfig{Path: "voice.wav"}}

	original := newCloneLimitSprite(game, "speaker")
	clone := createRuntimeClone(&original.SpriteImpl)
	continued := false
	waiter := scheduler.Create(clone, func(coroutine.Thread) {
		clone.PlayAndWait("voice")
		continued = true
	})
	scheduler.Update()
	scheduler.JoinFirstSlice(waiter)
	if !wrapperBackend.playing[1] {
		t.Fatal("clone did not start its waiting sound")
	}

	deleter := scheduler.Create(clone, func(coroutine.Thread) { clone.DeleteThisClone() })
	joinAnimationThread(t, scheduler, deleter)
	joinAnimationThread(t, scheduler, waiter)

	if continued {
		t.Fatal("deleted clone continued after PlayAndWait")
	}
	if !slices.Equal(wrapperBackend.stops, []int64{1}) || wrapperBackend.playing[1] {
		t.Fatalf("waiting sound cleanup: stops=%v playing=%v", wrapperBackend.stops, wrapperBackend.playing)
	}
	if !slices.Equal(wrapperBackend.destroys, []pkgengine.Object{1}) {
		t.Fatalf("released sound objects = %v, want [1]", wrapperBackend.destroys)
	}
}

type waitingSoundAudioBackend struct {
	pkgengine.IManager
	pkgengine.IAudioMgr
	nextPlayback int64
	playing      map[int64]bool
	stops        []int64
	destroys     []pkgengine.Object
}

func (b *waitingSoundAudioBackend) CreateAudio() pkgengine.Object { return 1 }

func (b *waitingSoundAudioBackend) DestroyAudio(obj pkgengine.Object) {
	b.destroys = append(b.destroys, obj)
}

func (b *waitingSoundAudioBackend) PlayWithAttenuation(pkgengine.Object, string, pkgengine.Object, float64, float64) int64 {
	b.nextPlayback++
	b.playing[b.nextPlayback] = true
	return b.nextPlayback
}

func (b *waitingSoundAudioBackend) Stop(id int64) {
	b.playing[id] = false
	b.stops = append(b.stops, id)
}

func (b *waitingSoundAudioBackend) IsPlaying(id int64) bool { return b.playing[id] }
