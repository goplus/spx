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
	"math"

	spxlog "github.com/goplus/spx/v4/internal/base/log"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
)

type SoundEffectKind int

const (
	SoundPanEffect SoundEffectKind = iota
	SoundPitchEffect
)

type sound *coreproject.SoundConfig

type gameAudioState struct {
	Attenuation float64
	MaxDistance float64
	SoundObj    engine.Object
}

type soundComponent struct {
	sprite   *SpriteImpl
	soundObj engine.Object
}

type playbackOptions struct {
	loop bool
	wait bool
}

const (
	invalidSoundObject engine.Object = 0
	invalidPlaybackID  int64         = 0
)

func (p *Game) Play__0(sound SoundName) {
	p.Play__1(sound, false)
}

func (p *Game) Play__1(sound SoundName, loop bool) {
	p.playSound(nil, sound, playbackOptions{loop: loop})
}

func (p *Game) PlayAndWait(sound SoundName) {
	p.playSound(nil, sound, playbackOptions{wait: true})
}

func (p *Game) PausePlaying(sound SoundName) {
	p.withSound(sound, p.soundMgr.Pause)
}

func (p *Game) ResumePlaying(sound SoundName) {
	p.withSound(sound, p.soundMgr.Resume)
}

func (p *Game) StopPlaying(sound SoundName) {
	p.withSound(sound, p.soundMgr.Stop)
}

func (p *Game) Volume() float64 {
	return p.soundMgr.GetVolume(p.stageSoundObject())
}

func (p *Game) SetVolume(volume float64) {
	p.soundMgr.SetVolume(p.stageSoundObject(), volume)
	engine.RequestRedraw()
}

func (p *Game) ChangeVolume(dVolume float64) {
	p.soundMgr.ChangeVolume(p.stageSoundObject(), dVolume)
	engine.RequestRedraw()
}

func (p *Game) GetSoundEffect(kind SoundEffectKind) float64 {
	return p.getSoundEffect(p.stageSoundObject(), kind)
}

func (p *Game) SetSoundEffect(kind SoundEffectKind, value float64) {
	p.setSoundEffect(p.stageSoundObject(), kind, value)
	engine.RequestRedraw()
}

func (p *Game) ChangeSoundEffect(kind SoundEffectKind, delta float64) {
	p.changeSoundEffect(p.stageSoundObject(), kind, delta)
	engine.RequestRedraw()
}

func (p *Game) ClearSoundEffects() {
	p.clearSoundEffects(p.stageSoundObject())
}

func (p *Game) StopAllSounds() {
	p.soundMgr.StopAll()
}

func (p *Game) Loudness() float64 {
	return 0
}

func (p *Game) loadSound(name SoundName) (sound, error) {
	if media, ok := p.sounds[name]; ok {
		return media, nil
	}

	spxlog.Debug("LoadSound: %s", name)
	config, err := coreproject.LoadSoundConfig(p.fs, name)
	if err != nil {
		spxlog.Error("LoadSound failed: %v", err)
		return nil, err
	}
	media := &config
	p.sounds[name] = media
	return media, nil
}

// A nil source plays on the stage without distance attenuation.
func (p *Game) playSound(source *soundComponent, name SoundName, opts playbackOptions) int64 {
	var id engine.Object
	var sprite *SpriteImpl
	attenuation, maxDistance := 0.0, float64(coreproject.DefaultAudioMaxDistance)
	if source == nil {
		id = p.stageSoundObject()
	} else {
		id, sprite = source.object(), source.sprite
		attenuation, maxDistance = p.audioState.Attenuation, p.audioState.MaxDistance
	}
	media, err := p.loadSound(name)
	if err != nil {
		return invalidPlaybackID
	}
	return p.soundMgr.Play(id, media.Path, opts.loop, opts.wait, sprite, attenuation, maxDistance)
}

func (p *Game) withSound(name SoundName, action func(path string)) {
	m, err := p.loadSound(name)
	if err != nil {
		return
	}
	action(m.Path)
}

func (p *Game) stageSoundObject() engine.Object {
	return p.ensureSoundObject(&p.audioState.SoundObj)
}

func (p *Game) ensureSoundObject(soundObj *engine.Object) engine.Object {
	if *soundObj == invalidSoundObject {
		*soundObj = p.soundMgr.AllocSound()
	}
	return *soundObj
}

func (p *Game) releaseGameAudio() {
	p.soundMgr.StopAll()
	if p.audioState.SoundObj != invalidSoundObject {
		p.soundMgr.ReleaseSound(p.audioState.SoundObj)
		p.audioState.SoundObj = invalidSoundObject
	}
}

func (p *Game) getSoundEffect(soundObj engine.Object, kind SoundEffectKind) float64 {
	switch kind {
	case SoundPanEffect:
		return p.soundMgr.GetPan(soundObj)
	case SoundPitchEffect:
		return p.soundMgr.GetPitch(soundObj)
	default:
		panic("GetSoundEffect: invalid kind")
	}
}

