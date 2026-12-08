package analysis

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/internal/diag"
)

// handler checks a method with directives and adds its route.
func (a *analyzer) handler(pkg *packages.Package, file *ast.File, fd *ast.FuncDecl, dirs []directive) {
	r := &Route{Pos: a.fset.Position(fd.Name.Pos()), Handler: fd.Name.Name, Status: http.StatusOK, Doc: commentText(fd.Doc)}
	var statusSet, excludeMCP bool
	var uses []directive
	ok := true
	for _, d := range dirs {
		if !goes(d.name, onMethod) {
			a.misplaced(d, "a method")
			ok = false
			continue
		}
		switch method := httpMethod(d.name); {
		case method != "":
			if r.Method != "" {
				a.diags.Report(diag.BadDirective, d.pos, "%s has two routes; a handler serves one route", fd.Name.Name)
				ok = false
				continue
			}
			if len(d.args) != 1 || !strings.HasPrefix(d.args[0], "/") {
				a.diags.Report(diag.BadDirective, d.pos, "//netman:%s takes one path that starts with /, as in //netman:%s /users/{id}", d.name, d.name)
				ok = false
				continue
			}
			r.Method, r.Pattern = method, d.args[0]
		case d.name == "status":
			n, err := strconv.Atoi(strings.Join(d.args, " "))
			if err != nil || statusSet || n < 200 || n > 299 {
				a.diags.Report(diag.BadStatus, d.pos, "//netman:status takes one status of success, from 200 to 299, as in //netman:status 201").
					Details = []string{"errors set their status with a problem: return netman.NotFound(...)"}
				ok = false
				continue
			}
			r.Status, statusSet = n, true
		case d.name == "mcp":
			id := ""
			if len(d.args) == 1 {
				if value, ok := strings.CutPrefix(d.args[0], "id="); ok {
					id = value
				}
			}
			if r.mcp.IsValid() || !(len(d.args) == 0 || len(d.args) == 1 && (d.args[0] == "-" || mcpRouteID.MatchString(id))) {
				a.diags.Report(diag.BadMCPDirective, d.pos, "a route takes a single //netman:mcp, //netman:mcp -, or //netman:mcp id=RouteID")
				ok = false
			}
			r.MCPRouteID = id
			r.mcp, excludeMCP = d.pos, len(d.args) == 1 && d.args[0] == "-"
		case d.name == "use":
			if !a.useArgs(d) {
				ok = false
				continue
			}
			uses = append(uses, d)
		default:
			a.unread(d, "a method")
			ok = false
		}
	}
	if r.Method == "" {
		if ok && r.mcp.IsValid() {
			a.diags.Report(diag.BadMCPDirective, r.mcp, "//netman:mcp requires a route on this method")
		} else if ok {
			a.diags.Report(diag.BadDirective, dirs[0].pos, "%s has //netman directives but no route; add one such as //netman:get /path", fd.Name.Name)
		}
		return
	}
	if a.cfg.InProcessMCP && pkg == a.out {
		a.diags.Report(diag.BadMCPDirective, r.Pos, "declare api routes in an importable package shared by the server and mcp")
		return
	}
	fn, _ := pkg.TypesInfo.Defs[fd.Name].(*types.Func)
	if u := a.typeUses[receiver(fn)]; u != nil && u.prefix != "" {
		r.Pattern = joinPrefix(u.prefix, r.Pattern)
	}
	if !a.checkPattern(r) {
		ok = false
	}
	if fn == nil || !a.signature(pkg, fn, r) {
		return
	}
	if u := a.typeUses[r.Type.Obj()]; u != nil {
		u.used = true
		if !r.mcp.IsValid() {
			r.mcp = u.mcp
		}
		if !u.resolved {
			u.resolved = true
			u.ok = a.resolve(u.pkg, u.file, u.dirs, &u.guards, &u.middlewares)
		}
		ok = ok && u.ok
		r.Guards = append(r.Guards, u.guards...)
		r.Middlewares = append(r.Middlewares, u.middlewares...)
	}
	if !a.resolve(pkg, file, uses, &r.Guards, &r.Middlewares) {
		ok = false
	}
	if excludeMCP {
		r.mcp = token.Position{}
	}
	if ok {
		a.routes = append(a.routes, r)
	}
}

