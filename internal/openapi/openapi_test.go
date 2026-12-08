package openapi

import (
	"encoding/json"
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/diag"
)

func TestFirstSentence(t *testing.T) {
	for doc, want := range map[string]string{
		"":                              "",
		"Get returns a user.":           "Get returns a user.",
		"Get returns a user":            "Get returns a user",
		"Get returns a user. It fails.": "Get returns a user.",
		// The sentence ends where its line ends.
		"Get returns a user.\nIt fails with 404.": "Get returns a user.",
		// A sentence in two lines is one line.
		"Get returns a user\nby its id. It fails.": "Get returns a user by its id.",
		"Get returns\n\ta user.\n":                 "Get returns a user.",
		// Only the first paragraph.
		"Get returns a user\n\nIt fails. Always.": "Get returns a user",
		"Get returns v1.2 of a user. Then more.":  "Get returns v1.2 of a user.",
	} {
		if got := firstSentence(doc); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", doc, got, want)
		}
	}
}

func TestOpenAPIPath(t *testing.T) {
	for pattern, want := range map[string]string{
		"/users":                 "/users",
		"/users/{id}":            "/users/{id}",
		"/files/{path...}":       "/files/{path}",
		"/items/{id}/{$}":        "/items/{id}/",
		"/{$}":                   "/",
		"/orgs/{org}/users/{id}": "/orgs/{org}/users/{id}",
	} {
		if got := openapiPath(pattern); got != want {
			t.Errorf("openapiPath(%q) = %q, want %q", pattern, got, want)
		}
	}
}

