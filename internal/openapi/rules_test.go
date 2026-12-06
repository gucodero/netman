package openapi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	tagman "github.com/gucodero/tagman/gen"
	"github.com/gucodero/tagman/rules"
)

// builtins are the rules of tagman that applyCheck writes as JSON Schema,
// with the functions that implement each one. TestBuiltins compares them
// with the package rules of the tagman of go.mod, and TestRules checks each
// function: after an update of tagman, a rule or a function that is not
// here needs its keywords in applyCheck, its cases in ruleCases and its row
// in the table of the README.
var builtins = map[string][]string{
	"required":   {"Required", "RequiredMap", "RequiredSlice"},
	"min":        {"MinMap", "MinNumber", "MinSlice", "MinString"},
	"max":        {"MaxMap", "MaxNumber", "MaxSlice", "MaxString"},
	"len":        {"LenMap", "LenSlice", "LenString"},
	"gt":         {"Gt"},
	"gte":        {"Gte"},
	"lt":         {"Lt"},
	"lte":        {"Lte"},
	"eq":         {"Eq"},
	"ne":         {"Ne"},
	"oneof":      {"OneOf"},
	"email":      {"Email"},
	"url":        {"URL"},
	"uuid":       {"UUID"},
	"ip":         {"IP"},
	"alpha":      {"Alpha"},
	"alphanum":   {"Alphanum"},
	"numeric":    {"Numeric"},
	"lowercase":  {"Lowercase"},
	"uppercase":  {"Uppercase"},
	"contains":   {"Contains"},
	"startswith": {"StartsWith"},
	"endswith":   {"EndsWith"},
}

// tagmanRules reads the //tagman:rule directives of the package rules of
// tagman: the functions of each rule, sorted.
func tagmanRules(t *testing.T) map[string][]string {
	t.Helper()
	pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedFiles}, "github.com/gucodero/tagman/rules")
	if err != nil || len(pkgs) != 1 || len(pkgs[0].Errors) > 0 || len(pkgs[0].GoFiles) == 0 {
		t.Fatalf("loading the rules of tagman: %v %v", err, pkgs)
	}
	found := make(map[string][]string)
	fset := token.NewFileSet()
	for _, path := range pkgs[0].GoFiles {
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Doc == nil {
				continue
			}
			for _, c := range fn.Doc.List {
				if name, ok := strings.CutPrefix(c.Text, "//tagman:rule "); ok {
					name = strings.TrimSpace(name)
					found[name] = append(found[name], fn.Name.Name)
				}
			}
		}
	}
	for _, funcs := range found {
		slices.Sort(funcs)
	}
	return found
}

// TestBuiltins fails when the tagman of go.mod has a rule, or a function
// of a rule, that applyCheck was not written for, and when applyCheck
// leaves a rule of tagman in x-tagman-rules, as it does with one that it
// does not know.
func TestBuiltins(t *testing.T) {
	found := tagmanRules(t)
	for _, name := range slices.Sorted(maps.Keys(found)) {
		if !slices.Equal(found[name], builtins[name]) {
			t.Errorf("tagman implements %s with %v, and builtins has %v", name, found[name], builtins[name])
		}
		schema := object{"type": "string"}
		check := tagman.Check{Rules: []tagman.Rule{{Name: name, Params: []string{"1"}, Builtin: true}}}
		newGenerator(nil).applyCheck(schema, check, types.Typ[types.String])
		if schema["x-tagman-rules"] != nil {
			t.Errorf("applyCheck does not know the rule %s of tagman: %s", name, asJSONText(schema))
		}
	}
	for name := range builtins {
		if found[name] == nil {
			t.Errorf("builtins has %s, which is not a rule of tagman", name)
		}
	}
	covered := make(map[string]bool)
	for _, c := range ruleCases {
		for f := range strings.FieldsSeq(c.funcs) {
			covered[f] = true
		}
	}
	for _, funcs := range builtins {
		for _, f := range funcs {
			if !covered[f] {
				t.Errorf("no case of ruleCases checks rules.%s", f)
			}
		}
	}
}

var (
	tString  = types.Typ[types.String]
	tInt     = types.Typ[types.Int]
	tFloat   = types.Typ[types.Float64]
	tBool    = types.Typ[types.Bool]
	tStrings = types.NewSlice(tString)
	tInts    = types.NewMap(tString, tInt)
	tStruct  = types.NewStruct([]*types.Var{types.NewField(token.NoPos, nil, "A", tInt, false)}, nil)
)