// Wildcard is a wildcard of a pattern of net/http: pattern[Start:End] is
// {name}, {name...} or {$}.
type Wildcard struct {
	Start, End int
	// Name is the name of the wildcard, without its "...".
	Name string
	// Multi says that the wildcard is {name...}, which matches the rest of
	// the path.
	Multi bool
	// Anchor says that the wildcard is {$}, which matches the end of the
	// path and has no name.
	Anchor bool
}

var wildcard = regexp.MustCompile(`\{([^{}]*)\}`)

// Wildcards returns the wildcards of a pattern of net/http, in order. It is
// the one reading of a pattern: the request struct is checked against it,
// and the client of the tests and openapi.json write their paths from it.
func Wildcards(pattern string) []Wildcard {
	var out []Wildcard
	for _, loc := range wildcard.FindAllStringSubmatchIndex(pattern, -1) {
		w := Wildcard{Start: loc[0], End: loc[1]}
		if name := pattern[loc[2]:loc[3]]; name == "$" {
			w.Anchor = true
		} else {
			w.Name, w.Multi = strings.CutSuffix(name, "...")
		}
		out = append(out, w)
	}
	return out
}

// checkPattern checks the pattern of r as net/http does: alone in a mux,
// it is refused only when it is not a pattern.
func (a *analyzer) checkPattern(r *Route) bool {
	if msg := refusal(http.NewServeMux(), r.Method+" "+r.Pattern); msg != "" {
		a.diags.Report(diag.BadRoute, r.Pos, "route %s %s: %s", r.Method, r.Pattern, msg).
			Details = []string{"the path is a pattern of net/http: segments, wildcards such as {id}, {path...} at the end, or {$}"}
		return false
	}
	return true
}

// checkConflicts reports the routes that match the same requests, which
// net/http would refuse when the server starts, and removes them. Then it
// checks the path of //netman:openapi in the same mux, against the routes
// that are left.
func (a *analyzer) checkConflicts() {
	mux := http.NewServeMux()
	kept := a.routes[:0]
	for _, r := range a.routes {
		if msg := refusal(mux, r.Method+" "+r.Pattern); msg != "" {
			a.diags.Report(diag.RouteConflict, r.Pos, "route %s %s conflicts with another one: %s", r.Method, r.Pattern, msg).
				Details = []string{"net/http would refuse both when the server starts; change one of the paths"}
			continue
		}
		kept = append(kept, r)
	}
	a.routes = kept
	if a.api.OpenAPI == "" {
		return
	}
	if msg := refusal(mux, "GET "+a.api.OpenAPI); msg != "" {
		a.diags.Report(diag.RouteConflict, a.openAPIPos, "//netman:openapi %s conflicts with a route: %s", a.api.OpenAPI, msg).
			Details = []string{"openapi.json is served at GET " + a.api.OpenAPI + "; choose another path"}
		a.api.OpenAPI = ""
	}
}

// refusal registers pattern in mux as the router of the server will, and returns why
// net/http refuses it, or "": it is the one place that asks net/http, whose
// words go in the diagnostics and their goldens.
func refusal(mux *http.ServeMux, pattern string) (msg string) {
	defer func() {
		if e := recover(); e != nil {
			// A pattern that net/http cannot parse has one line. For a
			// conflict, net/http says first where each pattern was
			// registered, in netman; its last line says how they conflict.
			msg = fmt.Sprint(e)
			if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
				msg = msg[i+1:]
			}
		}
	}()
	mux.Handle(pattern, http.NotFoundHandler())
	return ""
}

// wildcards returns the names of the wildcards of a pattern.
func wildcards(pattern string) []string {
	var out []string
	for _, w := range Wildcards(pattern) {
		if !w.Anchor {
			out = append(out, w.Name)
		}
	}
	return out
}

