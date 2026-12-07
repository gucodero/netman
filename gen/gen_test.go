package gen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	newman "github.com/gucodero/newman/gen"
	tagman "github.com/gucodero/tagman/gen"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/codegen"
	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/openapi"
)

var update = flag.Bool("update", false, "rewrite the .golden files")

func fixture(name string) string {
	dir, _ := filepath.Abs(filepath.Join("testdata", name))
	return dir
}

// golden compares got with the file name of a fixture, or writes it with
// -update.
func golden(t *testing.T, path, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; go test ./gen -update writes it", err)
	}
	if got != string(want) {
		t.Errorf("output differs from %s; run go test ./gen -update and review the diff. Got:\n%s", path, got)
	}
}

// slow skips, with -short, a test that runs the generators: each run loads
// the packages of an application several times with the go command, and
// those of the fixtures that are executed build and run their tests too.
func slow(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs the generators, which load the packages of an application")
	}
}

// file returns the generated file of res with the base name name.
func file(t *testing.T, res *Result, name string) File {
	t.Helper()
	for _, f := range res.Files {
		if filepath.Base(f.Path) == name {
			return f
		}
	}
	t.Fatalf("no %s among the %d files", name, len(res.Files))
	return File{}
}

// checkLocals checks, in the files of netman of res, that every name that
// a function declares (parameters, results and variables) is one that
// internal/codegen keeps from the imports: a variable with the name of an
// imported package hides it, and the file stops compiling in the
// application that has a package with that name.
func checkLocals(t *testing.T, res *Result) {
	t.Helper()
	for _, name := range []string{analysis.Filename, codegen.TestFilename} {
		f := file(t, res, name)
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, f.Path, f.Source, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		declared := func(ids ...*ast.Ident) {
			for _, id := range ids {
				if id.Name != "_" && !codegen.IsLocal(id.Name, name == codegen.TestFilename) {
					t.Errorf("%s:%d declares %s in a function, and an import could take that name: add it to the locals of internal/codegen",
						name, fset.Position(id.Pos()).Line, id.Name)
				}
			}
		}
		fields := func(lists ...*ast.FieldList) {
			for _, l := range lists {
				if l == nil {
					continue
				}
				for _, field := range l.List {
					declared(field.Names...)
				}
			}
		}
		idents := func(exprs ...ast.Expr) {
			for _, e := range exprs {
				if id, ok := e.(*ast.Ident); ok {
					declared(id)
				}
			}
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				fields(n.Recv)
			case *ast.FuncType:
				fields(n.TypeParams, n.Params, n.Results)
			case *ast.AssignStmt:
				if n.Tok == token.DEFINE {
					idents(n.Lhs...)
				}
			case *ast.RangeStmt:
				if n.Tok == token.DEFINE {
					idents(n.Key, n.Value)
				}
			case *ast.DeclStmt:
				for _, spec := range n.Decl.(*ast.GenDecl).Specs {
					if v, ok := spec.(*ast.ValueSpec); ok {
						declared(v.Names...)
					}
				}
			}
			return true
		})
	}
}

// diagnosticFixtures are the fixtures of TestDiagnostics: every directory
// of testdata, except those of another test, which have a main_test.go
// (runFixture) or an openapi.golden (TestOpenAPI). A new fixture needs no
// registration, and one without its diagnostics.golden fails.
func diagnosticFixtures(t *testing.T) []string {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		other := false
		for _, f := range []string{"main_test.go", "openapi.golden"} {
			if _, err := os.Stat(filepath.Join("testdata", e.Name(), f)); err == nil {
				other = true
			}
		}
		if !other {
			names = append(names, e.Name())
		}
	}
	return names
}

// TestDiagnostics runs netman on one fixture per kind of problem and
// compares its diagnostics with diagnostics.golden.
func TestDiagnostics(t *testing.T) {
	slow(t)
	for _, name := range diagnosticFixtures(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := fixture(name)
			res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}})
			if err != nil {
				t.Fatal(err)
			}
			// newman.yaml is shared, in the parent directory.
			got := strings.ReplaceAll(res.Diagnostics.Format(dir), filepath.Dir(dir)+string(filepath.Separator), "../") + "\n"
			if name == "noroutes" && !res.OK() {
				t.Errorf("noroutes must generate: %s", got)
			}
			golden(t, filepath.Join(dir, "diagnostics.golden"), got)
		})
	}
}

// TestExamplesUpToDate checks that the generated files of the examples are
// those that netman generates; -update rewrites them.
func TestExamplesUpToDate(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatal(res.Diagnostics.Format(dir))
	}
	checkLocals(t, res)
	if *update {
		if err := res.Write(); err != nil {
			t.Fatal(err)
		}
		return
	}
	statuses, err := res.Check()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range statuses {
		if s.Status != UpToDate {
			t.Errorf("%s is %s; run go generate ./examples/... or go test ./gen -update", s.Path, s.Status)
		}
	}
	if len(statuses) != 7 {
		t.Errorf("want the files of tagman, newman (2) and netman (4), got %v", statuses)
	}
}

// TestStale checks that stale generated files that no longer compile, of
// newman and netman, do not stop netman: it regenerates them.
func TestStale(t *testing.T) {
	slow(t)
	src, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	res, err := Run(context.Background(), Config{Dir: src, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		filepath.Join(src, "netman_gen.go"):                  []byte("// Code generated by netman. DO NOT EDIT.\n\npackage main\n\nfunc broken( {\n"),
		filepath.Join(src, "netman_gen_test.go"):             []byte("// Code generated by netman. DO NOT EDIT.\n\npackage main\n\nvar _ = gone\n"),
		filepath.Join(src, "newman_gen.go"):                  []byte(newman.Header + "\n\npackage main\n\nvar _ = undefinedThing\n"),
		filepath.Join(src, "users", "newman_structs_gen.go"): []byte(newman.Header + "\n\npackage users\n\nvar _ = UsersController{nope: 1}\n"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatal(res.Diagnostics.Format(src))
	}
	if src := file(t, res, analysis.Filename).Source; len(res.Files) != 7 || !strings.Contains(string(src), "func serve() int") {
		t.Errorf("want seven files and a netman_gen.go with serve, got %d and:\n%s", len(res.Files), src)
	}
}

// TestCancel checks that a cancelled context is an error, not diagnostics.
func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, Config{Dir: fixture("noroutes")}); err == nil {
		t.Error("no error with a cancelled context")
	}
}

// TestParams generates the fixture params in memory and runs its test with
// the generated files as an overlay of the go command: each kind of
// parameter is read, and a bad value is a 400.
func TestParams(t *testing.T) { runFixture(t, "params") }

// TestRouterError runs a fixture whose middleware cannot be built: main
// exits with 1, and netmanHandler answers 500.
func TestRouterError(t *testing.T) { runFixture(t, "routererr") }

// TestHealth runs a fixture whose controller is in a package that the
// generated code does not name, and whose code uses netmanOpenAPISpec.
func TestHealth(t *testing.T) { runFixture(t, "health") }

