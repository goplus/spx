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

package main

import "testing"

func TestProjectPath(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"init", "--", "-game"}, "-game"},
		{[]string{"init", "-v=false", "new"}, "new"},
		{[]string{"init", "--controller", "Other", "--path=game"}, "game"},
		{[]string{"runweb", "--path", "--path=no"}, "--path=no"},
		{[]string{"init", "new/game"}, "new/game"},
		{[]string{"runweb", "./a game", "--no-browser"}, "./a game"},
		{[]string{"stopweb", "../demo"}, "../demo"},
		{[]string{"run", "--path", "hello world"}, "hello world"},
		{[]string{"which", "-path=/a/game"}, "/a/game"},
		{[]string{"runweb", "--port", "8107", "--path=demo"}, "demo"},
		{[]string{"run", "--", "--path=project"}, ""},
	} {
		if got := projectPath(tc.args); got != tc.want {
			t.Errorf("projectPath(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
}