var (
	someStrings = []any{"", "a", "ab", "abc", "abcd", "ABC", "aBc", "a1", "A1", "12", "-1.5", "+7", "1.", ".5", "ñu", "ÑU", "a b", "a.c", "abc\n", `"a"`, "'a'"}
	someInts    = []any{-1, 0, 1, 2, 3, 5, 10}
	someFloats  = []any{-0.5, 0.0, 0.5, 1.0, 1.5, 3.0}
	someBools   = []any{false, true}
	someLists   = []any{[]string{}, []string{"a"}, []string{"a", "B"}, []string{"a", "", "c"}, []string{"a", "b", "c", "d"}}
	someMaps    = []any{map[string]int{}, map[string]int{"a": 1}, map[string]int{"a": 1, "b": 0}, map[string]int{"a": 1, "b": 2, "c": 3}}
	somePtrs    = []any{(*string)(nil), ptr(""), ptr("a"), ptr("abc"), ptr("abcd")}
	someIntPtrs = []any{(*int)(nil), ptr(0), ptr(5), ptr(7)}
)

func ptr[T any](v T) *T { return &v }

// ruleCase is a validate tag on a type.
type ruleCase struct {
	// funcs are the functions of tagman that the case checks.
	funcs string
	typ   types.Type
	// tag is the tag, as tagman describes it: see parse.
	tag string
	// passes reports whether a value passes the rules, with the functions
	// of tagman, called as the Validate that tagman generates calls them.
	// The schema must accept the same values of values.
	passes func(v any) bool
	values []any
	// want is the schema with the rules, when it is set.
	want string
	// required is what applyCheck reports.
	required bool
}

// on makes passes of the functions of the rules of a tag, in order.
func on[T any](rules ...func(T) error) func(any) bool {
	return func(v any) bool {
		for _, rule := range rules {
			if rule(v.(T)) != nil {
				return false
			}
		}
		return true
	}
}

// with gives a rule its parameter.
func with[T, P any](rule func(T, P) error, param P) func(T) error {
	return func(v T) error { return rule(v, param) }
}

// unlessZero is omitempty: the zero value skips the rules.
func unlessZero[T comparable](passes func(any) bool) func(any) bool {
	return func(v any) bool { return v.(T) == *new(T) || passes(v) }
}

// unlessNil is a rule of what a pointer points to: nil skips it.
func unlessNil[T any](passes func(any) bool) func(any) bool {
	return func(v any) bool { return v.(*T) == nil || passes(*v.(*T)) }
}

func each[T any](passes func(any) bool) func(any) bool {
	return func(v any) bool {
		for _, x := range v.([]T) {
			if !passes(x) {
				return false
			}
		}
		return true
	}
}

func both(a, b func(any) bool) func(any) bool {
	return func(v any) bool { return a(v) && b(v) }
}

