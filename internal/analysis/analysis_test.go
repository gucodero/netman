package analysis

import (
	"context"
	"go/ast"
	"go/parser"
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

// TestGeneratedNames ties what this package knows of the names that codegen
// declares to the generated files of examples/basic, which
// TestExamplesUpToDate of gen keeps up to date. Every name of package level
// is reserved, so that checkProgram reports the application that declares
// it. And what netman declares for a route is netman, nothing or a prefix
// of derived, and the Func of the route: nameFuncs keeps the routes apart
// with those prefixes only.
func TestGeneratedNames(t *testing.T) {
	var names, funcs []string // of package level, and the methods of the client: a Func each
	for _, name := range []string{Filename, "netman_gen_test.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "..", "examples", "basic", name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				switch {
				case d.Recv == nil && d.Name.Name == "init":
					// It declares no identifier: the application can have its own.
				case d.Recv == nil:
					names = append(names, d.Name.Name)
				case d.Name.IsExported():
					funcs = append(funcs, d.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						names = append(names, spec.Name.Name)
					case *ast.ValueSpec:
						for _, id := range spec.Names {
							names = append(names, id.Name)
						}
					}
				}
			}
		}
	}
	if len(names) == 0 || len(funcs) == 0 {
		t.Fatalf("examples/basic declares %d names and %d methods of the client", len(names), len(funcs))
	}
	for _, name := range names {
		if !IsReserved(name) {
			t.Errorf("netman declares %s, which IsReserved does not reserve: an application that declares it gets code that does not compile", name)
		}
	}
	for _, problem := range generatedFor(names, funcs) {
		t.Error(problem)
	}
}

// generatedFor checks the names that netman declares for the routes whose
// Funcs are funcs, among names, and returns what is wrong: a name with a
// prefix that derived does not have, or a prefix of derived that no name
// has.
func generatedFor(names, funcs []string) []string {
	isFunc := make(map[string]bool)
	for _, fn := range funcs {
		isFunc[fn] = true
	}
	prefixes := append([]string{""}, derived...)
	var problems []string
	seen := make(map[string]bool)
	for _, name := range names {
		// The name of a route is netman, a known prefix and exactly one
		// Func: a Func can be inside another, as Get is in GetTags.
		known := false
		if rest, ok := strings.CutPrefix(name, "netman"); ok {
			for _, prefix := range prefixes {
				if fn, ok := strings.CutPrefix(rest, prefix); ok && isFunc[fn] {
					seen[prefix], known = true, true
				}
			}
		}
		if known {
			continue
		}
		for _, fn := range funcs {
			if strings.Contains(name, fn) {
				problems = append(problems, "netman declares "+name+" for the route "+fn+": nameFuncs does not know that name; add its prefix to derived")
				break
			}
		}
	}
	for _, prefix := range prefixes {
		if !seen[prefix] {
			problems = append(problems, "no route of examples/basic declares netman"+prefix+"<Func>; if codegen does not either, remove it from derived")
		}
	}
	return problems
}

// TestGeneratedFor checks the check of TestGeneratedNames with names that
// examples/basic does not have: a Func that is the beginning of another,
// and a name with a prefix that nameFuncs does not know.
func TestGeneratedFor(t *testing.T) {
	funcs := []string{"UsersControllerGet", "UsersControllerGetTags"}
	var names []string
	for _, fn := range funcs {
		names = append(names, "netman"+fn, "netmanCall"+fn, "netmanParams"+fn)
	}
	names = append(names, "netmanHandler", "serve")
	if got := generatedFor(names, funcs); len(got) != 0 {
		t.Errorf("Get and GetTags: %q", got)
	}
	got := generatedFor(append(names, "netmanBindUsersControllerGetTags"), funcs)
	if len(got) != 1 || !strings.HasPrefix(got[0], "netman declares netmanBindUsersControllerGetTags for the route UsersControllerGet") {
		t.Errorf("a prefix that derived does not have: %q", got)
	}
	got = generatedFor(names[:1], funcs[:1])
	if len(got) != len(derived) || !strings.HasPrefix(got[0], "no route of examples/basic declares netmanCall<Func>") {
		t.Errorf("only netman<Func>: %q", got)
	}
}