// TestRegister checks that netman_gen.go registers the application in an
// init only in a package main: the output package of servelib is a
// library, srv, which gets serve alone, as before netman.Run. A binary
// with two such libraries would call netman.Register twice.
func TestRegister(t *testing.T) {
	slow(t)
	const register = "netman.Register(netman.App{Start: newmanStart, Close: newmanClose, Config: netmanConfig, Router: netmanRouter})"
	const (
		inMain = "// Deprecated: main calls netman.Run(), which serves what init registers.\nfunc serve() int {"
		inLib  = "// Deprecated: move NewmanScope, NetmanConfig and the directives of the API to\n// the package main, which calls netman.Run().\nfunc serve() int {"
	)
	for _, c := range []struct {
		fixture, file string
		init          bool
		deprecated    string
	}{
		{"servecalled", "netman_gen.go", true, inMain},
		{"servelib", filepath.Join("srv", "netman_gen.go"), false, inLib},
	} {
		t.Run(c.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixture(c.fixture)
			res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}})
			if err != nil {
				t.Fatal(err)
			}
			if !res.OK() {
				t.Fatal(res.Diagnostics.Format(dir))
			}
			src := string(file(t, res, analysis.Filename).Source)
			if f := file(t, res, analysis.Filename).Path; f != filepath.Join(dir, c.file) {
				t.Errorf("netman_gen.go is %s, want %s", f, c.file)
			}
			if got := strings.Contains(src, "func init() {") && strings.Contains(src, register); got != c.init {
				t.Errorf("init with %s: %v, want %v:\n%s", register, got, c.init, src)
			}
			if !strings.Contains(src, c.deprecated) {
				t.Errorf("serve is not deprecated with %q:\n%s", c.deprecated, src)
			}
		})
	}
}

// TestConfigError runs a fixture whose NetmanConfig fails: main exits with
// 1, and the client panics.
func TestConfigError(t *testing.T) { runFixture(t, "configerr") }

// runFixture generates the code of a fixture in memory and runs its tests
// with it. The fixtures have between them every branch of the templates:
// their generated files are the ones that checkLocals reads.
func runFixture(t *testing.T, name string) {
	slow(t)
	dir := fixture(name)
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatal(res.Diagnostics.Format(dir))
	}
	checkLocals(t, res)
	// The go command takes the overlay as paths of files with the content.
	replace := make(map[string]string)
	for path, src := range res.Overlay() {
		f := filepath.Join(t.TempDir(), filepath.Base(path))
		if err := os.WriteFile(f, src, 0o644); err != nil {
			t.Fatal(err)
		}
		replace[path] = f
	}
	ov, _ := json.Marshal(map[string]any{"Replace": replace})
	overlay := filepath.Join(t.TempDir(), "overlay.json")
	if err := os.WriteFile(overlay, ov, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-count=1", "-overlay="+overlay, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("go test in testdata/%s: %v\n%s", name, err, out)
	}
}

// TestOpenAPI compares the openapi.json of a fixture with each shape of
// type and each rule of tagman with openapi.golden, and checks that each
// $ref resolves and that only the rules of the fixture are in
// x-tagman-rules: a rule of tagman there is one that netman does not know.
// The warnings of the fixture are in diagnostics.golden.
func TestOpenAPI(t *testing.T) {
	slow(t)
	dir := fixture("openapi")
	// The other package is loaded as an import, outside the route patterns.
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{".", "./api"}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatal(res.Diagnostics.Format(dir))
	}
	spec := file(t, res, "openapi.json").Source
	for _, note := range []string{"Used to build the public URL.", "Correlates the request with a trace."} {
		if bytes.Contains(spec, []byte(note)) {
			t.Errorf("trailing comment %q appears in openapi.json", note)
		}
	}
	golden(t, filepath.Join(dir, "openapi.golden"), string(spec))
	golden(t, filepath.Join(dir, "diagnostics.golden"), strings.ReplaceAll(res.Diagnostics.Format(dir), filepath.Dir(dir)+string(filepath.Separator), "../")+"\n")
	var doc map[string]any
	if err := json.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			if r, ok := v["$ref"].(string); ok {
				if _, found := schemas[strings.TrimPrefix(r, "#/components/schemas/")]; !found {
					t.Errorf("$ref %s does not resolve", r)
				}
			}
			rules, _ := v["x-tagman-rules"].([]any)
			for _, r := range rules {
				if name := r.(map[string]any)["rule"]; name != "even" && name != "multiple" {
					t.Errorf("x-tagman-rules has %v, which is not a rule of the fixture", name)
				}
			}
			for _, x := range v {
				walk(x)
			}
		case []any:
			for _, x := range v {
				walk(x)
			}
		}
	}
	walk(doc)
}

func TestTagDescriptions(t *testing.T) {
	slow(t)
	dir := fixture("tagdescription")
	main := filepath.Join(dir, "main.go")
	src, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}

	const winner = "ItemsController manages inventory."
	const catalogDoc = "// Items serves the public catalog."
	for _, tt := range []struct {
		name        string
		replacement string
		warnings    int
	}{
		{name: "different", replacement: catalogDoc, warnings: 1},
		{name: "equal", replacement: "// " + winner},
		{name: "undocumented", replacement: ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
				main: bytes.Replace(src, []byte(catalogDoc), []byte(tt.replacement), 1),
			}}
			res, err := Run(context.Background(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			if !res.OK() {
				t.Fatal(res.Diagnostics.Format(dir))
			}
			warnings := 0
			for _, d := range res.Diagnostics {
				if d.Code == string(diag.TagConflict) {
					warnings++
				}
			}
			if warnings != tt.warnings {
				t.Errorf("got %d tag conflicts, want %d: %s", warnings, tt.warnings, res.Diagnostics.Format(dir))
			}

			var doc struct {
				Tags       []map[string]string
				Components struct {
					Schemas map[string]map[string]any
				}
			}
			if err := json.Unmarshal(file(t, res, "openapi.json").Source, &doc); err != nil {
				t.Fatal(err)
			}
			wantTags := []map[string]string{{"name": "Items", "description": winner}}
			if !reflect.DeepEqual(doc.Tags, wantTags) {
				t.Errorf("tags = %v, want %v", doc.Tags, wantTags)
			}

			schemas := doc.Components.Schemas
			if got := schemas["Entry"]["description"]; got != "Entry identifies an item." {
				t.Errorf("Entry description = %q", got)
			}
			for _, name := range []string{"Inventory", "Segment"} {
				schema := schemas[name]
				if schema["type"] != "object" {
					t.Fatalf("missing object schema for %s: %v", name, schema)
				}
				if desc, found := schema["description"]; found {
					t.Errorf("%s unexpectedly has a description: %q", name, desc)
				}
			}
			// Segment and its Name field have doc comments in the tagman module.
			properties, _ := schemas["Segment"]["properties"].(map[string]any)
			name, _ := properties["Name"].(map[string]any)
			if name["type"] != "string" {
				t.Fatalf("missing Segment.Name schema: %v", name)
			}
			if desc, found := name["description"]; found {
				t.Errorf("Segment.Name unexpectedly has a description: %q", desc)
			}
		})
	}
}