// TestSameOperation checks that a route is not lost in silence: two routes
// that net/http tells apart and that are the same path and method in
// OpenAPI are one operation, that of the last one, and a warning names the
// route that is left out, at its position.
func TestSameOperation(t *testing.T) {
	pkg := types.NewPackage("example.com/app", "main")
	controller := types.NewNamed(types.NewTypeName(0, pkg, "FilesController", nil), types.NewStruct(nil, nil), nil)
	route := func(method, pattern, handler string, line int) *analysis.Route {
		return &analysis.Route{
			Method: method, Pattern: pattern, Pos: token.Position{Filename: "main.go", Line: line},
			Type: controller, Handler: handler, Func: "FilesController" + handler,
			In: types.NewStruct(nil, nil), Out: types.Typ[types.String], Status: 200,
		}
	}
	spec, diags, err := Generate(&analysis.Program{Out: pkg, Routes: []*analysis.Route{
		route("GET", "/files/{path}", "One", 1),
		route("GET", "/files/{path...}", "Tree", 2),
		route("GET", "/u/{$}", "Root", 3),
		route("GET", "/u/", "Under", 4),
		// Another method, or another path, is another operation.
		route("POST", "/u/", "Create", 5),
		route("GET", "/u", "List", 6),
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string)
	for path, item := range doc.Paths {
		for method, op := range item {
			got[method+" "+path] = op.OperationID
		}
	}
	want := map[string]string{
		"get /files/{path}": "FilesControllerTree",
		"get /u/":           "FilesControllerUnder",
		"post /u/":          "FilesControllerCreate",
		"get /u":            "FilesControllerList",
	}
	if !maps.Equal(got, want) {
		t.Errorf("the operations are %v, want %v", got, want)
	}
	var warned []string
	for _, d := range diags {
		if d.Code != diag.SameOperation || d.Severity != diag.Warning {
			t.Errorf("unexpected diagnostic: %s", d)
		}
		warned = append(warned, fmt.Sprintf("%d: %s", d.Pos.Line, d.Message))
	}
	if want := []string{
		"1: route GET /files/{path} is left out of openapi.json: GET /files/{path...} is the same path and method there",
		"3: route GET /u/{$} is left out of openapi.json: GET /u/ is the same path and method there",
	}; !slices.Equal(warned, want) {
		t.Errorf("the warnings are %q, want %q", warned, want)
	}
}

func TestTag(t *testing.T) {
	for controller, want := range map[string]string{
		"UsersController": "Users",
		"Controller":      "Controller",
		"Users":           "Users",
		"ControllerUsers": "ControllerUsers",
	} {
		if got := tag(controller); got != want {
			t.Errorf("tag(%q) = %q, want %q", controller, got, want)
		}
	}
}

func TestNumber(t *testing.T) {
	for s, want := range map[string]any{
		"3":                    int64(3),
		"-3":                   int64(-3),
		"0.5":                  0.5,
		"1e3":                  1000.0,
		"18446744073709551615": 18446744073709551615.0, // more than an int64
		"x":                    "x",
	} {
		if got := number(s); got != want {
			t.Errorf("number(%q) = %#v, want %#v", s, got, want)
		}
	}
}

func TestLiteral(t *testing.T) {
	for _, c := range []struct {
		s, kind string
		want    any
	}{
		{"5", "number", int64(5)},
		{"0.5", "number", 0.5},
		{"5", "string", "5"},
		{"true", "boolean", true},
		{"0", "boolean", false},
		{"maybe", "boolean", "maybe"},
		{"true", "string", "true"},
		{`"a"`, "string", `"a"`}, // the quotes are of the value
		{"a b", "", "a b"},
	} {
		if got := literal(c.s, c.kind); got != c.want {
			t.Errorf("literal(%q, %q) = %#v, want %#v", c.s, c.kind, got, c.want)
		}
	}
}

func TestZero(t *testing.T) {
	for kind, want := range map[string]string{
		"string":  `{"const":""}`,
		"number":  `{"const":0}`,
		"boolean": `{"const":false}`,
		"array":   `{"maxItems":0}`,
		"object":  `{"maxProperties":0}`,
		"":        `{"type":"null"}`,
	} {
		if got := asJSONText(zero(kind)); got != want {
			t.Errorf("zero(%q) = %s, want %s", kind, got, want)
		}
	}
}

func TestKindOf(t *testing.T) {
	pkg := fieldTypes(t)
	named := func(name string) types.Type { return pkg.Scope().Lookup(name).Type() }
	for _, c := range []struct {
		t    types.Type
		want string
	}{
		{tString, "string"},
		{named("Label"), "string"},
		{tInt, "number"},
		{tFloat, "number"},
		{types.Typ[types.Uint8], "number"},
		{tBool, "boolean"},
		{tStrings, "array"},
		{types.NewArray(tInt, 3), "array"},
		{tInts, "object"},
		{tStruct, "object"},
		{named("Base"), "object"},
		{types.NewPointer(tString), "string"}, // what it points to
		{types.NewPointer(named("Base")), "object"},
		{named("Texted"), "string"}, // it writes itself as text
		{named("Encoded"), ""},      // it writes itself as any JSON
		{named("Misnamed"), "number"},
		{types.NewInterfaceType(nil, nil), ""},
		{types.Typ[types.Complex128], "number"},
	} {
		if got := kindOf(c.t); got != c.want {
			t.Errorf("kindOf(%s) = %q, want %q", c.t, got, c.want)
		}
	}
}

func TestValidName(t *testing.T) {
	for name, want := range map[string]bool{
		"":        false,
		"name":    true,
		"ñandú":   true,
		"a.b-c d": true,
		"-":       true,
		`a\b`:     false,
		`a"b`:     false,
		"a,b":     false,
	} {
		if got := analysis.ValidJSONName(name); got != want {
			t.Errorf("analysis.ValidJSONName(%q) = %v, want %v", name, got, want)
		}
	}
}

// TestNullable checks the schemas that admit null, and that notNull takes
// each back to what it was.
func TestNullable(t *testing.T) {
	for _, c := range []struct {
		schema     object
		want, back string
	}{
		{object{"type": "string"}, `{"type":["string","null"]}`, `{"type":"string"}`},
		{ref("User"), `{"anyOf":[{"$ref":"#/components/schemas/User"},{"type":"null"}]}`, `{"$ref":"#/components/schemas/User"}`},
		{object{}, `{}`, `{}`}, // any value, null too
	} {
		s := nullable(c.schema)
		if got := asJSONText(s); got != c.want {
			t.Errorf("nullable: got %s, want %s", got, c.want)
		}
		notNull(s)
		if got := asJSONText(s); got != c.back {
			t.Errorf("notNull: got %s, want %s", got, c.back)
		}
	}
}

// TestParamSchema checks the schema of a parameter by how netman reads it:
// a type with UnmarshalText is a string, with the format of the types that
// have one, and the others are their basic type.
func TestParamSchema(t *testing.T) {
	named := func(pkg, name string, under types.Type) *types.Named {
		return types.NewNamed(types.NewTypeName(0, types.NewPackage(pkg, pkg[strings.LastIndexByte(pkg, '/')+1:]), name, nil), under, nil)
	}
	instant := named("time", "Time", types.NewStruct(nil, nil))
	alias := types.NewAlias(types.NewTypeName(0, nil, "Instant", nil), instant)
	level := named("example.com/api", "Level", types.Typ[types.Int])
	for _, c := range []struct {
		name  string
		param analysis.Param
		want  string
	}{
		{"time.Time", analysis.Param{Elem: instant, Kind: analysis.Text}, `{"format":"date-time","type":"string"}`},
		{"[]time.Time", analysis.Param{Elem: instant, Kind: analysis.Text, Slice: true}, `{"items":{"format":"date-time","type":"string"},"type":"array"}`},
		{"an alias of time.Time", analysis.Param{Elem: alias, Kind: analysis.Text}, `{"format":"date-time","type":"string"}`},
		{"an integer with UnmarshalText", analysis.Param{Elem: level, Kind: analysis.Text}, `{"type":"string"}`},
		{"an integer", analysis.Param{Elem: level, Kind: analysis.Int}, `{"format":"int64","type":"integer"}`},
		{"[]string", analysis.Param{Elem: types.Typ[types.String], Kind: analysis.String, Slice: true}, `{"items":{"type":"string"},"type":"array"}`},
	} {
		if got := asJSONText(paramSchema(c.param)); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