// signature checks that fn is func (c *T) M(ctx context.Context, in In)
// (Out, error), with T a newman module, and fills r with what it finds:
// Type, Controller, In and Out, and, with request, the fields of In.
func (a *analyzer) signature(pkg *packages.Package, fn *types.Func, r *Route) bool {
	sig := fn.Type().(*types.Signature)
	bad := func(format string, args ...any) bool {
		a.diags.Report(diag.BadHandler, r.Pos, format, args...).
			Details = []string{"a handler is func (c *Controller) Name(ctx context.Context, in In) (Out, error), with In a struct, struct{} if it reads nothing"}
		return false
	}
	ptr, isPtr := sig.Recv().Type().(*types.Pointer)
	var named *types.Named
	if isPtr {
		named, _ = types.Unalias(ptr.Elem()).(*types.Named)
	}
	if named == nil || named.TypeParams().Len() > 0 {
		return bad("handler %s must have a pointer receiver to a non-generic controller type", fn.Name())
	}
	if _, isStruct := named.Underlying().(*types.Struct); !isStruct {
		return bad("the controller of %s must be a struct", fn.Name())
	}
	r.Type = named
	if !fn.Exported() && pkg.Types != a.out.Types {
		a.diags.Report(diag.Unexported, r.Pos, "handler %s must be exported: netman_gen.go calls it from package %s", fn.Name(), a.out.Name)
		return false
	}
	params, results := sig.Params(), sig.Results()
	if params.Len() != 2 || !isNamed(params.At(0).Type(), "context", "Context") {
		return bad("handler %s must take (ctx context.Context, in In)", fn.Name())
	}
	if _, isStruct := params.At(1).Type().Underlying().(*types.Struct); !isStruct || sig.Variadic() {
		return bad("the request of %s must be a struct, not %s", fn.Name(), a.typ(params.At(1).Type()))
	}
	if results.Len() != 2 || !isError(results.At(1).Type()) {
		return bad("handler %s must return (Out, error)", fn.Name())
	}
	r.In, r.Out = params.At(1).Type(), results.At(0).Type()
	ok := true
	for _, t := range []types.Type{r.In, r.Out} {
		if name := a.hidden(t); name != "" {
			a.diags.Report(diag.Unexported, r.Pos, "the type %s of handler %s is not exported: netman_gen.go cannot name it from package %s", name, fn.Name(), a.out.Name)
			ok = false
		}
	}
	if r.Status == http.StatusNoContent && !isEmptyStruct(r.Out) {
		a.diags.Report(diag.BadStatus, r.Pos, "a 204 response has no body: %s must return (struct{}, error)", fn.Name())
		ok = false
	}
	m, found := a.modules[moduleKey(sig.Recv().Type())]
	if a.roots != nil {
		a.roots.require(sig.Recv().Type(), r.Pos)
	} else if !found {
		a.diags.Report(diag.NotModule, r.Pos, "controller %s is not a module of newman", a.typ(sig.Recv().Type())).
			Details = []string{`add a rule to newman.yaml, such as: structs: "*Controller", lifetime: auto`}
		ok = false
	} else {
		r.Controller = Access{Method: m.Method, InScope: m.InScope}
	}
	return a.request(r) && ok
}

func isEmptyStruct(t types.Type) bool {
	s, ok := t.Underlying().(*types.Struct)
	return ok && s.NumFields() == 0
}

