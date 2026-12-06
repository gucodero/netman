package openapi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

// typesOf type-checks src, a package that imports nothing.
func typesOf(t *testing.T, src string) *types.Package {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := new(types.Config).Check("p", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

// TestMutualRecursion checks the component of a struct that refers to
// itself through a named type that is not a struct: it is the same
// whichever of the two a route reaches first, and nothing in it is cut.
func TestMutualRecursion(t *testing.T) {
	pkg := typesOf(t, `package p

type Menu []MenuItem

type MenuItem struct {
	Label string
	Sub   Menu
}

type Index map[string]Entry

type Entry struct{ Kids Index }

type Boxes = []Box

type Box struct {
	Inside Boxes
	More   map[string]*Menu
}
`)
	const want = `{` +
		`"Box":{"properties":{` +
		`"Inside":{"items":{"$ref":"#/components/schemas/Box"},"type":"array"},` +
		`"More":{"additionalProperties":{"items":{"$ref":"#/components/schemas/MenuItem"},"type":["array","null"]},"type":"object"}},"type":"object"},` +
		`"Entry":{"properties":{"Kids":{"additionalProperties":{"$ref":"#/components/schemas/Entry"},"type":"object"}},"type":"object"},` +
		`"MenuItem":{"properties":{"Label":{"type":"string"},"Sub":{"items":{"$ref":"#/components/schemas/MenuItem"},"type":"array"}},"type":"object"}}`
	for _, order := range [][]string{
		{"Menu", "MenuItem", "Index", "Entry", "Boxes", "Box"},
		{"MenuItem", "Menu", "Entry", "Index", "Box", "Boxes"},
		{"Boxes", "Index", "Menu"},
		{"Box", "Entry"},
	} {
		g := newGenerator(nil)
		for _, name := range order {
			g.schema(pkg.Scope().Lookup(name).Type())
		}
		if got := asJSONText(g.schemas); got != want {
			t.Errorf("reached in the order %v:\ngot  %s\nwant %s", order, got, want)
		}
	}
}

// TestSelfReference checks that a type that holds itself with no named
// struct in between is cut where it comes back, also inside a component.
func TestSelfReference(t *testing.T) {
	pkg := typesOf(t, `package p

type Tree map[string]Tree

type Loop []struct{ L Loop }

type A []B

type B map[string]A

type Holder struct {
	Tree Tree
	Loop Loop
	A    A
}
`)
	g := newGenerator(nil)
	for name, want := range map[string]string{
		"Tree":   `{"additionalProperties":{},"type":"object"}`,
		"Loop":   `{"items":{"properties":{"L":{}},"type":"object"},"type":"array"}`,
		"A":      `{"items":{"additionalProperties":{},"type":"object"},"type":"array"}`,
		"B":      `{"additionalProperties":{"items":{},"type":"array"},"type":"object"}`,
		"Holder": `{"$ref":"#/components/schemas/Holder"}`,
	} {
		if got := asJSONText(g.schema(pkg.Scope().Lookup(name).Type())); got != want {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, want)
		}
	}
	const want = `{"properties":{` +
		`"A":{"items":{"additionalProperties":{},"type":"object"},"type":"array"},` +
		`"Loop":{"items":{"properties":{"L":{}},"type":"object"},"type":"array"},` +
		`"Tree":{"additionalProperties":{},"type":"object"}},"type":"object"}`
	if got := asJSONText(g.schemas["Holder"]); got != want {
		t.Errorf("Holder:\ngot  %s\nwant %s", got, want)
	}
}