func (p *Game) setSoundEffect(soundObj engine.Object, kind SoundEffectKind, value float64) {
	switch kind {
	case SoundPanEffect:
		p.soundMgr.SetPan(soundObj, value)
	case SoundPitchEffect:
		p.soundMgr.SetPitch(soundObj, value)
	default:
		panic("SetSoundEffect: invalid kind")
	}
}

func (p *Game) changeSoundEffect(soundObj engine.Object, kind SoundEffectKind, delta float64) {
	if math.IsNaN(delta) {
		delta = 0
	}
	p.setSoundEffect(soundObj, kind, p.getSoundEffect(soundObj, kind)+delta)
}

func (p *Game) clearSoundEffects(soundObj engine.Object) {
	if soundObj == invalidSoundObject {
		return
	}
	p.soundMgr.SetPan(soundObj, 0)
	p.soundMgr.SetPitch(soundObj, 0)
}

func (p *SpriteImpl) Play__0(sound SoundName) {
	p.Play__1(sound, false)
}

func (p *SpriteImpl) Play__1(sound SoundName, loop bool) {
	p.sound().play(sound, loop)
}

func (p *SpriteImpl) PlayWith(sound SoundName, __xgo_optional_loop bool) {
	p.sound().play(sound, __xgo_optional_loop)
}

func (p *SpriteImpl) PlayAndWait(sound SoundName) {
	p.sound().playAndWait(sound)
}

func (p *SpriteImpl) PausePlaying(sound SoundName) {
	p.g.PausePlaying(sound)
}

func (p *SpriteImpl) ResumePlaying(sound SoundName) {
	p.g.ResumePlaying(sound)
}

func (p *SpriteImpl) StopPlaying(sound SoundName) {
	p.g.StopPlaying(sound)
}

func (p *SpriteImpl) Volume() float64 {
	return p.sound().getVolume()
}

func (p *SpriteImpl) SetVolume(volume float64) {
	p.sound().setVolume(volume)
	engine.RequestRedraw()
}

func (p *SpriteImpl) ChangeVolume(dVolume float64) {
	p.sound().changeVolume(dVolume)
	engine.RequestRedraw()
}

func (p *SpriteImpl) GetSoundEffect(kind SoundEffectKind) float64 {
	return p.sound().getSoundEffect(kind)
}

func (p *SpriteImpl) SetSoundEffect(kind SoundEffectKind, value float64) {
	p.sound().setSoundEffect(kind, value)
	engine.RequestRedraw()
}

func (p *SpriteImpl) ChangeSoundEffect(kind SoundEffectKind, delta float64) {
	p.sound().changeSoundEffect(kind, delta)
	engine.RequestRedraw()
}

func (p *SpriteImpl) ClearSoundEffects() {
	p.sound().clearSoundEffects()
}

// cloneFor creates a new sound component for newSprite without sharing playback state.
func (s *soundComponent) cloneFor(newSprite *SpriteImpl) *soundComponent {
	cloned := &soundComponent{
		sprite: newSprite,
	}
	if s.soundObj != invalidSoundObject {
		cloned.soundObj = newSprite.g.soundMgr.CloneSoundEffects(s.soundObj)
	}
	return cloned
}

func (s *soundComponent) onDestroy() {
	if s.soundObj != invalidSoundObject {
		s.sprite.g.soundMgr.ReleaseSound(s.soundObj)
		s.soundObj = invalidSoundObject
	}
}

func (s *soundComponent) object() engine.Object {
	return s.sprite.g.ensureSoundObject(&s.soundObj)
}

func (s *soundComponent) play(name SoundName, loop bool) int64 {
	return s.sprite.g.playSound(s, name, playbackOptions{loop: loop})
}

func (s *soundComponent) playAndWait(name SoundName) {
	s.sprite.g.playSound(s, name, playbackOptions{wait: true})
}

func (s *soundComponent) getVolume() float64 {
	return s.sprite.g.soundMgr.GetVolume(s.object())
}

func (s *soundComponent) setVolume(volume float64) {
	s.sprite.g.soundMgr.SetVolume(s.object(), volume)
}

func (s *soundComponent) changeVolume(delta float64) {
	s.sprite.g.soundMgr.ChangeVolume(s.object(), delta)
}

func (s *soundComponent) getSoundEffect(kind SoundEffectKind) float64 {
	return s.sprite.g.getSoundEffect(s.object(), kind)
}

func (s *soundComponent) setSoundEffect(kind SoundEffectKind, value float64) {
	s.sprite.g.setSoundEffect(s.object(), kind, value)
}

func (s *soundComponent) changeSoundEffect(kind SoundEffectKind, delta float64) {
	s.sprite.g.changeSoundEffect(s.object(), kind, delta)
}

func (s *soundComponent) clearSoundEffects() {
	s.sprite.g.clearSoundEffects(s.soundObj)
}