// TestStub checks that the stub of netman_gen.go declares what the real
// file declares besides the functions of each route (functions, methods,
// types, constants and variables), with the same signatures and types: the code of an application may use any of them, and tagman
// and newman load it with the stub.
func TestStub(t *testing.T) {
	slow(t)
	dir := filepath.Join("..", "examples", "basic") // it has //netman:openapi
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}})
	if err != nil || !res.OK() {
		t.Fatalf("%v %v", err, res)
	}
	real := file(t, res, analysis.Filename).Source
	perRoute := regexp.MustCompile(`^netman(Call|Params)?[A-Z][A-Za-z0-9_]*Controller`)
	decls := func(src []byte) map[string]string {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "netman_gen.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		text := func(n ast.Node) string {
			var b bytes.Buffer
			_ = printer.Fprint(&b, fset, n)
			return b.String()
		}
		out := make(map[string]string)
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				name := d.Name.Name
				if name == "init" && d.Recv == nil {
					continue // it declares no identifier, and no code can name it
				}
				if d.Recv != nil && len(d.Recv.List) == 1 {
					name = text(d.Recv.List[0].Type) + "." + name
				}
				out[name] = text(d.Type)
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						out[spec.Name.Name] = "type " + text(spec.Type)
					case *ast.ValueSpec:
						for i, n := range spec.Names {
							typ := ""
							switch {
							case spec.Type != nil:
								typ = text(spec.Type)
							case i < len(spec.Values):
								// The type of the value: a literal says its kind.
								if lit, ok := spec.Values[i].(*ast.BasicLit); ok {
									typ = lit.Kind.String()
								} else {
									typ = text(spec.Values[i])
								}
							}
							out[n.Name] = d.Tok.String() + " " + typ
						}
					}
				}
			}
		}
		return out
	}
	stub := decls(codegen.Stub("main"))
	fixed := 0
	for name, sig := range decls(real) {
		if perRoute.MatchString(name) {
			continue
		}
		fixed++
		if stub[name] != sig {
			t.Errorf("netman_gen.go declares %s as %q; the stub has %q", name, sig, stub[name])
		}
	}
	if fixed != len(stub) {
		t.Errorf("the stub declares %d identifiers and netman_gen.go %d that are not of a route", len(stub), fixed)
	}
}

// TestUnanalyzed checks that a package of the module with routes that the
// patterns leave out is a warning that names it, and that the run goes on
// without its routes: the application may use only its types. netman finds
// it because an analyzed package imports it, as the newman_gen.go of a run
// with ./... does, or because it is below Dir, where nothing imports it
// before the first run.
func TestUnanalyzed(t *testing.T) {
	slow(t)
	basic, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	// fresh is examples/basic without the files that import users.
	fresh := make(map[string][]byte)
	for _, name := range []string{"newman_gen.go", "netman_gen.go", "netman_gen_test.go"} {
		fresh[filepath.Join(basic, name)] = []byte("package main\n")
	}
	admin := fixture("noroutes")
	const typesOnly = `package main

import (
	"context"

	"github.com/gucodero/netman/examples/basic/users"
)

type AdminController struct{}

//netman:get /admin/first
func (c *AdminController) First(ctx context.Context, in struct{}) (users.UserOut, error) {
	return users.UserOut{}, nil
}
`
	for _, c := range []struct {
		name, dir string
		patterns  []string
		overlay   map[string][]byte
		analyzed  string // the patterns, as the message says them
		route     string // a route of the analyzed packages
	}{
		{"no patterns", basic, nil, nil, ".", ""},
		{"the package of main", basic, []string{"."}, nil, ".", ""},
		{"not imported yet", basic, nil, fresh, ".", ""},
		// With ./... nothing was forgotten: users is of another application,
		// outside the directory of this one.
		{"imported for its types", admin, []string{"./..."}, map[string][]byte{filepath.Join(admin, "admin.go"): []byte(typesOnly)}, "./...", "GET /admin/first"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			res, err := Run(context.Background(), Config{Dir: c.dir, Patterns: c.patterns, Overlay: c.overlay})
			if err != nil {
				t.Fatal(err)
			}
			if !res.OK() || len(res.Files) == 0 {
				t.Fatalf("want the files and no errors, got %d files and:\n%s", len(res.Files), res.Diagnostics.Format(c.dir))
			}
			var got Diagnostics
			for _, d := range res.Diagnostics {
				if d.Code == "NT008" {
					got = append(got, d)
				}
			}
			const pkg = "github.com/gucodero/netman/examples/basic/users"
			want := Diagnostic{
				File: filepath.Join(basic, "users", "users.go"), Severity: "warning", Code: "NT008",
				Message: "package " + pkg + " has //netman directives, but it is not among the packages that netman analyzes (" + c.analyzed + "): its routes are not served",
				Details: []string{"to serve them, name its package too: netman ./... takes those below the current directory, and without packages netman analyzes only the one of the current directory"},
			}
			if len(got) != 1 {
				t.Fatalf("want one NT008, got:\n%s", res.Diagnostics.Format(c.dir))
			}
			d := got[0]
			if d.Line == 0 || d.File != want.File || d.Severity != want.Severity || d.Message != want.Message || !slices.Equal(d.Details, want.Details) {
				t.Errorf("got:\n%s\nwant:\n%s", d, want)
			}
			src := string(file(t, res, analysis.Filename).Source)
			if !strings.Contains(src, "func serve() int") || strings.Contains(src, "UsersController") || !strings.Contains(src, c.route) {
				t.Errorf("want a netman_gen.go with %q and without the routes of users, got:\n%s", c.route, src)
			}
		})
	}
}

// TestHalfWrittenTest checks that a test with a syntax error still gives
// the names it declares: without them the generated files would take one
// for an import, and verify, which compiles them with that test, would
// report generated code that does not compile.
func TestHalfWrittenTest(t *testing.T) {
	const half = "\nfunc TestHalf(t *testing.T) {\n\tx := \n}\n"
	dir := t.TempDir()
	names, diags := testNames(dir, "main", map[string][]byte{
		filepath.Join(dir, "half_test.go"):     []byte("package main\n\nfunc url() {}\n\nvar json = 1\n\ntype slog struct{}\n" + half),
		filepath.Join(dir, "external_test.go"): []byte("package main_test\n\nfunc strconv() {}\n" + half),
		filepath.Join(dir, "empty_test.go"):    nil,
	})
	if want := []string{"url", "json", "slog", "TestHalf"}; !slices.Equal(names, want) || len(diags) != 0 {
		t.Errorf("testNames = %v, %v; want %v", names, diags, want)
	}

	slow(t)
	dir = fixture("testnames")
	test := filepath.Join(dir, "main_test.go")
	src, err := os.ReadFile(test)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{test: append(src, half...)}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() || len(res.Files) == 0 {
		t.Errorf("want the files and no errors, got %d files and:\n%s", len(res.Files), res.Diagnostics.Format(dir))
	}
}

// TestTestNames runs a fixture whose test declares helpers named url, json,
// strconv and the like: the generated files import those packages with
// another name.
func TestTestNames(t *testing.T) { runFixture(t, "testnames") }

