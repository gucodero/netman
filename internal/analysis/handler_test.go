package analysis

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
)

// check type-checks a package without imports.
func check(t *testing.T, src string) *types.Package {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := (&types.Config{}).Check("example.com/p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

// TestClassifyText checks which UnmarshalText make a parameter read itself:
// those that the generated code can call as x.UnmarshalText([]byte(v)) on a
// field. A type with another UnmarshalText of one parameter that returns
// only an error is not read at all, not even as the string or the slice
// below it. One of any other shape is not looked at: the type is read as
// its underlying type, if netman reads that.
func TestClassifyText(t *testing.T) {
	pkg := check(t, `package p

type Bytes []byte

type Good struct{}

func (*Good) UnmarshalText(b []byte) error { return nil }

type OnValue struct{}

func (OnValue) UnmarshalText(b []byte) error { return nil }

type NamedBytes struct{}

func (*NamedBytes) UnmarshalText(b Bytes) error { return nil }

type Any struct{}

func (*Any) UnmarshalText(b any) error { return nil }

type List []string

func (*List) UnmarshalText(b []byte) error { return nil }

type OfString string

func (*OfString) UnmarshalText(s string) error { return nil }

type BadList []string

func (*BadList) UnmarshalText(s string) error { return nil }

type Variadic struct{}

func (*Variadic) UnmarshalText(b ...byte) error { return nil }

type Lists struct{}

func (*Lists) UnmarshalText(b ...[]byte) error { return nil }

type NoError struct{}

func (*NoError) UnmarshalText(b []byte) {}

type Two struct{}

func (*Two) UnmarshalText(b []byte, strict bool) error { return nil }

type Slug string

func (*Slug) UnmarshalText(b []byte) {}

type Code int

func (*Code) UnmarshalText(b []byte) (int, error) { return 0, nil }

type Loose []string

func (*Loose) UnmarshalText(b []byte, strict bool) error { return nil }

type Slugs []Slug

type Plain string

type (
	GoodPtr  *Good
	Strings  []string
	GoodList []Good
)
`)
	typ := func(name string) types.Type { return pkg.Scope().Lookup(name).Type() }
	for _, tt := range []struct {
		name  string
		ok    bool
		kind  Kind
		slice bool
	}{
		{"Good", true, Text, false},
		{"OnValue", true, Text, false},
		{"NamedBytes", true, Text, false},
		{"Any", true, Text, false},
		{"List", true, Text, false},
		{"GoodList", true, Text, true},
		{"Plain", true, String, false},
		{"Strings", true, String, true},
		{"OfString", false, Text, false},
		{"BadList", false, Text, false},
		{"Variadic", false, Text, false},
		{"Lists", true, Text, false}, // a call with one []byte compiles
		// With an UnmarshalText of another shape, the type below decides:
		// a struct is not read, and a string, an integer or a slice is.
		{"NoError", false, String, false},
		{"Two", false, String, false},
		{"Slug", true, String, false},
		{"Code", true, Int, false},
		{"Loose", true, String, true},
		{"Slugs", true, String, true},
	} {
		p := Param{Field: Field{Type: typ(tt.name)}}
		if ok := classify(&p, true); ok != tt.ok || p.Kind != tt.kind || p.Slice != tt.slice {
			t.Errorf("%s: ok %v, kind %v, slice %v; want %v, %v, %v", tt.name, ok, p.Kind, p.Slice, tt.ok, tt.kind, tt.slice)
		}
	}
	// A pointer does not read itself: netman does not allocate it.
	for _, pt := range []types.Type{types.NewPointer(typ("Good")), typ("GoodPtr")} {
		if p := (Param{Field: Field{Type: pt}}); classify(&p, true) {
			t.Errorf("%s is read as %v", pt, p.Kind)
		}
	}
	// Outside query and header, a slice is not a list.
	if p := (Param{Field: Field{Type: typ("Strings")}}); classify(&p, false) {
		t.Errorf("a path of type Strings is read as %v", p.Kind)
	}
}
