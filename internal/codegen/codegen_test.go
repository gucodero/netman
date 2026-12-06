package codegen

import (
	"errors"
	"fmt"
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/analysis"
)

// TestFormattedError checks that when a generated file cannot be formatted,
// which is a bug in a template, the error has the position and the source
// around it: the file is not written, so nothing else has it.
func TestFormattedError(t *testing.T) {
	var src strings.Builder
	src.WriteString("package main\n\n")
	for range 10 {
		src.WriteString("func ok() {}\n")
	}
	src.WriteString("func broken() {\n\tx := netman.(\n}\n") // line 14 has the error
	for range 10 {
		src.WriteString("func ok() {}\n")
	}
	out, err := formatted("netman_gen.go", []byte(src.String()))
	var e *Error
	if !errors.As(err, &e) || out != nil {
		t.Fatalf("want an *Error and no source, got %q, %v", out, err)
	}
	if e.File != "netman_gen.go" || e.Line != 15 || e.Column != 1 || !strings.HasPrefix(e.Message, "netman generated code that cannot be formatted: expected ") {
		t.Errorf("got %+v", e)
	}
	var want []string
	for n := 10; n <= 20; n++ {
		line := "func ok() {}"
		switch n {
		case 13:
			line = "func broken() {"
		case 14:
			line = "\tx := netman.("
		case 15:
			line = "}"
		}
		mark := " "
		if n == 15 {
			mark = ">"
		}
		want = append(want, fmt.Sprintf("%s %4d\t%s", mark, n, line))
	}
	if !slices.Equal(e.Details, want) {
		t.Errorf("the details are\n%q\nwant the lines around the position:\n%q", e.Details, want)
	}
	if msg := e.Error(); !strings.HasPrefix(msg, "netman: netman_gen.go:15:1: netman generated code that cannot be formatted: ") || !strings.Contains(msg, "\n\t>   15\t}\n") {
		t.Errorf("the text of the error:\n%s", msg)
	}
}

// TestFormatted checks that a source without errors comes back formatted.
func TestFormatted(t *testing.T) {
	out, err := formatted("netman_gen.go", []byte("package main\nfunc  a( ){}\n"))
	if err != nil || string(out) != "package main\n\nfunc a() {}\n" {
		t.Errorf("%q, %v", out, err)
	}
}

// testGenerator returns the generator of a file of an empty program.
func testGenerator(lists ...[]string) *generator {
	return newGenerator(&analysis.Program{Out: types.NewPackage("example.com/app", "main")}, lists...)
}

// param returns a parameter of the kind k, read from in.
func param(k analysis.Kind, in string) analysis.Param {
	typ := types.Type(types.Typ[types.String])
	switch k {
	case analysis.Bool:
		typ = types.Typ[types.Bool]
	case analysis.Int:
		typ = types.Typ[types.Int]
	case analysis.Uint:
		typ = types.Typ[types.Uint]
	case analysis.Float:
		typ = types.Typ[types.Float64]
	}
	return analysis.Param{Field: analysis.Field{Name: "Level", JSON: "level", Type: typ}, In: in, Key: "level", Kind: k, Elem: typ}
}

// TestUnhandled checks that a kind of parameter or a source that a template
// has no case for is an error of the generator, not a file that compiles
// and leaves the field without its value: a new one in the analysis fails
// in the first run, wherever a template was not taught it.
func TestUnhandled(t *testing.T) {
	const newKind = analysis.Text + 1
	route := func(p analysis.Param) *analysis.Route {
		return &analysis.Route{Method: "GET", Pattern: "/", Func: "C", Params: []analysis.Param{p},
			In: types.NewStruct(nil, nil), Out: types.NewStruct(nil, nil)}
	}
	for name, c := range map[string]struct {
		write func(g *generator)
		want  string
	}{
		"parse":        {func(g *generator) { g.parse("in.Level", param(newKind, "query"), "v") }, "the field Level has the kind 6, and parse of internal/codegen has no case for it"},
		"text":         {func(g *generator) { g.text(param(newKind, "query"), "in.Level") }, "the field Level has the kind 6, and text of internal/codegen has no case for it"},
		"params":       {func(g *generator) { g.params(route(param(analysis.String, "form"))) }, `the field Level is read from "form", and params of internal/codegen has no case for it`},
		"clientMethod": {func(g *generator) { g.clientMethod(route(param(analysis.String, "form"))) }, `the field Level is sent in "form", and clientMethod of internal/codegen has no case for it`},
	} {
		g := testGenerator()
		c.write(g)
		out, err := g.source("netman_gen.go")
		var e *Error
		if !errors.As(err, &e) || out != nil {
			t.Errorf("%s: want an *Error and no source, got %q, %v", name, out, err)
			continue
		}
		if want := "netman could not generate the code: " + c.want; e.File != "netman_gen.go" || e.Message != want {
			t.Errorf("%s: got %+v, want the message %q", name, e, want)
		}
	}

	// Every kind and every source of the analysis has its case.
	for k := analysis.String; k < newKind; k++ {
		for _, in := range []string{"path", "query", "header", "cookie"} {
			g := testGenerator()
			g.params(route(param(k, in)))
			g.clientMethod(route(param(k, in)))
			if g.err != nil {
				t.Errorf("kind %d in %s: %v", k, in, g.err)
			}
		}
	}
}

// TestImportNames checks that an import does not take the name of a
// variable of the generated code, which would hide the package, nor one of
// the output package or of its tests.
func TestImportNames(t *testing.T) {
	for _, c := range []struct {
		name, want string
		client     bool
	}{
		{"cfg", "cfg2", false},
		{"h", "h2", false},
		{"mux", "mux2", false},
		{"mw0", "mw0pkg", false},
		{"g12", "g12pkg", false},
		{"p3", "p3pkg", false},
		{"taken", "taken2", false}, // a name of the tests of the package
		{"users", "users", false},
		{"req", "req", false}, // a variable of the client only
		{"req", "req2", true},
		{"k", "k2", true},
		{"cfg", "cfg2", true},
		{"body", "body", true},
	} {
		lists := [][]string{locals, {"taken"}}
		if c.client {
			lists = append(lists, clientLocals)
		}
		g := testGenerator(lists...)
		if got := g.pkg("example.com/app/"+c.name, c.name); got != c.want {
			t.Errorf("client %v: the package %s is imported as %s, want %s", c.client, c.name, got, c.want)
		}
		if again := g.pkg("example.com/other/"+c.name, c.name); again == c.want {
			t.Errorf("client %v: two packages %s are both imported as %s", c.client, c.name, again)
		}
		if c.name != "taken" && IsLocal(c.name, c.client) == (c.name == c.want) {
			t.Errorf("IsLocal(%q, %v) = %v, and the import is %s", c.name, c.client, IsLocal(c.name, c.client), c.want)
		}
	}
}
