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

package workflow

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/spxpath"
	"github.com/goplus/spx/v4/internal/cmd/buildctl/shared"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/release"
)

type buildStep struct {
	name      string
	signature func() (string, error)
}

type buildState struct {
	root, bin, target string
	names             launchpack.RuntimeNames
	force             bool
	signatures        map[string]string
	pending           []buildStep
}

func loadBuildState(root, target string, force bool) (*buildState, error) {
	bin, err := shared.ResolveBinDir(root)
	if err != nil {
		return nil, err
	}
	names, err := launchpack.RuntimeNamesFor(release.DefaultRuntimeLock().RuntimeVersion, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	s := &buildState{root: root, bin: bin, target: target, names: names, force: force}
	data, err := os.ReadFile(s.path())
	if err != nil || json.Unmarshal(data, &s.signatures) != nil || s.signatures == nil {
		s.signatures = make(map[string]string)
	}
	return s, nil
}

func (s *buildState) path() string {
	return filepath.Join(s.root, ".spx", "dev.json")
}

func (s *buildState) changed(name, input string, dependencyChanged bool, outputs ...string) bool {
	return s.track(name, dependencyChanged, func() (string, error) {
		if err := spxpath.CheckRuntimeFiles(outputs...); err != nil {
			return "", err
		}
		return hashFiles(input, outputs)
	})
}

func (s *buildState) track(name string, dependencyChanged bool, signature func() (string, error)) bool {
	if prev := s.signatures[name]; !s.force && !dependencyChanged && prev != "" {
		if sig, err := signature(); err == nil && sig == prev {
			return false
		}
	}
	fmt.Printf("[%s] rebuild: %s\n", s.target, name)
	s.pending = append(s.pending, buildStep{name, signature})
	return true
}

// Save pre-build inputs and post-build outputs only after every step succeeds.
func (s *buildState) save() error {
	if len(s.pending) == 0 {
		fmt.Printf("[%s] all steps up to date\n", s.target)
		return nil
	}
	for _, step := range s.pending {
		sig, err := step.signature()
		if err != nil {
			return fmt.Errorf("verify %s: %w", step.name, err)
		}
		s.signatures[step.name] = sig
	}
	return fileutil.WriteFileAtomic(s.path(), func(f *os.File) error {
		return json.NewEncoder(f).Encode(s.signatures)
	}, nil)
}