// hidden returns the name of a type in t that the output package cannot
// name, or "".
func (a *analyzer) hidden(t types.Type) string {
	var found string
	seen := make(map[types.Type]bool)
	var walk func(types.Type)
	walk = func(t types.Type) {
		if found != "" || seen[t] {
			return
		}
		seen[t] = true
		switch t := t.(type) {
		case *types.Alias:
			walk(types.Unalias(t))
		case *types.Named:
			if obj := t.Obj(); obj.Pkg() != nil && obj.Pkg() != a.out.Types && !obj.Exported() {
				found = obj.Pkg().Name() + "." + obj.Name()
			}
			if obj := t.Obj(); obj.Pkg() != nil && obj.Pkg().Path() != a.out.Types.Path() && obj.Pkg().Name() == "main" {
				found = obj.Pkg().Path() + "." + obj.Name()
			}
			for i := range t.TypeArgs().Len() {
				walk(t.TypeArgs().At(i))
			}
		case *types.Pointer:
			walk(t.Elem())
		case *types.Slice:
			walk(t.Elem())
		case *types.Array:
			walk(t.Elem())
		case *types.Map:
			walk(t.Key())
			walk(t.Elem())
		case *types.Chan:
			walk(t.Elem())
		case *types.Struct:
			for i := range t.NumFields() {
				walk(t.Field(i).Type())
			}
		}
	}
	walk(t)
	return found
}

var sources = []string{"path", "query", "header", "cookie"}

// request checks the fields of the request struct of r.
func (a *analyzer) request(r *Route) bool {
	st := r.In.Underlying().(*types.Struct)
	ok := true
	path := make(map[string]bool)
	for i := range st.NumFields() {
		f := st.Field(i)
		tag := reflect.StructTag(st.Tag(i))
		field := Field{Name: f.Name(), JSON: jsonName(f.Name(), tag), Type: f.Type(), Decl: f}
		at := a.fset.Position(f.Pos())
		var in []string
		for _, s := range sources {
			if _, has := tag.Lookup(s); has {
				in = append(in, s)
			}
		}
		if f.Embedded() {
			a.diags.Report(diag.BadSource, at, "embedded field %s: a request reads each field from one place; give it a name", f.Name())
			ok = false
			continue
		}
		if !f.Exported() && f.Pkg() != a.out.Types {
			a.diags.Report(diag.Unexported, at, "field %s must be exported: netman_gen.go sets it from package %s", f.Name(), a.out.Name)
			ok = false
			continue
		}
		if f.Name() == "Body" {
			if len(in) > 0 {
				a.diags.Report(diag.BadSource, at, "field Body is always the JSON of the body; remove its %s tag", in[0])
				ok = false
				continue
			}
			if r.Method == http.MethodGet || r.Method == http.MethodDelete {
				a.diags.Report(diag.BodyNotAllowed, at, "%s requests have no body; read the field from path, query or header", r.Method)
				ok = false
				continue
			}
			r.Body = &field
			continue
		}
		if len(in) != 1 {
			msg := "field %s has no source; tag it with path, query, header or cookie, or name it Body for the JSON of the body"
			if len(in) > 1 {
				msg = "field %s has several sources; a field is read from one place"
			}
			a.diags.Report(diag.BadSource, at, msg, f.Name())
			ok = false
			continue
		}
		key := tag.Get(in[0])
		if in[0] == "path" {
			path[key] = true // also when the field is wrong, not to report it twice
		}
		if key == "" || strings.ContainsAny(key, ", ") {
			a.diags.Report(diag.BadSource, at, "field %s: %s:%q must name the parameter, as in %s:\"id\"", f.Name(), in[0], key, in[0])
			ok = false
			continue
		}
		p := Param{Field: field, In: in[0], Key: key}
		readable := classify(&p, in[0] == "query" || in[0] == "header")
		// The type of the field and, in a list, the one of its elements.
		read := []types.Type{p.Type}
		if p.Slice {
			read = append(read, p.Elem)
		}
		if !readable {
			d := a.diags.Report(diag.BadParamType, at, "netman cannot read field %s, of type %s, from the %s", f.Name(), a.typ(f.Type()), in[0])
			d.Details = []string{"a parameter is a string, bool, integer, float or a type with UnmarshalText([]byte) error; in query and header, also a slice of them"}
			for _, t := range read {
				if sig, _, _ := unmarshalText(t); sig != nil {
					d.Details = []string{fmt.Sprintf("the UnmarshalText of %s is %s; netman reads a parameter with UnmarshalText(text []byte) error",
						a.typ(t), a.typ(sig))}
				}
			}
			ok = false
			continue
		}
		for _, t := range read {
			sig, text, _ := unmarshalText(t)
			if key := (textField{f.Pos(), types.TypeString(t, nil)}); sig != nil && !text && !a.uncalled[key] {
				a.uncalled[key] = true
				a.diags.Report(diag.UncalledText, at, "field %s: netman does not call the UnmarshalText of %s, %s: it reads %s as its underlying type, %s", f.Name(), a.typ(t), a.typ(sig), a.typ(t), a.typ(t.Underlying())).
					Details = []string{"netman reads a parameter with UnmarshalText(text []byte) error; give the method that signature, or another name"}
			}
		}
		if p.Kind == Text && MarshalMethod(p.Elem, "MarshalText") == "" {
			if key := (textField{f.Pos(), types.TypeString(p.Elem, nil)}); !a.noMarshal[key] {
				a.noMarshal[key] = true
				a.diags.Report(diag.NoMarshalText, at, "field %s: type %s reads itself with UnmarshalText and has no MarshalText; the client of the tests writes it with fmt.Sprint, which the route may not read", f.Name(), a.typ(p.Elem)).
					Details = []string{"declare MarshalText() ([]byte, error), which writes the text that UnmarshalText reads"}
			}
		}
		r.Params = append(r.Params, p)
	}
	want := wildcards(r.Pattern)
	for _, w := range want {
		if !path[w] {
			a.diags.Report(diag.PathMismatch, r.Pos, "route %s %s has {%s}, and no field of %s has path:%q", r.Method, r.Pattern, w, a.typ(r.In), w)
			ok = false
		}
	}
	for _, p := range r.Params {
		if p.In == "path" && !slices.Contains(want, p.Key) {
			a.diags.Report(diag.PathMismatch, a.fset.Position(fieldPos(st, p.Name)), "field %s has path:%q, and route %s %s has no {%s}", p.Name, p.Key, r.Method, r.Pattern, p.Key)
			ok = false
		}
	}
	r.Validate = hasValidate(r.In)
	if !r.Validate && r.Body != nil {
		r.BodyValidate = hasValidate(r.Body.Type)
	}
	return ok
}

