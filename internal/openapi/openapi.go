// Package openapi writes openapi.json: an OpenAPI 3.1 description of the
// routes of a netman application, with the schemas of their requests and
// responses and the rules of tagman as JSON Schema.
package openapi

import (
	"bytes"
	"encoding/json"
	"go/types"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/types/typeutil"

	tagman "github.com/gucodero/tagman/gen"

	"github.com/gucodero/netman/internal/analysis"
)

// Filename is the name of the file, next to netman_gen.go.
const Filename = "openapi.json"

// object is a JSON object; encoding/json writes its keys sorted, so the
// output is deterministic.
type object = map[string]any

// Generate returns openapi.json for prog. rules are the Validate methods
// that tagman generated, whose rules become JSON Schema.
func Generate(prog *analysis.Program, rules *tagman.Program) ([]byte, error) {
	g := &generator{
		out:     prog.Out,
		schemas: object{"Problem": problemSchema()},
		taken:   map[string]bool{"Problem": true},
		rules:   make(map[string]map[string]tagman.Check),
	}
	if rules != nil {
		for _, s := range rules.Structs {
			fields := make(map[string]tagman.Check)
			for _, f := range s.Fields {
				fields[f.Name] = f.Check
			}
			g.rules[s.Package+"."+s.Name] = fields
		}
	}
	paths := object{}
	for _, r := range prog.Routes {
		path := openapiPath(r.Pattern)
		item, _ := paths[path].(object)
		if item == nil {
			item = object{}
			paths[path] = item
		}
		item[strings.ToLower(r.Method)] = g.operation(r)
	}
	doc := object{
		"openapi":    "3.1.0",
		"info":       info(prog.API),
		"paths":      paths,
		"components": object{"schemas": g.schemas},
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// info is the info object of the description.
func info(api analysis.API) object {
	o := object{"title": api.Title, "version": api.Version}
	if api.Description != "" {
		o["description"] = api.Description
	}
	return o
}

type generator struct {
	out     *types.Package
	schemas object
	// names are the names of the components, by the identity of the type.
	names typeutil.Map
	taken map[string]bool
	// open are the named types whose schema or fields are being written: a
	// type that refers to itself is cut where it comes back.
	open typeutil.Map
	// rules are the checks of tagman by struct (package path and name) and
	// field.
	rules map[string]map[string]tagman.Check
}

var wildcard = regexp.MustCompile(`\{([^{}]*)\}`)

// openapiPath turns a pattern of net/http into a path of OpenAPI:
// {path...} is {path}, and {$} is dropped.
func openapiPath(pattern string) string {
	return wildcard.ReplaceAllStringFunc(pattern, func(w string) string {
		name := strings.TrimSuffix(w[1:len(w)-1], "...")
		if name == "$" {
			return ""
		}
		return "{" + name + "}"
	})
}

func (g *generator) operation(r *analysis.Route) object {
	op := object{"operationId": r.Func, "tags": []string{tag(r.Type.Obj().Name())}}
	if r.Doc != "" {
		summary, _, _ := strings.Cut(r.Doc, "\n\n")
		op["summary"] = strings.Join(strings.Fields(firstSentence(summary)), " ")
		op["description"] = r.Doc
	}
	checks := g.checksOf(r.In)
	var params []any
	for _, p := range r.Params {
		schema := g.schema(p.Type)
		check, hasCheck := checks[p.Name]
		required := p.In == "path"
		if hasCheck {
			required = g.applyCheck(schema, check, p.Type) || required
		}
		param := object{"name": p.Key, "in": p.In, "schema": schema}
		if required {
			param["required"] = true
		}
		params = append(params, param)
	}
	if len(params) > 0 {
		op["parameters"] = params
	}
	if r.Body != nil {
		schema := g.schema(r.Body.Type)
		if check, ok := checks[r.Body.Name]; ok {
			g.applyCheck(schema, check, r.Body.Type)
		}
		op["requestBody"] = object{"required": true, "content": object{"application/json": object{"schema": schema}}}
	}
	responses := object{}
	status := strconv.Itoa(r.Status)
	if r.Status == http.StatusNoContent {
		responses[status] = object{"description": http.StatusText(r.Status)}
	} else {
		responses[status] = object{"description": http.StatusText(r.Status),
			"content": object{"application/json": object{"schema": g.schema(r.Out)}}}
	}
	problem := func(desc string) object {
		return object{"description": desc, "content": object{"application/problem+json": object{"schema": ref("Problem")}}}
	}
	if len(r.Params) > 0 || r.Body != nil {
		responses["400"] = problem("A parameter or the body cannot be read")
	}
	if r.Body != nil {
		responses["413"] = problem("The body is too large")
		responses["415"] = problem("The body is not JSON")
	}
	if r.Validate || r.BodyValidate {
		responses["422"] = problem("The request has invalid values")
	}
	responses["default"] = problem("An error: the status and the problem say which")
	op["responses"] = responses
	return op
}

// tag is the tag of the operations of a controller: its name without
// Controller.
func tag(controller string) string {
	if t := strings.TrimSuffix(controller, "Controller"); t != "" {
		return t
	}
	return controller
}

func firstSentence(s string) string {
	if i := strings.Index(s, ". "); i >= 0 {
		return s[:i+1]
	}
	return s
}

func ref(name string) object { return object{"$ref": "#/components/schemas/" + name} }

// checksOf returns the checks of tagman of the fields of a struct type.
func (g *generator) checksOf(t types.Type) map[string]tagman.Check {
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil {
		return g.rules[n.Obj().Pkg().Path()+"."+n.Obj().Name()]
	}
	return nil
}

// schema returns the JSON Schema of t, as encoding/json writes it. A named
// struct type is a component, which the schema refers to.
func (g *generator) schema(t types.Type) object {
	t = types.Unalias(t)
	if s := special(t); s != nil {
		return s
	}
	switch t := t.(type) {
	case *types.Pointer:
		s := g.schema(t.Elem())
		return nullable(s)
	case *types.Named:
		if _, isStruct := t.Underlying().(*types.Struct); isStruct {
			return ref(g.component(t))
		}
		if g.open.At(t) != nil {
			// type Tree map[string]Tree: only a struct is a component, so
			// where the type holds itself it is any value.
			return object{}
		}
		g.open.Set(t, true)
		defer g.open.Delete(t)
		return g.schema(t.Underlying())
	case *types.Basic:
		return basic(t)
	case *types.Slice:
		if b, ok := t.Elem().Underlying().(*types.Basic); ok && b.Kind() == types.Byte {
			return object{"type": "string", "contentEncoding": "base64"}
		}
		return object{"type": "array", "items": g.schema(t.Elem())}
	case *types.Array:
		return object{"type": "array", "items": g.schema(t.Elem()), "minItems": t.Len(), "maxItems": t.Len()}
	case *types.Map:
		return object{"type": "object", "additionalProperties": g.schema(t.Elem())}
	case *types.Struct:
		return g.object(t, nil)
	}
	return object{} // interfaces and what JSON cannot hold: any value
}

// special is the schema of a type that encodes itself.
func special(t types.Type) object {
	if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil {
		switch n.Obj().Pkg().Path() + "." + n.Obj().Name() {
		case "time.Time":
			return object{"type": "string", "format": "date-time"}
		case "encoding/json.RawMessage":
			return object{}
		}
	}
	switch {
	case hasMethod(t, "MarshalJSON"):
		return object{}
	case hasMethod(t, "MarshalText"):
		return object{"type": "string"}
	}
	return nil
}

func hasMethod(t types.Type, name string) bool {
	if _, isPtr := t.(*types.Pointer); isPtr {
		return false
	}
	return types.NewMethodSet(t).Lookup(nil, name) != nil || types.NewMethodSet(types.NewPointer(t)).Lookup(nil, name) != nil
}

func nullable(s object) object {
	switch typ := s["type"].(type) {
	case string:
		s["type"] = []string{typ, "null"}
		return s
	case nil:
		if _, isRef := s["$ref"]; isRef {
			return object{"anyOf": []any{s, object{"type": "null"}}}
		}
	}
	return s
}

func basic(b *types.Basic) object {
	switch {
	case b.Info()&types.IsBoolean != 0:
		return object{"type": "boolean"}
	case b.Info()&types.IsString != 0:
		return object{"type": "string"}
	case b.Info()&types.IsInteger != 0:
		s := object{"type": "integer"}
		switch b.Kind() {
		case types.Int32, types.Uint32:
			s["format"] = "int32"
		case types.Int64, types.Uint64, types.Int, types.Uint:
			s["format"] = "int64"
		}
		if b.Info()&types.IsUnsigned != 0 {
			s["minimum"] = 0
		}
		return s
	case b.Info()&types.IsFloat != 0:
		if b.Kind() == types.Float32 {
			return object{"type": "number", "format": "float"}
		}
		return object{"type": "number", "format": "double"}
	}
	return object{}
}

// component registers a named struct type in components and returns its
// name there. Each instance of a generic type is a component:
// Page[User] is Page_User, and Page[[]User], Page_UserList.
func (g *generator) component(n *types.Named) string {
	name := g.name(n)
	if _, done := g.schemas[name]; !done {
		g.schemas[name] = object{} // a recursive type refers to it while it is built
		g.schemas[name] = g.object(n.Underlying().(*types.Struct), g.checksOf(n))
	}
	return name
}

// name reserves the name of the component of a named struct type. Two
// types with the same name get different ones: the second has the name of
// its package before, and then a number.
func (g *generator) name(n *types.Named) string {
	// By the identity of the type: two instances of a generic type, or two
	// types with the same name in two packages, are different components,
	// and Page[Alias] is the component of Page[User] when Alias is User.
	if name, ok := g.names.At(n).(string); ok {
		return name
	}
	obj := n.Obj()
	name := obj.Name()
	for i := range n.TypeArgs().Len() {
		name += "_" + g.argName(n.TypeArgs().At(i))
	}
	if g.taken[name] && obj.Pkg() != nil {
		name = upper(obj.Pkg().Name()) + name
	}
	base := name
	for i := 2; g.taken[name]; i++ {
		name = base + strconv.Itoa(i)
	}
	g.taken[name] = true
	g.names.Set(n, name)
	return name
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// argName is the name of a type argument in the name of a component: the
// name of its own component for a struct, and around it UserList for
// []User, NullableUser for *User and MapOfUser for map[string]User.
func (g *generator) argName(t types.Type) string {
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		if _, isStruct := t.Underlying().(*types.Struct); isStruct && special(t) == nil {
			return g.name(t)
		}
		name := t.Obj().Name()
		for i := range t.TypeArgs().Len() {
			name += "_" + g.argName(t.TypeArgs().At(i))
		}
		return name
	case *types.Pointer:
		return "Nullable" + upper(g.argName(t.Elem()))
	case *types.Slice:
		return g.argName(t.Elem()) + "List"
	case *types.Array:
		return g.argName(t.Elem()) + "List"
	case *types.Map:
		return "MapOf" + upper(g.argName(t.Elem()))
	}
	return unsafeName.ReplaceAllString(types.TypeString(t, func(p *types.Package) string { return "" }), "")
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// object is the schema of a struct, with the fields that encoding/json
// writes; embedded structs without a JSON name are promoted.
func (g *generator) object(st *types.Struct, checks map[string]tagman.Check) object {
	props := object{}
	var required []string
	g.fields(st, checks, props, &required)
	s := object{"type": "object", "properties": props}
	if len(required) > 0 {
		slices.Sort(required)
		s["required"] = required
	}
	return s
}

func (g *generator) fields(st *types.Struct, checks map[string]tagman.Check, props object, required *[]string) {
	for i := range st.NumFields() {
		f := st.Field(i)
		tagv, _ := lookupTag(st.Tag(i), "json")
		name, opts, _ := strings.Cut(tagv, ",")
		if name == "-" && opts == "" {
			continue
		}
		if f.Embedded() && name == "" {
			t := types.Unalias(f.Type())
			if p, ok := t.(*types.Pointer); ok {
				t = types.Unalias(p.Elem())
			}
			if es, ok := t.Underlying().(*types.Struct); ok {
				// type T struct{ *T }: encoding/json writes the fields of
				// a type that embeds itself once.
				if g.open.At(t) == nil {
					g.open.Set(t, true)
					g.fields(es, g.checksOf(t), props, required)
					g.open.Delete(t)
				}
				continue
			}
		}
		if !f.Exported() {
			continue
		}
		if name == "" || name == "-" {
			name = f.Name()
		}
		schema := g.schema(f.Type())
		if check, ok := checks[f.Name()]; ok && g.applyCheck(schema, check, f.Type()) {
			*required = append(*required, name)
		}
		props[name] = schema
	}
}

func lookupTag(tag, key string) (string, bool) {
	return reflectTag(tag).Lookup(key)
}
