/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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

package command

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/base/webmode"
)

func (cmd *CmdTool) which() error {
	path, err := cliPath()
	if err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}

// An explicit mode checks only that Web installation. Otherwise check all
// installed Web modes and allow a desktop-only or Web-only setup.
func (cmd *CmdTool) doctor() error {
	fmt.Printf("SPX %s\nInstallation: %s\n", cmd.Version, cmd.BinDir)
	if mode := cmd.Args.Mode; mode != "" && mode != "none" {
		if err := webmode.Validate(mode); err != nil {
			return err
		}
		return cmd.checkWeb(mode)
	}
	native, desktopErr := cmd.resolveInterpretedRuntimeAssets()
	if desktopErr == nil {
		fmt.Printf("Desktop: ready (%s)\n", native.EnginePath)
	}
	var problems []error
	foundWeb := false
	for _, mode := range []string{webmode.Normal, webmode.Minigame, webmode.Miniprogram} {
		if _, err := os.Stat(cmd.webRuntime(mode).templateDir); errors.Is(err, os.ErrNotExist) {
			continue
		}
		foundWeb = true
		if err := cmd.checkWeb(mode); err != nil {
			problems = append(problems, err)
		}
	}
	if desktopErr != nil && (!foundWeb || !cmd.desktopAbsent(desktopErr)) {
		problems = append(problems, fmt.Errorf("desktop: %w (run make setup)", desktopErr))
	}
	return errors.Join(problems...)
}

// A Web-only install includes the bridge but has neither a desktop engine nor a PCK.
func (cmd *CmdTool) desktopAbsent(err error) bool {
	missing, ok := errors.AsType[*os.PathError](err)
	if !ok || !errors.Is(missing, os.ErrNotExist) {
		return false
	}
	names, err := cmd.runtimeNames()
	if err != nil || missing.Path != filepath.Join(cmd.BinDir, names.Engine) {
		return false
	}
	_, err = os.Lstat(filepath.Join(cmd.BinDir, names.Pack))
	return errors.Is(err, os.ErrNotExist)
}

func (cmd *CmdTool) checkWeb(mode string) error {
	if err := cmd.webRuntime(mode).validate(); err != nil {
		return err
	}
	fmt.Printf("Web (%s): ready\n", mode)
	return nil
}