// TestReservedInTests checks that a test of the output package cannot
// declare what netman_gen_test.go declares: it is NT005 at the identifier,
// not an error of the generated code. The external test package is another
// package.
func TestReservedInTests(t *testing.T) {
	slow(t)
	dir := fixture("testnames")
	helpers := filepath.Join(dir, "helpers_test.go")
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		helpers:                                []byte("package main\n\nfunc newNetmanClient() {}\n\nfunc netmanDo() {}\n\nvar netmanBody int\n"),
		filepath.Join(dir, "external_test.go"): []byte("package main_test\n\nfunc netmanDo() {}\n"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := `helpers_test.go:3:6: netman: newNetmanClient is reserved for code generated by netman; rename it (NT005)
helpers_test.go:5:6: netman: netmanDo is reserved for code generated by netman; rename it (NT005)
helpers_test.go:7:5: netman: netmanBody is reserved for code generated by netman; rename it (NT005)`
	if got := res.Diagnostics.Format(dir); got != want || len(res.Files) != 0 {
		t.Errorf("%d files and:\n%s\nwant:\n%s", len(res.Files), got, want)
	}
}

// TestBranches runs a fixture with the generated code that the others do
// not have: a Body validated alone in PATCH and PUT, statuses without a
// name, uint and float64 parameters, text parameters without a MarshalText
// of the value, and two controllers and two types with the same name in
// two packages with the same name.
func TestBranches(t *testing.T) { runFixture(t, "branches") }

// TestStageCuts checks that an error of tagman stops the run before newman,
// and one of newman before netman: each fixture also has the errors of the
// later generators, which are not reported.
func TestStageCuts(t *testing.T) {
	slow(t)
	for name, tool := range map[string]string{"tagmanerr": "TM", "newmanerr": "NM"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := fixture(name)
			res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}})
			if err != nil {
				t.Fatal(err)
			}
			if res.OK() || len(res.Files) != 0 || res.Program != nil {
				t.Errorf("want only diagnostics, got %d files, program %v and:\n%s", len(res.Files), res.Program != nil, res.Diagnostics.Format(dir))
			}
			errs := 0
			for _, d := range res.Diagnostics {
				if !strings.HasPrefix(d.Code, tool) {
					t.Errorf("a later generator ran: %s", d.format(dir))
				}
				if d.IsError() {
					errs++
				}
				// The diagnostic is the one of the generator, whole, and
				// netman documents TM901 and NM901 where they document
				// their codes.
				doc := tagmanInternalDoc
				if tool == "NM" {
					doc = strings.TrimSuffix(newmanInternalDoc, strings.ToLower(newmanInternal)) + strings.ToLower(d.Code)
				}
				if d.Doc != doc || d.File == "" || d.Line == 0 || d.Column == 0 || d.Message == "" || d.Severity == "" {
					t.Errorf("%+v\nwant every field, and the doc %s", d, doc)
				}
				if d.Code == "NM401" && len(d.Details) == 0 {
					t.Errorf("the details of NM401 were lost: %+v", d)
				}
			}
			if errs != 1 {
				t.Errorf("want one error of %s, got:\n%s", tool, res.Diagnostics.Format(dir))
			}
		})
	}
}

// brokenFiles returns the generated .go files of examples/basic, each with
// a declaration that does not compile at its end.
func brokenFiles(t *testing.T, dir string) []File {
	t.Helper()
	var files []File
	for _, rel := range []string{"users/tagman_gen.go", "newman_gen.go", "users/newman_structs_gen.go", "netman_gen.go", "netman_gen_test.go"} {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, File{Path: path, Source: append(src, "\nvar _ = bugOfTheGenerator\n"...)})
	}
	return files
}

// verified formats what verify reports without the positions, which change
// with the examples.
func verified(dir string, ds Diagnostics) string {
	var b strings.Builder
	for _, d := range ds {
		rel, _ := filepath.Rel(dir, d.File)
		b.WriteString(filepath.ToSlash(rel) + ": " + d.Code + ": " + d.Message + "\n")
		for _, line := range d.Details {
			b.WriteString("\t" + line + "\n")
		}
		b.WriteString("\t" + d.Doc + "\n")
	}
	return b.String()
}

