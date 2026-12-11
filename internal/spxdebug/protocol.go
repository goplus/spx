// SPDX-License-Identifier: Apache-2.0

// Package spxdebug contains the local protocol between the SPX native
// interpreter and the editor's debug adapter.
package spxdebug

const (
	AddrEnv  = "SPX_DEBUG_ADDR"
	TokenEnv = "SPX_DEBUG_TOKEN"
)

// The wire names are shared by the native probe and its host. StepOver uses
// the same name as the corresponding Debug Adapter Protocol request.
const (
	Hello       = "hello"
	Breakpoints = "breakpoints"
	Locations   = "locations"
	Stopped     = "stopped"
	Continue    = "continue"
	StepOver    = "next"
	StepIn      = "stepIn"
	StepOut     = "stepOut"
)

// Events receives engine output and source locations resolved against the
// project root. Loaded replaces the full location table for the current program.
// A stop is reported only once the host can resume the script.
type Events interface {
	Loaded(locations map[string][]int)
	Stopped(Stop)
	Output(category, text string)
}

// Stop holds the suspended script frames, innermost first. The controller resolves
// source paths against the project root before delivering the event.
type Stop struct {
	Reason string  `json:"reason,omitempty"`
	Frames []Frame `json:"frames,omitempty"`
}

type Frame struct {
	Source    string     `json:"source"`
	Line      int        `json:"line"`
	Function  string     `json:"function,omitempty"`
	Variables []Variable `json:"variables,omitempty"`
	Receiver  *Variable  `json:"receiver,omitempty"` // Script instance with its sprite and stage fields.
}

// Message is one newline-delimited JSON object. Source paths in both
// directions are relative to the project root and use slash separators.
type Message struct {
	Type         string           `json:"type"`
	Token        string           `json:"token,omitempty"`
	SupportsStep bool             `json:"supportsStep,omitempty"`
	Breakpoints  map[string][]int `json:"breakpoints,omitempty"`
	Locations    map[string][]int `json:"locations,omitempty"`
	Stop
}

// Variable is a snapshot taken while the interpreter is executing a debug reference.
type Variable struct {
	Name     string     `json:"name"`
	Type     string     `json:"type"`
	Value    string     `json:"value"`
	Children []Variable `json:"children,omitempty"`
	Indexed  bool       `json:"indexed,omitempty"` // Children are array or slice elements.
}

func IsResume(action string) bool {
	switch action {
	case Continue, StepOver, StepIn, StepOut:
		return true
	}
	return false
}
