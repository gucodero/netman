package gen

import (
	"strings"

	"github.com/gucodero/netman/internal/pipeline"
)

// Diagnostic is a problem in the code: one of netman (NTxxx), tagman
// (TMxxx) or newman (NMxxx). Its JSON form is the one of `newman -json` and
// `tagman -json`.
type Diagnostic struct {
	// File is an absolute path; File, Line and Column are empty when the
	// problem has no position.
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Column   int      `json:"column,omitempty"`
	Severity string   `json:"severity"` // "error" or "warning"
	Code     string   `json:"code"`
	Message  string   `json:"message"`
	Details  []string `json:"details,omitempty"`
	// Doc is the address of the documentation of Code.
	Doc string `json:"doc"`
}

// IsError reports whether d stops generation.
func (d Diagnostic) IsError() bool { return d.Severity == "error" }

// String formats d as the Go compiler does.
func (d Diagnostic) String() string { return pipeline.Diagnostic(d).String() }

func (d Diagnostic) format(dir string) string {
	return pipeline.Diagnostic(d).Format(dir)
}

// Diagnostics are the diagnostics of a run.
type Diagnostics []Diagnostic

// HasErrors reports whether one of ds stops generation.
func (ds Diagnostics) HasErrors() bool {
	for _, d := range ds {
		if d.IsError() {
			return true
		}
	}
	return false
}

// Format formats ds one per line, with the paths under dir relative to it.
func (ds Diagnostics) Format(dir string) string {
	lines := make([]string, len(ds))
	for i, d := range ds {
		lines[i] = d.format(dir)
	}
	return strings.Join(lines, "\n")
}

// From the internal pipeline, preserving the public diagnostic types.
func pipelineDiagnostics(ds pipeline.Diagnostics) Diagnostics {
	if ds == nil {
		return nil
	}
	out := make(Diagnostics, len(ds))
	for i, d := range ds {
		out[i] = Diagnostic(d)
	}
	return out
}