// TestVerify checks what verify does with code that does not compile: an
// error in a generated file is a bug of its generator, with its code and
// its documentation, reported once though the package and its test variant
// both have it; and the errors in a test of the user, which may be half
// written, do not count.
func TestVerify(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	cfg := Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		filepath.Join(dir, "main_test.go"): []byte("package main\n\nvar _ = halfWritten\n"),
	}}
	got, err := verify(context.Background(), cfg, "-tags=", brokenFiles(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	const want = `netman_gen.go: NT901: netman generated code that does not compile: undefined: bugOfTheGenerator
	please report it at https://github.com/gucodero/netman/issues
	https://github.com/gucodero/netman/blob/main/README.md#diagnósticos
netman_gen_test.go: NT901: netman generated code that does not compile: undefined: bugOfTheGenerator
	please report it at https://github.com/gucodero/netman/issues
	https://github.com/gucodero/netman/blob/main/README.md#diagnósticos
newman_gen.go: NM901: newman generated code that does not compile: undefined: bugOfTheGenerator
	https://github.com/gucodero/newman/blob/main/doc/diagnostics.md#nm901
users/newman_structs_gen.go: NM901: newman generated code that does not compile: undefined: bugOfTheGenerator
	https://github.com/gucodero/newman/blob/main/doc/diagnostics.md#nm901
users/tagman_gen.go: TM901: tagman generated code that does not compile: undefined: bugOfTheGenerator
	https://github.com/gucodero/tagman/blob/main/README.md#diagnósticos
`
	if got := verified(dir, sorted(got)); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if !got.HasErrors() {
		t.Error("the diagnostics of verify are not errors")
	}
}

// TestVerifyUserCode checks that an error outside the generated files and
// the tests is the user's: NT001, as the compiler says it.
func TestVerifyUserCode(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	main := filepath.Join(dir, "main.go")
	src, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{main: append(src, "\nvar _ = notGenerated\n"...)}}
	got, err := verify(context.Background(), cfg, "-tags=", nil)
	if err != nil {
		t.Fatal(err)
	}
	const want = "main.go: NT001: undefined: notGenerated\n\thttps://github.com/gucodero/netman/blob/main/README.md#diagnósticos\n"
	if got := verified(dir, got); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// TestVerifyStale checks that verify compiles without a file that is no
// longer generated: without the tagman_gen.go of users, the netman_gen.go
// on disk calls a Validate that does not exist.
func TestVerifyStale(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	cfg := Config{Dir: dir, Patterns: []string{"./..."}}
	got, err := verify(context.Background(), cfg, "-tags=", []File{{Path: filepath.Join(dir, "users", "tagman_gen.go")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("verify compiled with the stale tagman_gen.go")
	}
	for _, d := range got {
		if d.Code != "NT901" || filepath.Base(d.File) != "netman_gen.go" || !strings.Contains(d.Message, "Validate") {
			t.Errorf("want only calls of Validate in netman_gen.go, got %s", d.format(dir))
		}
	}
}

func TestPackageClause(t *testing.T) {
	for src, want := range map[string]string{
		tagman.Header + "\n\npackage users\n\nfunc f() {}\n":             "package users\n",
		"//go:build linux\n\n\tpackage main // the command\nvar x int\n": "package main // the command\n",
		"// nothing here\n": "",
	} {
		if got := string(packageClause([]byte(src))); got != want {
			t.Errorf("packageClause(%q) = %q, want %q", src, got, want)
		}
	}
}

// TestVerifyCut checks that an error that only the compiler finds, with the
// generated code in place, stops the run without files: here, a test of the
// user declares a method of netmanClient that netman generates.
func TestVerifyCut(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	cfg := Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		filepath.Join(dir, "extra_test.go"): []byte("package main\n\nfunc (c *netmanClient) UsersControllerGet() {}\n"),
	}}
	res, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK() || len(res.Files) != 0 || res.Program != nil {
		t.Fatalf("want only diagnostics, got %d files and:\n%s", len(res.Files), res.Diagnostics.Format(dir))
	}
	var errs Diagnostics
	for _, d := range res.Diagnostics {
		if d.IsError() {
			errs = append(errs, d)
		}
	}
	if len(errs) != 1 || errs[0].Code != "NT901" || filepath.Base(errs[0].File) != "netman_gen_test.go" ||
		!strings.Contains(errs[0].Message, "method netmanClient.UsersControllerGet already declared") {
		t.Errorf("got:\n%s", res.Diagnostics.Format(dir))
	}
	cfg.NoVerify = true
	if res, err := Run(context.Background(), cfg); err != nil || !res.OK() {
		t.Errorf("with NoVerify the run must not compile the result: %v", err)
	}
}

// TestGeneratorBug checks what Run does when a generator of netman fails,
// which is a bug in it: the error is not one of the environment, but NT901
// at the file that it was writing, with what the generator knows of the
// failure, and nothing is generated. It replaces the generators, so it does
// not run in parallel with other tests.
func TestGeneratorBug(t *testing.T) {
	slow(t)
	dir := fixture("health")
	real := generate
	defer func() { generate = real }()
	unformatted := &codegen.Error{File: "x.go", Line: 12, Column: 3, Message: "netman generated code that cannot be formatted: expected operand",
		Details: []string{"  11\tfunc f() {", "> 12\t\tx :=", "  13\t}"}}
	for _, c := range []struct {
		name    string
		replace func()
		want    string
	}{
		{"openapi.json", func() {
			generate.openapi = func(*analysis.Program, *tagman.Program) ([]byte, diag.List, error) {
				return nil, nil, errors.New("json: unsupported value")
			}
		}, "openapi.json: netman: netman could not generate openapi.json: json: unsupported value (NT901)\n\t" + reportIt},
		{"netman_gen.go", func() {
			generate.code = func(*analysis.Program, []byte, []string) ([]byte, error) { return nil, unformatted }
		}, "netman_gen.go:12:3: netman: netman generated code that cannot be formatted: expected operand (NT901)\n\t  11\tfunc f() {\n\t> 12\t\tx :=\n\t  13\t}\n\t" + reportIt},
		{"netman_gen_test.go", func() {
			generate.client = func(*analysis.Program, []string) ([]byte, error) {
				return nil, &codegen.Error{File: "x.go", Message: "netman could not generate the code: the field Level has the kind 6"}
			}
		}, "netman_gen_test.go: netman: netman could not generate the code: the field Level has the kind 6 (NT901)\n\t" + reportIt},
	} {
		generate = real
		c.replace()
		res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, NoVerify: true})
		if err != nil {
			t.Errorf("%s: a bug in a generator is the error %v, not a diagnostic", c.name, err)
			continue
		}
		var errs Diagnostics
		for _, d := range res.Diagnostics {
			if d.IsError() {
				errs = append(errs, d)
			}
		}
		if got := errs.Format(dir); res.OK() || len(res.Files) != 0 || res.Program != nil || got != c.want {
			t.Errorf("%s: %d files and the errors:\n%s\nwant none and:\n%s", c.name, len(res.Files), got, c.want)
		}
		if len(errs) == 1 && (errs[0].Doc == "" || len(unformatted.Details) != 3) {
			t.Errorf("%s: no doc, or the details of the error of codegen were changed: %+v, %q", c.name, errs[0], unformatted.Details)
		}
	}
}

// TestStaleElsewhere checks that a netman_gen.go of another package, left
// from when its package had NewmanScope, is a file to remove.
func TestStaleElsewhere(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	stale := filepath.Join(dir, "users", "netman_gen.go")
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		stale: []byte("// Code generated by netman. DO NOT EDIT.\n\npackage users\n\nfunc serve() int { return 0 }\n"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatal(res.Diagnostics.Format(dir))
	}
	if last := res.Files[len(res.Files)-1]; len(res.Files) != 8 || last.Path != stale || last.Source != nil {
		t.Errorf("want the seven files and %s to remove, got %d files, the last %s (to remove: %v)", stale, len(res.Files), last.Path, last.Source == nil)
	}
}

// TestOutputPackage checks that netman generates in the package main that
// calls netman.Run, wherever it runs: here from the root of cmdapp, whose
// main is in cmd/app next to another command, cmd/tool, which gets
// nothing. The files of netman of a package that was the output package
// before, with the newman_gen.go that newman left there, and a
// netman_scope_gen.go of another package, are removed. A second run, with
// what the first one wrote on disk, changes nothing.
func TestOutputPackage(t *testing.T) {
	slow(t)
	dir := fixture("cmdapp")
	app, tool, items := filepath.Join(dir, "cmd", "app"), filepath.Join(dir, "cmd", "tool"), filepath.Join(dir, "items")
	stale := []string{filepath.Join(tool, analysis.Filename), filepath.Join(tool, codegen.ScopeFilename), filepath.Join(items, codegen.ScopeFilename), filepath.Join(tool, newman.DefaultFilename)}
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		stale[0]: []byte(analysis.Header + "\n\npackage main\n\nfunc serve() int { return 0 }\n"),
		stale[1]: codegen.Scope("main"),
		stale[2]: codegen.Scope("items"),
		stale[3]: []byte(newman.Header + "\n\npackage main\n"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() || len(res.Diagnostics) != 0 {
		t.Fatalf("want no diagnostics, got:\n%s", res.Diagnostics.Format(dir))
	}
	for _, name := range []string{newman.DefaultFilename, analysis.Filename, openapi.Filename, codegen.TestFilename, codegen.ScopeFilename} {
		if f := file(t, res, name); f.Path != filepath.Join(app, name) || f.Source == nil {
			t.Errorf("%s is %s, want it in cmd/app", name, f.Path)
		}
	}
	if src := file(t, res, codegen.ScopeFilename).Source; !bytes.Equal(src, codegen.Scope("main")) {
		t.Errorf("netman_scope_gen.go is not the one of codegen.Scope:\n%s", src)
	}
	var removed []string
	for _, f := range res.Files {
		if f.Source == nil {
			removed = append(removed, f.Path)
		}
	}
	slices.Sort(removed)
	slices.Sort(stale)
	if !slices.Equal(removed, stale) {
		t.Errorf("the files to remove are %v, want %v", removed, stale)
	}

	again, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: res.Overlay()})
	if err != nil {
		t.Fatal(err)
	}
	if !again.OK() || len(again.Diagnostics) != 0 {
		t.Fatalf("the second run: %s", again.Diagnostics.Format(dir))
	}
	var want []File
	for _, f := range res.Files {
		if f.Source != nil {
			want = append(want, f)
		}
	}
	if !reflect.DeepEqual(again.Files, want) {
		t.Errorf("the second run generates other files:\n%v\nwant:\n%v", again.Files, want)
	}
}