var ruleCases = []ruleCase{
	// required, on each kind of value.
	{funcs: "Required", typ: tString, tag: "required", passes: on(rules.Required[string]), values: someStrings, required: true},
	{funcs: "Required", typ: tInt, tag: "required", passes: on(rules.Required[int]), values: someInts, required: true},
	{funcs: "Required", typ: tFloat, tag: "required", passes: on(rules.Required[float64]), values: someFloats, required: true},
	{funcs: "Required", typ: tBool, tag: "required", passes: on(rules.Required[bool]), values: someBools, required: true},
	{funcs: "RequiredSlice", typ: tStrings, tag: "required", passes: on(rules.RequiredSlice[[]string]), values: someLists, required: true},
	{funcs: "RequiredMap", typ: tInts, tag: "required", passes: on(rules.RequiredMap[map[string]int]), values: someMaps, required: true},
	// A zero struct is written with its fields: no keyword says that it is
	// not valid.
	{funcs: "Required", typ: tStruct, tag: "required", required: true,
		want: `{"properties":{"A":{"format":"int64","type":"integer"}},"type":"object"}`},
	// On a pointer the rule is about the pointer: it is not null, and what
	// it points to may be empty.
	{funcs: "Required", typ: types.NewPointer(tString), tag: "required", passes: on(rules.Required[*string]), values: somePtrs, required: true,
		want: `{"type":"string"}`},

	// min, max and len.
	{funcs: "MinNumber MaxNumber", typ: tInt, tag: "min=1,max=3", passes: on(with(rules.MinNumber[int], 1), with(rules.MaxNumber[int], 3)), values: someInts},
	{funcs: "MinNumber MaxNumber", typ: tFloat, tag: "min=0.5,max=1.5", passes: on(with(rules.MinNumber[float64], 0.5), with(rules.MaxNumber[float64], 1.5)), values: someFloats},
	{funcs: "MinString MaxString", typ: tString, tag: "min=2,max=3", passes: on(with(rules.MinString[string], 2), with(rules.MaxString[string], 3)), values: someStrings},
	{funcs: "LenString", typ: tString, tag: "len=2", passes: on(with(rules.LenString[string], 2)), values: someStrings},
	{funcs: "MinSlice MaxSlice", typ: tStrings, tag: "min=1,max=3", passes: on(with(rules.MinSlice[[]string], 1), with(rules.MaxSlice[[]string], 3)), values: someLists},
	{funcs: "LenSlice", typ: tStrings, tag: "len=2", passes: on(with(rules.LenSlice[[]string], 2)), values: someLists},
	{funcs: "MinMap MaxMap", typ: tInts, tag: "min=1,max=2", passes: on(with(rules.MinMap[map[string]int], 1), with(rules.MaxMap[map[string]int], 2)), values: someMaps},
	{funcs: "LenMap", typ: tInts, tag: "len=2", passes: on(with(rules.LenMap[map[string]int], 2)), values: someMaps},

	// Comparisons.
	{funcs: "Gt Lt", typ: tFloat, tag: "gt=-0.5,lt=1.5", passes: on(with(rules.Gt[float64], -0.5), with(rules.Lt[float64], 1.5)), values: someFloats},
	{funcs: "Gte Lte", typ: tInt, tag: "gte=1,lte=5", passes: on(with(rules.Gte[int], 1), with(rules.Lte[int], 5)), values: someInts},
	{funcs: "Eq", typ: tInt, tag: "eq=5", passes: on(with(rules.Eq[int], 5)), values: someInts},
	{funcs: "Eq", typ: tFloat, tag: "eq=1.5", passes: on(with(rules.Eq[float64], 1.5)), values: someFloats},
	{funcs: "Eq", typ: tBool, tag: "eq=true", passes: on(with(rules.Eq[bool], true)), values: someBools},
	{funcs: "Eq", typ: tString, tag: `eq="a"`, passes: on(with(rules.Eq[string], `"a"`)), values: someStrings},
	{funcs: "Ne", typ: tInt, tag: "ne=5", passes: on(with(rules.Ne[int], 5)), values: someInts},
	{funcs: "Ne", typ: tString, tag: "ne=abc", passes: on(with(rules.Ne[string], "abc")), values: someStrings},
	{funcs: "Ne", typ: tBool, tag: "ne=true", passes: on(with(rules.Ne[bool], true)), values: someBools},
	{funcs: "OneOf", typ: tString, tag: "oneof=a 'a b' 12", passes: on(func(v string) error { return rules.OneOf(v, "a", "a b", "12") }), values: someStrings},
	{funcs: "OneOf", typ: tInt, tag: "oneof=1 5", passes: on(func(v int) error { return rules.OneOf(v, 1, 5) }), values: someInts},

	// Formats: the schema names them, and does not say more.
	{funcs: "Email", typ: tString, tag: "email", want: `{"format":"email","type":"string"}`},
	{funcs: "URL", typ: tString, tag: "url", want: `{"format":"uri","type":"string"}`},
	{funcs: "UUID", typ: tString, tag: "uuid", want: `{"format":"uuid","type":"string"}`},
	{funcs: "IP", typ: tString, tag: "ip", want: `{"anyOf":[{"format":"ipv4"},{"format":"ipv6"}],"type":"string"}`},
	{funcs: "Email URL", typ: tString, tag: "email,url", want: `{"allOf":[{"format":"uri"}],"format":"email","type":"string"}`},

	// Patterns.
	{funcs: "Alpha", typ: tString, tag: "alpha", passes: on(rules.Alpha[string]), values: someStrings},
	{funcs: "Alphanum", typ: tString, tag: "alphanum", passes: on(rules.Alphanum[string]), values: someStrings},
	{funcs: "Numeric", typ: tString, tag: "numeric", passes: on(rules.Numeric[string]), values: someStrings},
	{funcs: "Lowercase", typ: tString, tag: "lowercase", passes: on(rules.Lowercase[string]), values: someStrings},
	{funcs: "Uppercase", typ: tString, tag: "uppercase", passes: on(rules.Uppercase[string]), values: someStrings},
	{funcs: "Contains", typ: tString, tag: "contains=.", passes: on(with(rules.Contains[string], ".")), values: someStrings},
	{funcs: "StartsWith", typ: tString, tag: "startswith=a.", passes: on(with(rules.StartsWith[string], "a.")), values: someStrings},
	{funcs: "EndsWith", typ: tString, tag: "endswith=c", passes: on(with(rules.EndsWith[string], "c")), values: someStrings},
	{funcs: "Alphanum Uppercase", typ: tString, tag: "alphanum,uppercase", passes: on(rules.Alphanum[string], rules.Uppercase[string]), values: someStrings,
		want: `{"allOf":[{"pattern":"^[\\p{L}\\p{Nd}]+$"},{"pattern":"^[^\\p{Ll}]*$"}],"type":"string"}`},

	// Two rules with the same keyword: both hold, in any order.
	{funcs: "MinString Required", typ: tString, tag: "min=3,required", passes: on(with(rules.MinString[string], 3), rules.Required[string]), values: someStrings, required: true,
		want: `{"minLength":3,"type":"string"}`},
	{funcs: "MinString Required", typ: tString, tag: "required,min=3", passes: on(rules.Required[string], with(rules.MinString[string], 3)), values: someStrings, required: true,
		want: `{"minLength":3,"type":"string"}`},
	{funcs: "LenString MinString MaxString", typ: tString, tag: "max=3,len=2,min=1", passes: on(with(rules.MaxString[string], 3), with(rules.LenString[string], 2), with(rules.MinString[string], 1)), values: someStrings,
		want: `{"maxLength":2,"minLength":2,"type":"string"}`},
	{funcs: "Gte MinNumber", typ: tInt, tag: "gte=2,min=1,lte=5,max=3", passes: on(with(rules.Gte[int], 2), with(rules.MinNumber[int], 1), with(rules.Lte[int], 5), with(rules.MaxNumber[int], 3)), values: someInts,
		want: `{"format":"int64","maximum":3,"minimum":2,"type":"integer"}`},
	{funcs: "Required Ne", typ: tInt, tag: "required,ne=5", passes: on(rules.Required[int], with(rules.Ne[int], 5)), values: someInts, required: true,
		want: `{"allOf":[{"not":{"const":5}}],"format":"int64","not":{"const":0},"type":"integer"}`},
	{funcs: "Eq OneOf", typ: tInt, tag: "oneof=1 5,eq=5,oneof=5 10", passes: on(func(v int) error { return rules.OneOf(v, 1, 5) }, with(rules.Eq[int], 5), func(v int) error { return rules.OneOf(v, 5, 10) }), values: someInts},

	// omitempty: the zero value skips the rules, and nothing is required.
	{funcs: "MinString Required", typ: tString, tag: "omitempty,required,min=3", passes: unlessZero[string](on(rules.Required[string], with(rules.MinString[string], 3))), values: someStrings},
	{funcs: "MinNumber", typ: tInt, tag: "omitempty,min=2", passes: unlessZero[int](on(with(rules.MinNumber[int], 2))), values: someInts},
	{funcs: "Eq", typ: tFloat, tag: "omitempty,eq=1.5", passes: unlessZero[float64](on(with(rules.Eq[float64], 1.5))), values: someFloats},
	{funcs: "Ne", typ: tBool, tag: "omitempty,ne=true", passes: unlessZero[bool](on(with(rules.Ne[bool], true))), values: someBools},
	{funcs: "MinSlice", typ: tStrings, tag: "omitempty,min=2", values: someLists,
		passes: func(v any) bool { return len(v.([]string)) == 0 || rules.MinSlice(v.([]string), 2) == nil }},
	{funcs: "MinMap", typ: tInts, tag: "omitempty,min=2", values: someMaps,
		passes: func(v any) bool { return len(v.(map[string]int)) == 0 || rules.MinMap(v.(map[string]int), 2) == nil }},

	// A rule of what a pointer points to: nil skips it.
	{funcs: "MinString", typ: types.NewPointer(tString), tag: "*min=3", passes: unlessNil[string](on(with(rules.MinString[string], 3))), values: somePtrs,
		want: `{"minLength":3,"type":["string","null"]}`},
	{funcs: "OneOf", typ: types.NewPointer(tString), tag: "*oneof=a abc", passes: unlessNil[string](on(func(v string) error { return rules.OneOf(v, "a", "abc") })), values: somePtrs},
	{funcs: "Eq", typ: types.NewPointer(tInt), tag: "*eq=5", passes: unlessNil[int](on(with(rules.Eq[int], 5))), values: someIntPtrs,
		want: `{"allOf":[{"anyOf":[{"type":"null"},{"const":5}]}],"format":"int64","type":["integer","null"]}`},
	{funcs: "Ne", typ: types.NewPointer(tInt), tag: "*ne=5", passes: unlessNil[int](on(with(rules.Ne[int], 5))), values: someIntPtrs},
	{funcs: "Required MinString", typ: types.NewPointer(tString), tag: "required,*min=3", values: somePtrs, required: true,
		passes: both(on(rules.Required[*string]), unlessNil[string](on(with(rules.MinString[string], 3)))),
		want:   `{"minLength":3,"type":"string"}`},
	{funcs: "Required Eq", typ: types.NewPointer(tInt), tag: "required,*eq=5", values: someIntPtrs, required: true,
		passes: both(on(rules.Required[*int]), unlessNil[int](on(with(rules.Eq[int], 5)))),
		want:   `{"const":5,"format":"int64","type":"integer"}`},
	// omitempty on a pointer skips nil, and not what the pointer points
	// to when it is empty.
	{funcs: "MinString", typ: types.NewPointer(tString), tag: "omitempty,*min=3", passes: unlessNil[string](on(with(rules.MinString[string], 3))), values: somePtrs,
		want: `{"minLength":3,"type":["string","null"]}`},
	{funcs: "Required Eq", typ: types.NewPointer(tInt), tag: "omitempty,required,*eq=5", passes: unlessNil[int](on(with(rules.Eq[int], 5))), values: someIntPtrs},

	// dive: the rules of the elements.
	{funcs: "MaxSlice Required Lowercase", typ: tStrings, tag: "max=3,dive,required,lowercase", values: someLists,
		passes: both(on(with(rules.MaxSlice[[]string], 3)), each[string](on(rules.Required[string], rules.Lowercase[string]))),
		want:   `{"items":{"minLength":1,"pattern":"^[^\\p{Lu}]*$","type":"string"},"maxItems":3,"type":"array"}`},
	{funcs: "MinNumber", typ: tInts, tag: "dive,min=1", values: someMaps,
		passes: func(v any) bool {
			for _, x := range v.(map[string]int) {
				if rules.MinNumber(x, 1) != nil {
					return false
				}
			}
			return true
		}},

	// What is not a rule of tagman that applyCheck knows is named, with
	// its parameters if it has them.
	{typ: tInt, tag: "min=1,!even,!multiple=3 9,future,later=1",
		want: `{"format":"int64","minimum":1,"type":"integer","x-tagman-rules":[{"rule":"even"},{"params":["3","9"],"rule":"multiple"},{"rule":"future"},{"params":["1"],"rule":"later"}]}`},
}

