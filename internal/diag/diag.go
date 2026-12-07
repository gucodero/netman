// Package diag defines the diagnostics that the analysis of netman reports
// and their codes. Package gen gives them their public form, sorts them and
// formats them, with those of tagman and newman.
//
// This file began as the diag.go of tagman and newman. It has only what
// netman uses: it is not kept in step with theirs.
package diag

import (
	"fmt"
	"go/token"
)

// Severity describes how netman handles a diagnostic code.
type Severity uint8

const (
	// Error diagnostics abort generation.
	Error Severity = iota
	// Warning diagnostics are printed but do not abort generation.
	Warning
	// Retired codes are documented but no longer reported.
	Retired
)

// Diagnostic is a problem found in the user's code, anchored at a source
// position.
type Diagnostic struct {
	Pos      token.Position
	Severity Severity
	// Code identifies the problem; Explain documents it.
	Code Code
	// Message is the first line of the diagnostic.
	Message string
	// Details are extra lines (cycle paths, hints) printed indented below
	// the message.
	Details []string
}

// List is an ordered collection of diagnostics. The analysis returns it
// next to its result: it is not an error.
type List []Diagnostic

// Report appends a diagnostic with the given code, whose severity it takes.
// It panics if the code is unregistered or retired: that is a bug in netman.
func (l *List) Report(code Code, pos token.Position, format string, args ...any) *Diagnostic {
	info, ok := Explain(code)
	if !ok {
		panic("netman: unregistered diagnostic code " + string(code))
	}
	if info.Severity == Retired {
		panic("netman: retired diagnostic code " + string(code))
	}
	*l = append(*l, Diagnostic{Pos: pos, Severity: info.Severity, Code: code, Message: fmt.Sprintf(format, args...)})
	return &(*l)[len(*l)-1]
}

// HasErrors reports whether the list contains an Error-severity diagnostic.
func (l List) HasErrors() bool {
	for _, d := range l {
		if d.Severity == Error {
			return true
		}
	}
	return false
}