// TestStaleNewman checks which newman_gen.go of newman outside the output
// package netman removes. It removes the one of a package main without func
// main, what is left of the output package after main moves (cmd/old, as
// after a run that removed only the files of netman), which go build
// rejects; newman does not remove it. It also removes the one of a package
// that was the output package, with a netman_gen.go of netman, with or
// without func main (TestOutputPackage, cmd/tool). The one of a package
// main with func main that never had a netman_gen.go of netman (cmd/tool),
// which may run newman with -out, and the one of a library stay.
//
// So does the one of a package that declares NewmanApplication, a program
// of newman, even if it was the output package. Among the patterns newman
// would generate there and report NewmanScope elsewhere (NM301), so the
// package is one that the application imports and the patterns leave out
// (worker, with a netman_gen.go of netman).
func TestStaleNewman(t *testing.T) {
	slow(t)
	dir := fixture("cmdapp")
	old := filepath.Join(dir, "cmd", "old", newman.DefaultFilename)
	keep := []string{filepath.Join(dir, "cmd", "tool", newman.DefaultFilename), filepath.Join(dir, "items", newman.DefaultFilename)}
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		// It refers to the settings of the application, which moved with
		// main: netman removes it without compiling it.
		old:     []byte(newman.Header + "\n\npackage main\n\nfunc newmanStart() error { return nil }\n\nvar _ = NewSettingsSingleton\n"),
		keep[0]: []byte(newman.Header + "\n\npackage main\n\nfunc newmanStart() error { return nil }\n"),
		keep[1]: []byte(newman.Header + "\n\npackage items\n"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() || len(res.Diagnostics) != 0 {
		t.Fatalf("want no diagnostics, got:\n%s", res.Diagnostics.Format(dir))
	}
	removed := func(res *Result, keep ...string) []string {
		t.Helper()
		var removed []string
		for _, f := range res.Files {
			if f.Source == nil {
				removed = append(removed, f.Path)
			}
			if slices.Contains(keep, f.Path) {
				t.Errorf("%s is among the files, with %d bytes", f.Path, len(f.Source))
			}
		}
		slices.Sort(removed)
		return removed
	}
	if got := removed(res, keep...); !slices.Equal(got, []string{old}) {
		t.Errorf("the files to remove are %v, want %v", got, []string{old})
	}

	app, worker := filepath.Join(dir, "cmd", "app"), filepath.Join(dir, "worker")
	main, err := os.ReadFile(filepath.Join(app, "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	workerNetman, workerNewman := filepath.Join(worker, analysis.Filename), filepath.Join(worker, newman.DefaultFilename)
	res, err = Run(context.Background(), Config{Dir: dir, Patterns: []string{"./cmd/app", "./items"}, Overlay: map[string][]byte{
		filepath.Join(app, "main.go"):   bytes.Replace(main, []byte("\n\n\t_ "), []byte("\n\n\t_ \"github.com/gucodero/netman/gen/testdata/cmdapp/worker\"\n\t_ "), 1),
		filepath.Join(worker, "app.go"): []byte("// Package worker is a program of newman.\npackage worker\n\nfunc NewmanApplication() error { return nil }\n"),
		workerNetman:                    []byte(analysis.Header + "\n\npackage worker\n\nfunc serve() int { return 0 }\n"),
		workerNewman:                    []byte(newman.Header + "\n\npackage worker\n"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() || len(res.Diagnostics) != 0 {
		t.Fatalf("with worker, want no diagnostics, got:\n%s", res.Diagnostics.Format(dir))
	}
	if got := removed(res, workerNewman); !slices.Equal(got, []string{workerNetman}) {
		t.Errorf("with worker, the files to remove are %v, want %v", got, []string{workerNetman})
	}
}

// TestAppScopeOnDisk checks that a netman_scope_gen.go next to the
// NewmanScope of the application, as after netman wrote it and the
// application declared NewmanScope again, is not a redeclaration: netman
// warns of the one of the application and keeps it. It does not remove its
// own file: go generate runs netman from main.go and then reads the files
// of the package after it, and stops on one that is gone. It writes the
// file without NewmanScope, the same with or without it on disk, and
// removes nothing.
func TestAppScopeOnDisk(t *testing.T) {
	slow(t)
	dir := fixture("appscope")
	own := filepath.Join(dir, codegen.ScopeFilename)
	var first []File
	for _, overlay := range []map[string][]byte{{own: codegen.Scope("main")}, nil} {
		res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: overlay})
		if err != nil {
			t.Fatal(err)
		}
		if !res.OK() || len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != string(diag.AppScope) {
			t.Fatalf("want NT010 alone, got:\n%s", res.Diagnostics.Format(dir))
		}
		for _, f := range res.Files {
			if f.Source == nil {
				t.Errorf("with %d files in the overlay, %s is to remove", len(overlay), f.Path)
			}
		}
		if f := file(t, res, codegen.ScopeFilename); f.Path != own || !bytes.Equal(f.Source, codegen.AppScope("main")) {
			t.Errorf("with %d files in the overlay, %s is:\n%s\nwant:\n%s", len(overlay), f.Path, f.Source, codegen.AppScope("main"))
		}
		if scope := res.Program.Newman.Scope; scope == nil || filepath.Base(scope.Position.File) != "main.go" {
			t.Errorf("newman found NewmanScope at %+v, want main.go", scope)
		}
		if first == nil {
			first = res.Files
		} else if !reflect.DeepEqual(res.Files, first) {
			t.Errorf("without netman_scope_gen.go on disk, the files are:\n%v\nwant:\n%v", res.Files, first)
		}
	}
}

// TestHalfWrittenMain checks that a package main that does not parse is
// not NT012: the call of netman.Run may be in what the parser could not
// read, and tagman reports the syntax error. With the call readable, it is
// the output package. So is a file without its package clause, empty or
// half written, whose package the go command does not name. From the root
// of cmdapp, with a library there that declares serve, the library is not
// the application: it gets no stub, and no NT005.
func TestHalfWrittenMain(t *testing.T) {
	slow(t)
	health, cmdapp := fixture("health"), fixture("cmdapp")
	read := func(p string) string {
		t.Helper()
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(src)
	}
	main, appMain := filepath.Join(health, "main.go"), filepath.Join(cmdapp, "cmd", "app", "main.go")
	src, appSrc := read(main), read(appMain)
	lib := map[string][]byte{filepath.Join(cmdapp, "lib.go"): []byte("package cmdapp\n\nfunc serve() {}\n")}
	for _, c := range []struct {
		name, dir, file, half string
		overlay               map[string][]byte
	}{
		{name: "with the call", dir: health, file: main, half: src + "\nfunc helper() { x := }\n"},
		{name: "without the call", dir: health, file: main, half: strings.Replace(src, "netman.Run()", "netman.", 1)},
		{name: "empty", dir: health, file: main},
		{name: "half a package clause", dir: health, file: main, half: "packa"},
		{name: "from the root, empty", dir: cmdapp, file: appMain},
		{name: "from the root, half a package clause", dir: cmdapp, file: appMain, half: "packa"},
		{name: "from the root, with a library there", dir: cmdapp, file: appMain, half: strings.Replace(appSrc, "netman.Run()", "netman.", 1), overlay: lib},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			overlay := map[string][]byte{c.file: []byte(c.half)}
			maps.Copy(overlay, c.overlay)
			res, err := Run(context.Background(), Config{Dir: c.dir, Patterns: []string{"./..."}, Overlay: overlay})
			if err != nil {
				t.Fatal(err)
			}
			if res.OK() || len(res.Diagnostics) == 0 {
				t.Fatalf("want the syntax error, got:\n%s", res.Diagnostics.Format(c.dir))
			}
			// The errors of tagman, in the file; with the package clause,
			// also the one of the package, which has no position. Of a
			// file without its package clause tagman may give the path
			// relative to Dir.
			in := false
			for _, d := range res.Diagnostics {
				here := filepath.Base(d.File) == filepath.Base(c.file)
				in = in || here
				if !strings.HasPrefix(d.Code, "TM") || !here && d.File != "" {
					in = false
					break
				}
			}
			if !in {
				t.Errorf("want only the errors of tagman in %s, got:\n%s", c.file, res.Diagnostics.Format(c.dir))
			}
		})
	}
	// With main as it is, the library is not the application either.
	res, err := Run(context.Background(), Config{Dir: cmdapp, Patterns: []string{"./..."}, Overlay: lib})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() || len(res.Diagnostics) != 0 {
		t.Fatalf("with a library in the root: want no diagnostics, got:\n%s", res.Diagnostics.Format(cmdapp))
	}
}

// TestSpecOwner checks when netman takes an openapi.json as its own, to
// replace it or to remove it: with its mark, or without it when it is a
// document as netman v0.3.0 and earlier wrote it (openapi.IsLegacy), with
// or without the netman_gen.go of then next to it. Any other is a file of
// the application, also next to a netman_gen.go that netman generated:
// netman reports it instead of writing over it, and leaves it where a
// stale netman_gen.go is removed. The fixture foreignspec has the file of
// the application on disk.
func TestSpecOwner(t *testing.T) {
	slow(t)
	dir := fixture("health")
	// The openapi.json of examples/basic at the tag v0.3.0.
	legacy, err := os.ReadFile(filepath.Join("..", "internal", "openapi", "testdata", "legacy", "v0.3.0.json"))
	if err != nil {
		t.Fatal(err)
	}
	const (
		byHand    = "{\n  \"openapi\": \"3.1.0\",\n  \"paths\": {}\n}\n"
		marked    = "{\n  \"x-generator\": \"netman\"\n}\n"
		generated = "// Code generated by netman. DO NOT EDIT.\n\npackage main\n\nfunc serve() int { return 0 }\n"
	)
	spec, code := filepath.Join(dir, "openapi.json"), filepath.Join(dir, "netman_gen.go")
	old := filepath.Join(dir, "health")
	oldSpec, oldCode := filepath.Join(old, "openapi.json"), filepath.Join(old, "netman_gen.go")
	staleCode := []byte(strings.Replace(generated, "package main", "package health", 1))
	for _, c := range []struct {
		name    string
		overlay map[string][]byte
		foreign bool
		removed []string
	}{
		{name: "no file"},
		{name: "with the mark", overlay: map[string][]byte{spec: []byte(marked)}},
		{name: "of v0.3.0, next to its netman_gen.go", overlay: map[string][]byte{spec: legacy, code: []byte(generated)}},
		// A checkout that has openapi.json and not the Go files.
		{name: "of v0.3.0, without its netman_gen.go", overlay: map[string][]byte{spec: legacy}},
		{name: "of the application", overlay: map[string][]byte{spec: []byte(byHand)}, foreign: true},
		{name: "of the application, next to a generated netman_gen.go", overlay: map[string][]byte{spec: []byte(byHand), code: []byte(generated)}, foreign: true},
		{name: "empty", overlay: map[string][]byte{spec: {}}, foreign: true},
		{name: "empty, next to a generated netman_gen.go", overlay: map[string][]byte{spec: {}, code: []byte(generated)}, foreign: true},
		{name: "next to a netman_gen.go of the application", overlay: map[string][]byte{spec: []byte(byHand), code: []byte("package main\n\nfunc serve() int { return 0 }\n")}, foreign: true},
		// In another package netman removes only what it generated there,
		// with the netman_gen.go that is stale: an openapi.json alone is
		// not looked for, even with the mark.
		{name: "stale, of v0.3.0", overlay: map[string][]byte{oldCode: staleCode, oldSpec: legacy}, removed: []string{oldCode, oldSpec}},
		{name: "stale, with the mark", overlay: map[string][]byte{oldCode: staleCode, oldSpec: []byte(marked)}, removed: []string{oldCode, oldSpec}},
		{name: "of the application, next to a stale netman_gen.go", overlay: map[string][]byte{oldCode: staleCode, oldSpec: []byte(byHand)}, removed: []string{oldCode}},
		{name: "in another package, alone", overlay: map[string][]byte{oldSpec: []byte(marked)}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: c.overlay})
			if err != nil {
				t.Fatal(err)
			}
			got := res.Diagnostics.Format(dir)
			if c.foreign {
				if res.OK() || len(res.Files) != 0 || !strings.HasPrefix(got, "openapi.json: netman: openapi.json was not generated by netman") || !strings.Contains(got, "(NT009)") {
					t.Errorf("want NT009 at openapi.json and no files, got %d files and:\n%s", len(res.Files), got)
				}
				return
			}
			if !res.OK() {
				t.Fatal(got)
			}
			if f := file(t, res, "openapi.json"); f.Path != spec || !openapi.IsGenerated(f.Source) {
				t.Errorf("the openapi.json of the run is %s, with the mark: %v", f.Path, openapi.IsGenerated(f.Source))
			}
			var removed []string
			for _, f := range res.Files {
				if f.Source == nil {
					removed = append(removed, f.Path)
				}
			}
			if !slices.Equal(removed, c.removed) {
				t.Errorf("the files to remove are %v, want %v", removed, c.removed)
			}
		})
	}
}

