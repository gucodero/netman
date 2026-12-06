package analysis

import (
	"context"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/diag"
)

// TestLoadErrors checks what Load reports before it looks for routes:
// patterns without packages, and code that does not compile, at its
// position. In gen, tagman loads the packages first and reports both.
func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":  "module example.com/broken\n\ngo 1.26.0\n",
		"main.go": "package main\n\nvar x int = \"x\"\n\nfunc main() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	load := func(pattern string) diag.Diagnostic {
		t.Helper()
		prog, diags, err := Load(Config{Context: context.Background(), Dir: dir, Patterns: []string{pattern}, Tags: "-tags="})
		if err != nil {
			t.Fatal(err)
		}
		if prog != nil || len(diags) != 1 {
			t.Fatalf("%s: program %v, diagnostics %v", pattern, prog, diags)
		}
		return diags[0]
	}

	if d := load("./empty/..."); d.Code != diag.NoPackages || d.Message != "no packages matched ./empty/..." {
		t.Errorf("no packages: %v", d)
	}
	d := load(".")
	if d.Code != diag.CompileError || filepath.Base(d.Pos.Filename) != "main.go" || d.Pos.Line != 3 || d.Pos.Column != 13 ||
		!strings.Contains(d.Message, `cannot use "x"`) {
		t.Errorf("compile error: %v", d)
	}
}

// TestParsePos has the cases of newman, where parsePos comes from: only
// the numbers at the end are a line and a column.
func TestParsePos(t *testing.T) {
	for in, want := range map[string]token.Position{
		"main.go:3:14":              {Filename: "main.go", Line: 3, Column: 14},
		"/app/users/users.go:120:2": {Filename: "/app/users/users.go", Line: 120, Column: 2},
		`C:\app\main.go:3:14`:       {Filename: `C:\app\main.go`, Line: 3, Column: 14},
		`C:\app\main.go:12`:         {Filename: `C:\app\main.go`, Line: 12},
		"main.go:3":                 {Filename: "main.go", Line: 3},
		"go.mod":                    {Filename: "go.mod"},
		"a.go:x:3":                  {Filename: "a.go:x", Line: 3},
		"a.go:x":                    {Filename: "a.go:x"},
		"a.go:1:2:3":                {Filename: "a.go:1", Line: 2, Column: 3},
		"7":                         {Filename: "7"},
		"":                          {},
		"-":                         {},
	} {
		if got := parsePos(in); got != want {
			t.Errorf("parsePos(%q) = %+v, want %+v", in, got, want)
		}
	}
}