func fieldPos(st *types.Struct, name string) token.Pos {
	for i := range st.NumFields() {
		if st.Field(i).Name() == name {
			return st.Field(i).Pos()
		}
	}
	return token.NoPos
}

// jsonName is the name of a field in the paths of tagman.
func jsonName(name string, tag reflect.StructTag) string {
	if j, _, _ := strings.Cut(tag.Get("json"), ","); j != "" && j != "-" {
		return j
	}
	return name
}

// hasValidate reports whether t or *t has Validate() error.
func hasValidate(t types.Type) bool {
	return takes(method(t, "Validate", false))
}

// unmarshalText returns the UnmarshalText of *t, or nil, and what it is
// for netman. With text, t reads itself with it: it has one parameter and
// returns only an error. With ok, the generated code can call it, as
// x.UnmarshalText([]byte(v)): it is UnmarshalText([]byte) error, or takes
// the []byte in another parameter, as an any. A text that is not ok is a
// type that netman cannot read; an UnmarshalText that is not a text is
// another method, and netman reads t as if it did not have it.
func unmarshalText(t types.Type) (sig *types.Signature, text, ok bool) {
	sig = method(t, "UnmarshalText", true)
	if sig == nil || sig.Params().Len() != 1 || sig.Results().Len() != 1 || !isError(sig.Results().At(0).Type()) {
		return sig, false, false
	}
	param := sig.Params().At(0).Type()
	if sig.Variadic() {
		param = param.(*types.Slice).Elem() // the call gives it one value
	}
	return sig, true, types.AssignableTo(types.NewSlice(types.Typ[types.Byte]), param)
}