// TestApply checks that Apply does what Write does, and says what it did
// with each file: a caller needs no Check before, nor to look at the disk
// after, to report it.
func TestApply(t *testing.T) {
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	for name, src := range map[string]string{"same.go": "package a\n", "other.go": "package old\n", "stale.go": "package a\n"} {
		if err := os.WriteFile(path(name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.Stat(path("same.go"))
	if err != nil {
		t.Fatal(err)
	}
	res := &Result{Files: []File{
		{Path: path("new.go"), Source: []byte("package a\n")},
		{Path: path("same.go"), Source: []byte("package a\n")},
		{Path: path("other.go"), Source: []byte("package a\n")},
		{Path: path("stale.go")},
		{Path: path("gone.go")},
	}}
	got, err := res.Apply()
	if err != nil {
		t.Fatal(err)
	}
	want := []FileStatus{{path("new.go"), Written}, {path("same.go"), UpToDate}, {path("other.go"), Written}, {path("stale.go"), Removed}}
	if !slices.Equal(got, want) {
		t.Errorf("Apply = %v, want %v", got, want)
	}
	for _, name := range []string{"new.go", "same.go", "other.go"} {
		if src, err := os.ReadFile(path(name)); err != nil || string(src) != "package a\n" {
			t.Errorf("%s has %q, %v", name, src, err)
		}
	}
	if after, err := os.Stat(path("same.go")); err != nil || !after.ModTime().Equal(before.ModTime()) || after.Mode() != before.Mode() {
		t.Errorf("same.go, which had its content, was written again: %v", err)
	}
	if info, err := os.Stat(path("new.go")); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("new.go: %v, %v", info, err)
	}
	if _, err := os.Stat(path("stale.go")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale.go was not removed: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Errorf("the directory has %d entries, want the three files", len(entries))
	}

	// A second time everything is in place, and Write is Apply without the
	// list.
	got, err = res.Apply()
	want = []FileStatus{{path("new.go"), UpToDate}, {path("same.go"), UpToDate}, {path("other.go"), UpToDate}}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("a second Apply = %v, %v, want %v", got, err, want)
	}
	if err := res.Write(); err != nil {
		t.Error(err)
	}

	// With errors nothing is written, and a failure comes with what was
	// done before it.
	failed := &Result{Files: []File{{Path: path("never.go"), Source: []byte("package a\n")}}, Diagnostics: Diagnostics{{Severity: "error"}}}
	if got, err := failed.Apply(); got != nil || !errors.Is(err, errNotGenerated) || failed.Write() == nil {
		t.Errorf("Apply with errors = %v, %v", got, err)
	}
	if _, err := os.Stat(path("never.go")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("never.go was written with errors: %v", err)
	}
	partial := &Result{Files: []File{{Path: path("first.go"), Source: []byte("package a\n")}, {Path: filepath.Join(dir, "missing", "second.go"), Source: []byte("package a\n")}}}
	if got, err := partial.Apply(); err == nil || !slices.Equal(got, []FileStatus{{path("first.go"), Written}}) {
		t.Errorf("Apply that fails in its second file = %v, %v", got, err)
	}
}

// TestDescribe checks that the Program of examples/basic, which uses every
// feature that -inspect describes, has a value in each field of the types
// of describe.go, somewhere. describe copies the analysis field by field: a
// field that is added to Route, Param, API or Server and not copied there
// would be empty in every application, and nothing else tells.
func TestDescribe(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, NoVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatal(res.Diagnostics.Format(dir))
	}
	own := reflect.TypeFor[Program]().PkgPath()
	set := make(map[string]bool) // by Type.Field; false when no value has it
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Struct:
			if v.Type().PkgPath() != own {
				return // the programs of newman and tagman are theirs
			}
			for i := range v.NumField() {
				name := v.Type().Name() + "." + v.Type().Field(i).Name
				set[name] = set[name] || !v.Field(i).IsZero()
				walk(v.Field(i))
			}
		}
	}
	walk(reflect.ValueOf(res.Program))
	for _, field := range []string{"Program.Package", "Route.Method", "Param.Field", "API.Title", "Server.File"} {
		if _, seen := set[field]; !seen {
			t.Errorf("the Program of examples/basic has no %s", field)
		}
	}
	for name, ok := range set {
		if !ok {
			t.Errorf("no %s of examples/basic has a value: describe (gen/describe.go) does not fill it, or the example lost what it describes", name)
		}
	}
}

