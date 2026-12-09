package pipeline

import (
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"

	newman "github.com/gucodero/newman/gen"
	tagman "github.com/gucodero/tagman/gen"
	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/internal/diag"
)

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

func FromList(l diag.List) Diagnostics {
	out := make(Diagnostics, len(l))
	for i, d := range l {
		out[i] = Diagnostic{
			File: d.Pos.Filename, Line: d.Pos.Line, Column: d.Pos.Column,
			Severity: d.Severity.String(), Code: string(d.Code), Message: d.Message, Details: d.Details, Doc: diag.DocURL,
		}
	}
	return out
}

// fromTagman and fromNewman copy the diagnostics field by field: a
// conversion of the struct would stop compiling when tagman or newman add
// a field to theirs.
func fromTagman(ds tagman.Diagnostics) Diagnostics {
	out := make(Diagnostics, len(ds))
	for i, d := range ds {
		out[i] = Diagnostic{File: d.File, Line: d.Line, Column: d.Column, Severity: d.Severity, Code: d.Code, Message: d.Message, Details: d.Details, Doc: d.Doc}
	}
	return out
}

func fromNewman(ds newman.Diagnostics) Diagnostics {
	out := make(Diagnostics, len(ds))
	for i, d := range ds {
		out[i] = Diagnostic{File: d.File, Line: d.Line, Column: d.Column, Severity: d.Severity, Code: d.Code, Message: d.Message, Details: d.Details, Doc: d.Doc}
	}
	return out
}

// SharedMCPRule is the optional receiver rule installed by init and new mcp.
func SharedMCPRule(module string) newman.Rule {
	return newman.Rule{Structs: "*MCP", Packages: module + "/internal/*/api", Lifetime: "auto"}
}

// omitUnusedSharedMCP identifies the scaffold rule by its YAML position and
// parsed fields. Newman still sees the rule and generates any matching types.
func omitUnusedSharedMCP(ds newman.Diagnostics, module *packages.Module) newman.Diagnostics {
	if module == nil {
		return ds
	}
	path := filepath.Join(module.Dir, newmanConfig)
	unused := func(d newman.Diagnostic) bool {
		return d.Code == "NM603" && d.Severity == "warning" && d.File == path
	}
	if !slices.ContainsFunc(ds, unused) {
		return ds
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return ds
	}
	config, _ := newman.ParseConfig(path, src)
	if config == nil {
		return ds
	}
	shared := SharedMCPRule(module.Path)
	return slices.DeleteFunc(slices.Clone(ds), func(d newman.Diagnostic) bool {
		if !unused(d) {
			return false
		}
		return slices.ContainsFunc(config.Rules, func(rule newman.Rule) bool {
			want := shared
			want.Position = newman.Position{File: d.File, Line: d.Line, Column: d.Column}
			return rule == want
		})
	})
}

func sorted(ds Diagnostics) Diagnostics {
	slices.SortStableFunc(ds, func(a, b Diagnostic) int {
		if (a.File == "") != (b.File == "") {
			if a.File == "" {
				return 1
			}
			return -1
		}
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return a.Column - b.Column
	})
	return ds
}

// String formats d as the Go compiler does, with the tool that reports it
// and the code at the end of the first line.
func (d Diagnostic) String() string { return d.Format("") }

func (d Diagnostic) Format(dir string) string {
	var b strings.Builder
	if d.File != "" {
		pos := token.Position{Filename: relative(dir, d.File), Line: d.Line, Column: d.Column}
		b.WriteString(pos.String() + ": ")
	}
	b.WriteString(tool(d.Code) + ": ")
	if !d.IsError() {
		b.WriteString("warning: ")
	}
	b.WriteString(d.Message)
	if d.Code != "" {
		b.WriteString(" (" + d.Code + ")")
	}
	for _, line := range d.Details {
		if dir != "" {
			line = strings.ReplaceAll(line, dir+string(filepath.Separator), "")
		}
		b.WriteString("\n\t" + line)
	}
	return b.String()
}

func tool(code string) string {
	switch {
	case strings.HasPrefix(code, "TM"):
		return "tagman"
	case strings.HasPrefix(code, "NM"):
		return "newman"
	}
	return "netman"
}

func relative(dir, file string) string {
	if dir == "" || !filepath.IsAbs(file) {
		return file
	}
	rel, err := filepath.Rel(dir, file)
	if err != nil || strings.HasPrefix(rel, "..") {
		return file
	}
	return rel
}

// Format formats ds one per line, with the paths under dir relative to it.
func (ds Diagnostics) Format(dir string) string {
	lines := make([]string, len(ds))
	for i, d := range ds {
		lines[i] = d.Format(dir)
	}
	return strings.Join(lines, "\n")
}