// method returns the signature of the method name of *t, which the
// generated code calls on a variable or a field, or nil. If t is a pointer
// it is the method of t, unless pointerOnly is set: then a pointer has no
// such method, since netman does not allocate what it points to.
func method(t types.Type, name string, pointerOnly bool) *types.Signature {
	if _, isPtr := t.(*types.Pointer); pointerOnly || !isPtr {
		t = types.NewPointer(t)
	}
	sel := types.NewMethodSet(t).Lookup(nil, name)
	if sel == nil {
		return nil
	}
	return sel.Type().(*types.Signature)
}

// takes reports whether sig, which may be nil, is func(params...) error
// for the generated code: it is not variadic, it returns only error, and a
// call with values of the types params compiles.
func takes(sig *types.Signature, params ...types.Type) bool {
	if sig == nil || sig.Variadic() || sig.Params().Len() != len(params) ||
		sig.Results().Len() != 1 || !isError(sig.Results().At(0).Type()) {
		return false
	}
	for i, p := range params {
		if !types.AssignableTo(p, sig.Params().At(i).Type()) {
			return false
		}
	}
	return true
}

// MarshalMethod says how t writes itself with the method name of a
// marshaler, MarshalText or MarshalJSON, of signature func() ([]byte,
// error): "value" when a value of t has the method, "pointer" when only a
// pointer to t has it, and "" when t does not have it. It is the one
// answer for the client of the tests, which writes a parameter as text,
// and for openapi.json, which says how encoding/json writes a value.
func MarshalMethod(t types.Type, name string) string {
	for _, on := range []string{"value", "pointer"} {
		recv := t
		if on == "pointer" {
			recv = types.NewPointer(t)
		}
		sel := types.NewMethodSet(recv).Lookup(nil, name)
		if sel == nil {
			continue
		}
		sig := sel.Type().(*types.Signature)
		if sig.Params().Len() != 0 || sig.Results().Len() != 2 ||
			!types.Identical(sig.Results().At(0).Type(), types.NewSlice(types.Typ[types.Byte])) ||
			!isError(sig.Results().At(1).Type()) {
			return ""
		}
		return on
	}
	return ""
}

// classify sets how p is read; slices are allowed when many is set. A type
// that reads itself with UnmarshalText is not read in another way, also
// when that method is not one that the generated code can call. With an
// UnmarshalText of another shape, as one that returns nothing, a type is
// read as its underlying type: request warns about it.
func classify(p *Param, many bool) bool {
	p.Elem = p.Type
	if many {
		if s, ok := p.Type.Underlying().(*types.Slice); ok {
			if _, text, _ := unmarshalText(p.Type); !text {
				p.Elem, p.Slice = s.Elem(), true
			}
		}
	}
	if _, text, ok := unmarshalText(p.Elem); text {
		p.Kind = Text
		return ok
	}
	b, ok := p.Elem.Underlying().(*types.Basic)
	if !ok {
		return false
	}
	switch b.Kind() {
	case types.String:
		p.Kind = String
	case types.Bool:
		p.Kind = Bool
	case types.Int:
		p.Kind = Int
	case types.Int8, types.Int16, types.Int32, types.Int64:
		p.Kind, p.Bits = Int, bits(b.Kind())
	case types.Uint:
		p.Kind = Uint
	case types.Uint8, types.Uint16, types.Uint32, types.Uint64:
		p.Kind, p.Bits = Uint, bits(b.Kind())
	case types.Float32:
		p.Kind, p.Bits = Float, 32
	case types.Float64:
		p.Kind, p.Bits = Float, 64
	default:
		return false
	}
	return true
}

func bits(k types.BasicKind) int {
	switch k {
	case types.Int8, types.Uint8:
		return 8
	case types.Int16, types.Uint16:
		return 16
	case types.Int32, types.Uint32:
		return 32
	}
	return 64
}

// receiver is the type name of the receiver of a method, through a
// pointer, or nil.
func receiver(fn *types.Func) *types.TypeName {
	if fn == nil {
		return nil
	}
	recv := fn.Signature().Recv()
	if recv == nil {
		return nil
	}
	t := recv.Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return n.Obj()
	}
	return nil
}

