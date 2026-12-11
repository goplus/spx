// SPDX-License-Identifier: Apache-2.0

package main

import "C"

//export runGo
func runGo() C.int {
	return C.int(inspectHost("bridge fixture", 17))
}

func inspectHost(label string, score int) int {
	total := len(label) + score
	return total
}

func main() {}
