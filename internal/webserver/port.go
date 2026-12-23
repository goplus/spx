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

package webserver

import (
	"errors"
	"flag"
	"strconv"
)

// Zero selects an available port only when the user omitted the flag.
func RegisterPort(fs *flag.FlagSet, dst *int) {
	fs.Func("port", "Web server port (default: automatic)", func(raw string) error {
		port, err := ParsePort(raw)
		if err == nil {
			*dst = port
		}
		return err
	})
}

func ParsePort(raw string) (int, error) {
	port, err := strconv.ParseUint(raw, 10, 16)
	if err != nil || port == 0 {
		return 0, errors.New("invalid port number: expected 1–65535")
	}
	return int(port), nil
}