// joinPrefix puts the //netman:prefix of a controller before the path of a
// route: /users and /{id} are /users/{id}, and /users and / are /users.
func joinPrefix(prefix, path string) string {
	if path == "/" {
		return prefix
	}
	return prefix + path
}

// resolve adds the guards and middlewares of dirs, //netman:use directives.
func (a *analyzer) resolve(pkg *packages.Package, file *ast.File, dirs []directive, guards *[]Access, mws *[]Middleware) bool {
	ok := true
	for _, d := range dirs {
		for _, name := range d.args {
			guard, mw, found := a.use(pkg, file, name, d.pos)
			switch {
			case !found:
				ok = false
			case guard != nil:
				*guards = append(*guards, *guard)
			default:
				*mws = append(*mws, *mw)
			}
		}
	}
	return ok
}

// use finds what //netman:use names, in the package of the controller or as
// pkg.Name of a package that file imports: a guard (a module with Allow), or
// a middleware (a module with Wrap, or a function or variable of type
// func(http.Handler) http.Handler).
func (a *analyzer) use(pkg *packages.Package, file *ast.File, name string, at token.Position) (*Access, *Middleware, bool) {
	var obj types.Object
	if qual, typ, dotted := strings.Cut(name, "."); dotted {
		for _, imp := range file.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			dep := pkg.Imports[path]
			if dep == nil {
				continue
			}
			local := dep.Name
			if imp.Name != nil && imp.Name.Name != "_" {
				local = imp.Name.Name // a blank import, only for directives, keeps the name of the package
			}
			if local == qual {
				obj = dep.Types.Scope().Lookup(typ)
			}
		}
	} else {
		obj = pkg.Types.Scope().Lookup(name)
	}
	switch obj := obj.(type) {
	case *types.Func, *types.Var, *types.Const:
		if !wraps(obj.Type()) {
			a.diags.Report(diag.NotGuard, at, "%s is a %s of type %s; a middleware has type func(http.Handler) http.Handler", name, kindName(obj), a.typ(obj.Type()))
			return nil, nil, false
		}
		if !obj.Exported() && obj.Pkg() != a.out.Types {
			a.diags.Report(diag.Unexported, at, "the generated code cannot name %s, which is not exported", name)
			return nil, nil, false
		}
		return nil, &Middleware{Name: name, Func: obj}, true
	case *types.TypeName:
		if a.roots != nil {
			a.roots.addUse(obj.Type(), at)
			return &Access{}, nil, true
		}
		for _, t := range []types.Type{types.NewPointer(obj.Type()), obj.Type()} {
			m, found := a.modules[moduleKey(t)]
			if !found {
				continue
			}
			isGuard, isWrapper := allows(t), hasWrap(t)
			switch {
			case isGuard && isWrapper:
				a.diags.Report(diag.NotGuard, at, "%s has both Allow and Wrap: a type is a guard or a middleware, not both", name)
			case isGuard:
				return &Access{Method: m.Method, InScope: m.InScope}, nil, true
			case isWrapper && m.InScope:
				a.diags.Report(diag.ScopedWrapper, at, "middleware %s is scoped, but netman builds it once, with the router", name).
					Details = []string{"a middleware is a singleton: read what each request brings from the *http.Request in the handler that Wrap returns, not from fields", "with lifetime auto, it is scoped when it depends on a scoped module or on a value of the request (context.Context or *http.Request); newman -inspect shows why"}
			case isWrapper:
				return nil, &Middleware{Name: name, Module: &Access{Method: m.Method}}, true
			default:
				a.diags.Report(diag.NotGuard, at, "%s has no method Allow(ctx context.Context, r *http.Request) error, of a guard, nor Wrap(next http.Handler) http.Handler, of a middleware", name)
			}
			return nil, nil, false
		}
		a.diags.Report(diag.NotGuard, at, "%s is not a module of newman", name).
			Details = []string{`add a rule to newman.yaml, such as: structs: "*Guard", lifetime: auto (or "*Middleware")`}
		return nil, nil, false
	}
	a.diags.Report(diag.UnknownGuard, at, "//netman:use %s: nothing named %s in package %s or in a package that this file imports", name, name, pkg.Types.Name())
	return nil, nil, false
}