// parse reads a tag of ruleCases as tagman describes it. It is a validate
// tag where * marks a rule of what a pointer points to (Deref), and ! a
// rule of the user. The parameters are separated by spaces, and quotes
// group the words of one.
func parse(tag string) tagman.Check {
	levels := strings.Split(tag, ",dive,")
	if rest, ok := strings.CutPrefix(tag, "dive,"); ok {
		levels = []string{"", rest}
	}
	var check tagman.Check
	for _, rule := range strings.Split(levels[0], ",") {
		if rule == "" {
			continue
		}
		if rule == "omitempty" {
			check.OmitEmpty = true
			continue
		}
		name, params, hasParams := strings.Cut(rule, "=")
		r := tagman.Rule{Builtin: true}
		r.Name, r.Deref = strings.CutPrefix(name, "*")
		if user, ok := strings.CutPrefix(r.Name, "!"); ok {
			r.Name, r.Builtin = user, false
		}
		for hasParams && params != "" {
			var p string
			if quoted, ok := strings.CutPrefix(params, "'"); ok {
				p, params, _ = strings.Cut(quoted, "'")
				params = strings.TrimPrefix(params, " ")
			} else {
				p, params, _ = strings.Cut(params, " ")
			}
			r.Params = append(r.Params, p)
		}
		check.Rules = append(check.Rules, r)
	}
	if len(levels) > 1 {
		elems := parse(levels[1])
		check.Elems = &elems
	}
	return check
}

// TestRules checks that the schema of each case of ruleCases accepts the
// values that the rules of tagman accept, and no other.
func TestRules(t *testing.T) {
	for _, c := range ruleCases {
		t.Run(types.TypeString(c.typ, nil)+" "+c.tag, func(t *testing.T) {
			g := newGenerator(nil)
			schema := g.schema(c.typ)
			if required := g.applyCheck(schema, parse(c.tag), c.typ); required != c.required {
				t.Errorf("required is %v, want %v", required, c.required)
			}
			text := asJSONText(schema)
			if c.want != "" && text != c.want {
				t.Errorf("got  %s\nwant %s", text, c.want)
			}
			check := checker{t, nil}
			for _, v := range c.values {
				if got, want := check.valid(asJSON(t, schema), asJSON(t, v)), c.passes(v); got != want {
					t.Errorf("%s: valid against the schema is %v, and tagman says %v\n%s", asJSONText(v), got, want, text)
				}
			}
		})
	}
}