// TestGeneratorContract checks what netman knows of tagman and newman
// against the versions of go.mod. Their gen packages export the names of
// their files and their first line, which choose the files to empty and
// whose bug an error is: what netman adds is that those are all of their Go
// files, so one more kind of file fails here. The codes for generated code
// that does not compile are copies of what they keep internal. A release of
// either that changes one of these fails here, not in an application.
func TestGeneratorContract(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatal(res.Diagnostics.Format(dir))
	}
	names := map[string]map[string]bool{
		tagman.Header:   {tagman.Filename: true},
		newman.Header:   newmanNames,
		analysis.Header: {analysis.Filename: true, codegen.TestFilename: true, codegen.ScopeFilename: true},
	}
	seen := make(map[string]bool)
	for _, f := range res.Files {
		base := filepath.Base(f.Path)
		if filepath.Ext(base) != ".go" {
			continue
		}
		header, _, _ := strings.Cut(string(f.Source), "\n")
		if !names[header][base] {
			t.Errorf("%s starts with %q: netman does not know that file of that generator", base, header)
		}
		seen[base] = true
	}
	for _, of := range names {
		for name := range of {
			if !seen[name] {
				t.Errorf("no generator wrote a %s for examples/basic", name)
			}
		}
	}

	for module, code := range map[string]string{"github.com/gucodero/tagman": tagmanInternal, "github.com/gucodero/newman": newmanInternal} {
		out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", module).Output()
		if err != nil {
			t.Fatalf("go list -m %s: %v", module, err)
		}
		codes := filepath.Join(strings.TrimSpace(string(out)), "internal", "diag", "codes.go")
		src, err := os.ReadFile(codes)
		if err != nil {
			t.Fatalf("the codes of %s moved: %v", module, err)
		}
		if !regexp.MustCompile(`\bInternal\s+Code = "` + code + `"`).Match(src) {
			t.Errorf("%s does not declare Internal as %s: verify would report a code that it does not document", codes, code)
		}
	}
}

// TestNewmanIdent runs a fixture whose code uses, outside its tests, what
// the files of newman declare: newmanStart, newmanClose, newmanContainer,
// newmanInstance, a scope, and the constructors of the struct modules.
// tagman runs before newman writes them.
func TestNewmanIdent(t *testing.T) { runFixture(t, "newmanident") }

// TestNewmanIdentOnDisk checks the same with the files of newman on disk
// and up to date, which netman empties for tagman as it does the stale
// ones: the example, with a use of what they declare, generates the files
// that it has.
func TestNewmanIdentOnDisk(t *testing.T) {
	slow(t)
	dir, _ := filepath.Abs(filepath.Join("..", "examples", "basic"))
	main := filepath.Join(dir, "main.go")
	src, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), Config{Dir: dir, Patterns: []string{"./..."}, Overlay: map[string][]byte{
		main: append(src, "\nvar _, _ = &newmanInstance, newmanStart\n"...),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatal(res.Diagnostics.Format(dir))
	}
	statuses, err := res.Check()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range statuses {
		if s.Status != UpToDate {
			t.Errorf("%s is %s", s.Path, s.Status)
		}
	}
}

// TestUndefinedConstructor checks which errors of tagman make netman ask
// newman for the errors of newman.yaml.
func TestUndefinedConstructor(t *testing.T) {
	for msg, want := range map[string]bool{
		"undefined: NewUsersController":                   true,
		"undefined: users.NewUsersController":             true,
		"undefined: newHealthController":                  true,
		"undefined: u.New (but have NewController)":       true,
		"undefined: users.Repository":                     false,
		"undefined: renew":                                false,
		"undefined: Newton.x":                             false,
		"NewUsersController redeclared in this block":     false,
		"c.New undefined (type C has no field or method)": false,
		"": false,
	} {
		if got := undefinedConstructor(msg); got != want {
			t.Errorf("undefinedConstructor(%q) = %v, want %v", msg, got, want)
		}
	}
}
