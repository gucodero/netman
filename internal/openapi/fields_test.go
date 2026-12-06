package openapi

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	tagman "github.com/gucodero/tagman/gen"

	"github.com/gucodero/netman/internal/openapi/testdata/fields"
)

// fieldTypes type-checks testdata/fields, which imports nothing.
func fieldTypes(t *testing.T) *types.Package {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "testdata/fields/fields.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := new(types.Config).Check("fields", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pkg
}

func newGenerator(rules map[string]map[string]tagman.Check) *generator {
	return &generator{schemas: object{}, taken: make(map[string]bool), rules: rules}
}

// TestFields compares the schema of each struct of testdata/fields with
// what encoding/json writes for its value: the same fields, and each value
// valid against the schema of its field.
func TestFields(t *testing.T) {
	pkg := fieldTypes(t)
	for _, v := range fields.Values {
		name := reflect.TypeOf(v).Name()
		t.Run(name, func(t *testing.T) {
			g := newGenerator(nil)
			schema := asJSON(t, g.object(pkg.Scope().Lookup(name).Type()))
			written := asJSON(t, v).(map[string]any)

			got := slices.Sorted(maps.Keys(schema.(map[string]any)["properties"].(map[string]any)))
			want := slices.Sorted(maps.Keys(written))
			if !slices.Equal(got, want) {
				t.Errorf("the schema has the fields %q; encoding/json writes %q", got, want)
			}
			if c := (checker{t, asJSON(t, g.schemas)}); !c.valid(schema, written) {
				data, _ := json.MarshalIndent(schema, "", "  ")
				t.Errorf("%s is not valid against the schema of its type:\n%s", asJSONText(v), data)
			}
		})
	}
}

func asJSONText(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// TestFieldsRules checks that each field has the rules of the struct that
// declares it, and that a field is required once.
func TestFieldsRules(t *testing.T) {
	pkg := fieldTypes(t)
	rules := func(names ...string) tagman.Check {
		var c tagman.Check
		for _, name := range names {
			name, param, _ := strings.Cut(name, "=")
			c.Rules = append(c.Rules, tagman.Rule{Name: name, Params: []string{param}, Builtin: true})
		}
		return c
	}
	g := newGenerator(map[string]map[string]tagman.Check{
		"fields.Shadow": {"Name": rules("required")},
		"fields.Base":   {"Name": rules("required", "max=3"), "ID": rules("required"), "Code": rules("required")},
		"fields.Left":   {"X": rules("required"), "Only": rules("required", "max=9")},
		"fields.Right":  {"X": rules("required"), "W": rules("required", "min=2")},
		"fields.Tie":    {"Left": rules("required")},
	})
	for name, want := range map[string]string{
		// Name and Code of Shadow hide those of Base, with their rules.
		"Shadow": `{"properties":{"Code":{"type":"boolean"},` +
			`"id":{"format":"int64","not":{"const":0},"type":"integer"},` +
			`"name":{"const":true,"type":"boolean"}},"required":["id","name"],"type":"object"}`,
		// X is in Left and in Right, which hide each other; V is W of
		// Right, which has a tag, and not V of Left.
		"Tie": `{"properties":{"Only":{"format":"int64","maximum":9,"not":{"const":0},"type":"integer"},` +
			`"V":{"format":"int64","minimum":2,"not":{"const":0},"type":"integer"}},"required":["Only","V"],"type":"object"}`,
	} {
		if got := asJSONText(g.object(pkg.Scope().Lookup(name).Type())); got != want {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, want)
		}
	}
}