func kindName(obj types.Object) string {
	switch obj.(type) {
	case *types.Func:
		return "function"
	case *types.Const:
		return "constant"
	}
	return "variable"
}

// wraps reports whether t is func(http.Handler) http.Handler, or a type
// whose underlying type it is, as netman.Middleware. A generic function is
// not: the generated code names it without type arguments.
func wraps(t types.Type) bool {
	sig, ok := t.Underlying().(*types.Signature)
	return ok && sig.TypeParams().Len() == 0 && sig.Params().Len() == 1 && sig.Results().Len() == 1 && !sig.Variadic() &&
		isHandler(sig.Params().At(0).Type()) && isHandler(sig.Results().At(0).Type())
}

func isHandler(t types.Type) bool { return isNamed(t, "net/http", "Handler") }

// hasWrap reports whether t has the method of netman.Wrapper. It checks the
// shape, Wrap(http.Handler) http.Handler, not the interface: the package
// of t may not import netman, and the generated code calls Wrap on t.
func hasWrap(t types.Type) bool {
	sel := types.NewMethodSet(t).Lookup(nil, "Wrap")
	return sel != nil && wraps(sel.Type())
}

// allows reports whether t has the method of netman.Guard. As hasWrap, it
// checks the shape, Allow(context.Context, *http.Request) error.
func allows(t types.Type) bool {
	sel := types.NewMethodSet(t).Lookup(nil, "Allow")
	if sel == nil {
		return false
	}
	sig := sel.Type().(*types.Signature)
	if sig.Params().Len() != 2 || sig.Results().Len() != 1 {
		return false
	}
	req, isPtr := types.Unalias(sig.Params().At(1).Type()).(*types.Pointer)
	return isNamed(sig.Params().At(0).Type(), "context", "Context") &&
		isPtr && isNamed(req.Elem(), "net/http", "Request") && isError(sig.Results().At(0).Type())
}

// derived are the prefixes of what codegen declares for a route besides
// netman<Func>: netmanCall<Func> and netmanParams<Func>. TestGeneratedNames
// ties the list to the generated code.
var derived = []string{"Call", "Params"}

// nameFuncs gives each route a unique name for its generated functions:
// the controller and the handler, with the package before when two
// controllers share both, and a number after when that is not enough. A
// name is taken also when the two would share a derived name, as the
// controllers Users and CallUsers do: the netmanCall<Func> of one is the
// netman<Func> of the other. Only the names that codegen declares count,
// so that a name changes only where the generated code would not compile:
// ParamsUsers and Users keep theirs when the route of Users does not
// validate.
func (a *analyzer) nameFuncs() {
	count := make(map[string]int)
	for _, r := range a.routes {
		count[r.Type.Obj().Name()+r.Handler]++
	}
	used := make(map[string]*Route)
	// declares reports whether the route owner, which may be nil, declares
	// netman<prefix><Func>: every route has a netmanCall, and only one that
	// validates has a netmanParams, as codegen writes them.
	declares := func(owner *Route, prefix string) bool {
		return owner != nil && (prefix != "Params" || owner.Validate || owner.BodyValidate)
	}
	taken := func(r *Route, name string) bool {
		if used[name] != nil {
			return true
		}
		for _, prefix := range derived {
			if used[prefix+name] != nil && declares(r, prefix) {
				return true
			}
			if rest, ok := strings.CutPrefix(name, prefix); ok && declares(used[rest], prefix) {
				return true
			}
		}
		return false
	}
	for _, r := range a.routes {
		name := upper(r.Type.Obj().Name()) + r.Handler
		if count[r.Type.Obj().Name()+r.Handler] > 1 {
			name = upper(r.Type.Obj().Pkg().Name()) + name
		}
		base := name
		for i := 2; taken(r, name); i++ {
			name = base + strconv.Itoa(i)
		}
		used[name] = r
		r.Func = name
	}
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
