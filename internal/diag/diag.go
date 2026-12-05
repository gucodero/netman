// Package diag defines the compiler-style diagnostics reported by the netman
// generator.
package diag

import (
	"fmt"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
)

// Severity tells whether a diagnostic aborts generation.
type Severity uint8

const (
	// Error diagnostics abort generation.
	Error Severity = iota
	// Warning diagnostics are printed but do not abort generation.
	Warning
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

// String formats the diagnostic like the Go compiler does, with the code at
// the end of the first line as staticcheck does:
//
//	file.go:12:6: netman: message (NT201)
//		detail
func (d Diagnostic) String() string { return d.format("") }

func (d Diagnostic) format(baseDir string) string {
	var b strings.Builder
	if d.Pos.IsValid() {
		pos := d.Pos
		pos.Filename = relativize(baseDir, pos.Filename)
		b.WriteString(pos.String())
		b.WriteString(": ")
	}
	b.WriteString("netman: ")
	if d.Severity == Warning {
		b.WriteString("warning: ")
	}
	b.WriteString(d.Message)
	if d.Code != "" {
		b.WriteString(" (" + string(d.Code) + ")")
	}
	for _, line := range d.Details {
		if baseDir != "" {
			// Details may embed positions; shorten them like the main one.
			line = strings.ReplaceAll(line, baseDir+string(filepath.Separator), "")
		}
		b.WriteString("\n\t")
		b.WriteString(line)
	}
	return b.String()
}

func relativize(baseDir, filename string) string {
	if baseDir == "" || !filepath.IsAbs(filename) {
		return filename
	}
	rel, err := filepath.Rel(baseDir, filename)
	if err != nil || strings.HasPrefix(rel, "..") {
		return filename
	}
	return rel
}

// List is an ordered collection of diagnostics. A List containing at least
// one Error-severity diagnostic is returned as an error by the generator.
type List []Diagnostic

// Report appends a diagnostic with the given code, whose severity it takes.
// It panics if the code is not registered: that is a bug in netman.
func (l *List) Report(code Code, pos token.Position, format string, args ...any) *Diagnostic {
	info, ok := Explain(code)
	if !ok {
		panic("netman: unregistered diagnostic code " + string(code))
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

// Errors returns only the Error-severity diagnostics.
func (l List) Errors() List { return l.filter(Error) }

// Warnings returns only the Warning-severity diagnostics.
func (l List) Warnings() List { return l.filter(Warning) }

func (l List) filter(sev Severity) List {
	var out List
	for _, d := range l {
		if d.Severity == sev {
			out = append(out, d)
		}
	}
	return out
}

// Sort orders diagnostics by file, line and column, keeping diagnostics
// without a position at the end.
func (l List) Sort() {
	sort.SliceStable(l, func(i, j int) bool {
		a, b := l[i].Pos, l[j].Pos
		if a.IsValid() != b.IsValid() {
			return a.IsValid()
		}
		if a.Filename != b.Filename {
			return a.Filename < b.Filename
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Column < b.Column
	})
}

// Format renders every diagnostic on its own line(s), with file names made
// relative to baseDir when possible.
func (l List) Format(baseDir string) string {
	lines := make([]string, len(l))
	for i, d := range l {
		lines[i] = d.format(baseDir)
	}
	return strings.Join(lines, "\n")
}

// Error implements the error interface so a List can be returned as an error.
func (l List) Error() string { return l.Format("") }
