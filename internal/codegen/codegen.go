// Package codegen writes netman_gen.go: the init function that registers
// the application, which main runs with netman.Run(), the router and one
// function per route that opens a scope of newman, runs the guards, reads
// and validates the request, calls the handler and writes the response.
package codegen

import (
	"bytes"
	"errors"
	"fmt"
	"go/format"
	"go/scanner"
	"go/types"
	nethttp "net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gucodero/netman/internal/analysis"
)

// locals are the names that the functions of the generated code declare,
// which an import must not take: a variable with the name of a package
// hides it. Those that end in a number are in numbered. A test of gen fails
// when a generated file declares one that is not here.
var locals = []string{"w", "r", "s", "in", "out", "err", "c", "q", "v", "vs", "x", "b", "n", "f", "errs", "mux", "code", "ck", "cfg", "h"}

// clientLocals are those of netman_gen_test.go, besides locals.
var clientLocals = []string{"req", "rec", "path", "p", "k", "T"}

// numbered matches the variables that the generated code numbers: the
// modules of NetmanConfig (p0), the middlewares (mw0) and the guards (g0).
var numbered = regexp.MustCompile(`^(p|mw|g)[0-9]+$`)

// IsLocal reports whether a function of netman_gen.go or, with client, of
// netman_gen_test.go may declare name: the names that no import takes.
func IsLocal(name string, client bool) bool {
	return slices.Contains(locals, name) || numbered.MatchString(name) || client && slices.Contains(clientLocals, name)
}

// Error is a failure to generate a file. It is a bug in netman, not a
// problem in the application: gen reports it as NT901.
type Error struct {
	// File is the name of the file that was being generated.
	File string
	// Line and Column are where go/format rejects the source, which is not
	// written anywhere; 0 for another failure.
	Line, Column int
	Message      string
	// Details are the lines of the source around that position, to see
	// what the template wrote.
	Details []string
}

func (e *Error) Error() string {
	at := e.File
	if e.Line > 0 {
		at += fmt.Sprintf(":%d:%d", e.Line, e.Column)
	}
	return strings.Join(append([]string{"netman: " + at + ": " + e.Message}, e.Details...), "\n\t")
}

// Generate returns the source of netman_gen.go for prog. reserved are the
// names that the tests of the output package declare, which are compiled
// with it: like those of the package, no import takes them. The error is an
// *Error.
func Generate(prog *analysis.Program, spec []byte, reserved []string) ([]byte, error) {
	g := newGenerator(prog, locals, reserved)
	g.register()
	g.serve()
	g.config()
	g.router()
	for _, r := range prog.Routes {
		g.route(r)
	}
	if prog.API.OpenAPI != "" {
		g.openapi(spec)
	}
	return g.source(analysis.Filename)
}

// source returns the file name with what g wrote: the header, the package
// clause, the imports and the declarations, formatted.
func (g *generator) source(name string) ([]byte, error) {
	if g.err != nil {
		return nil, &Error{File: name, Message: g.err.Error()}
	}
	var src bytes.Buffer
	src.WriteString(analysis.Header + "\n\n")
	fmt.Fprintf(&src, "package %s\n\n", g.prog.Out.Name())
	g.writeImports(&src)
	src.Write(g.buf.Bytes())
	return formatted(name, src.Bytes())
}

// formatted formats the source of the generated file name. A failure is a
// bug in a template, and the source is not written anywhere: the error has
// the lines around the position, to see what the template wrote.
func formatted(name string, src []byte) ([]byte, error) {
	out, err := format.Source(src)
	if err == nil {
		return out, nil
	}
	e := &Error{File: name, Message: "netman generated code that cannot be formatted: " + err.Error()}
	var list scanner.ErrorList
	if errors.As(err, &list) && len(list) > 0 {
		e.Line, e.Column = list[0].Pos.Line, list[0].Pos.Column
		e.Message = "netman generated code that cannot be formatted: " + list[0].Msg
		lines := strings.Split(strings.TrimSuffix(string(src), "\n"), "\n")
		for n := max(e.Line-excerptLines, 1); n <= min(e.Line+excerptLines, len(lines)); n++ {
			mark := " "
			if n == e.Line {
				mark = ">"
			}
			e.Details = append(e.Details, fmt.Sprintf("%s %4d\t%s", mark, n, lines[n-1]))
		}
	}
	return nil, e
}

// excerptLines are the lines of the source that an error of formatted shows
// before and after the one of the error.
const excerptLines = 5

// writeImports writes the import declaration of the packages that g used.
func (g *generator) writeImports(src *bytes.Buffer) {
	if len(g.imports) > 0 {
		src.WriteString("import (\n")
		std := true
		for _, path := range g.imports {
			if std && !isStd(path) {
				std = false
				src.WriteString("\n")
			}
			name := g.names[path]
			if name == pathBase(path) {
				fmt.Fprintf(src, "\t%q\n", path)
			} else {
				fmt.Fprintf(src, "\t%s %q\n", name, path)
			}
		}
		src.WriteString(")\n\n")
	}
}

type generator struct {
	prog    *analysis.Program
	buf     bytes.Buffer
	imports []string // paths, in order of use
	// usesText says that the client needs netmanText.
	usesText bool
	names    map[string]string // path → local name
	taken    map[string]bool
	// err is the first failure of a template: a value of the analysis that
	// it does not handle. source returns it instead of the file.
	err error
}

// failf records that a template cannot write what the analysis gave it,
// which is a bug in netman: generating half of it would compile, and serve
// a request read wrong.
func (g *generator) failf(format string, args ...any) {
	if g.err == nil {
		g.err = fmt.Errorf("netman could not generate the code: "+format, args...)
	}
}

// newGenerator returns a generator whose imports do not take the names of
// the variables of the generated code, of the output package or of its
// tests.
func newGenerator(prog *analysis.Program, lists ...[]string) *generator {
	g := &generator{prog: prog, names: make(map[string]string), taken: make(map[string]bool)}
	for _, n := range slices.Concat(append(lists, prog.Out.Scope().Names())...) {
		g.taken[n] = true
	}
	return g
}

func (g *generator) printf(format string, args ...any) { fmt.Fprintf(&g.buf, format, args...) }

// pkg returns the local name of the package at path, importing it.
func (g *generator) pkg(path, name string) string {
	if n, ok := g.names[path]; ok {
		return n
	}
	if numbered.MatchString(name) {
		name += "pkg" // p0 with another number is still one of numbered
	}
	local := name
	for i := 2; g.taken[local]; i++ {
		local = name + strconv.Itoa(i)
	}
	g.taken[local] = true
	g.names[path] = local
	g.imports = append(g.imports, path)
	slices.SortFunc(g.imports, func(a, b string) int {
		if isStd(a) != isStd(b) {
			if isStd(a) {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	return local
}

// isStd reports whether path is of the standard library: its first element
// has no dot.
func isStd(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

func pathBase(path string) string { return path[strings.LastIndexByte(path, '/')+1:] }

// typ writes t as the output package names it.
func (g *generator) typ(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string {
		if p == g.prog.Out {
			return ""
		}
		return g.pkg(p.Path(), p.Name())
	})
}

// register writes the init function that registers the application, which
// main runs with netman.Run(). Only in a package main: Go has one per
// binary, and netman.Register panics when it is called twice. An output
// package that is not main, the one of NewmanScope in a library, gets serve
// alone, as before netman.Run.
func (g *generator) register() {
	if g.prog.Out.Name() != "main" {
		return
	}
	netman := g.pkg("github.com/gucodero/netman", "netman")
	g.printf(`// init registers the application: main runs it with netman.Run().
func init() {
	%[1]s.Register(%[1]s.App{Start: newmanStart, Close: newmanClose, Config: netmanConfig, Router: netmanRouter})
}

`, netman)
}

// serve writes serve, which is deprecated: its Deprecated paragraph says
// what replaces it, which in a package that is not main, without init, is
// to move the application to main, as NT011 says there.
func (g *generator) serve() {
	netman, slog := g.pkg("github.com/gucodero/netman", "netman"), g.pkg("log/slog", "slog")
	deprecated := "main calls netman.Run(), which serves what init registers."
	if g.prog.Out.Name() != "main" {
		deprecated = "move NewmanScope, NetmanConfig and the directives of the API to\n// the package main, which calls netman.Run()."
	}
	g.printf(`// serve runs the application: it builds the eager singletons of newman,
// configures the server, serves the routes until the process gets SIGINT
// or SIGTERM, and closes the singletons. It returns the exit status.
//
// Deprecated: %[3]s
func serve() int {
	if err := newmanStart(); err != nil {
		%[2]s.Error("netman: starting the application", "err", err)
		if err := newmanClose(); err != nil {
			%[2]s.Error("netman: closing the application", "err", err)
		}
		return 1
	}
	cfg, err := netmanConfig()
	if err != nil {
		%[2]s.Error("netman: configuring the server", "err", err)
		if err := newmanClose(); err != nil {
			%[2]s.Error("netman: closing the application", "err", err)
		}
		return 1
	}
	h, err := netmanRouter()
	if err != nil {
		%[2]s.Error("netman: building the router", "err", err)
		if err := newmanClose(); err != nil {
			%[2]s.Error("netman: closing the application", "err", err)
		}
		return 1
	}
	code := %[1]s.Main(cfg, h)
	if err := newmanClose(); err != nil {
		%[2]s.Error("netman: closing the application", "err", err)
		code = 1
	}
	return code
}

`, netman, slog, deprecated)
}

// config writes netmanConfig, which calls NetmanConfig if the application
// declares it.
func (g *generator) config() {
	netman := g.pkg("github.com/gucodero/netman", "netman")
	c := g.prog.Config
	if c == nil {
		g.printf("// netmanConfig is the configuration of the server: the defaults of\n// netman.Config, since the application declares no NetmanConfig.\n")
		g.printf("func netmanConfig() (%[1]s.Config, error) {\nreturn %[1]s.Config{}, nil\n}\n\n", netman)
		return
	}
	g.printf("// netmanConfig is the configuration of the server: it calls NetmanConfig\n// with its modules.\n")
	g.printf("func netmanConfig() (%s.Config, error) {\n", netman)
	var args []string
	for i, p := range c.Params {
		v := "p" + strconv.Itoa(i)
		args = append(args, v)
		g.printf("%s, err := newmanInstance.%s()\nif err != nil {\nreturn %s.Config{}, err\n}\n", v, p.Method, netman)
	}
	call := analysis.ConfigName + "(" + strings.Join(args, ", ") + ")"
	if c.Err {
		g.printf("return %s\n}\n\n", call)
	} else {
		g.printf("return %s, nil\n}\n\n", call)
	}
}

func (g *generator) router() {
	http, netman := g.pkg("net/http", "http"), g.pkg("github.com/gucodero/netman", "netman")
	g.printf(`// netmanHandler routes each request to its handler. Tests can serve it
// with net/http/httptest, wrapped by netman.Handler as netman.Run does. If
// a middleware cannot be built, every request is a 500 with the error in
// the log; netman.Run uses netmanRouter, and does not start.
func netmanHandler() %[1]s.Handler {
	h, err := netmanRouter()
	if err != nil {
		return %[1]s.HandlerFunc(func(w %[1]s.ResponseWriter, r *%[1]s.Request) { %[2]s.WriteError(w, r, err) })
	}
	return h
}

`, http, netman)
	g.printf("// netmanRouter builds the middlewares, once, and routes each request to\n// its handler through them.\n")
	g.printf("func netmanRouter() (%s.Handler, error) {\n", http)
	g.printf("mux := %s.NewServeMux()\n", http)
	vars := make(map[string]string) // by method of newmanInstance
	for _, r := range g.prog.Routes {
		for _, m := range r.Middlewares {
			if m.Module == nil || vars[m.Module.Method] != "" {
				continue
			}
			v := "mw" + strconv.Itoa(len(vars))
			vars[m.Module.Method] = v
			fmt := g.pkg("fmt", "fmt")
			g.printf("%s, err := newmanInstance.%s()\nif err != nil {\nreturn nil, %s.Errorf(\"middleware %s: %%w\", err)\n}\n", v, m.Module.Method, fmt, m.Name)
		}
	}
	for _, r := range g.prog.Routes {
		if len(r.Middlewares) == 0 {
			g.printf("mux.HandleFunc(%q, netman%s)\n", r.Method+" "+r.Pattern, r.Func)
			continue
		}
		h := http + ".HandlerFunc(netman" + r.Func + ")"
		for i := len(r.Middlewares) - 1; i >= 0; i-- {
			m := r.Middlewares[i]
			if m.Module != nil {
				h = vars[m.Module.Method] + ".Wrap(" + h + ")"
			} else {
				h = g.object(m.Func) + "(" + h + ")"
			}
		}
		g.printf("mux.Handle(%q, %s)\n", r.Method+" "+r.Pattern, h)
	}
	if p := g.prog.API.OpenAPI; p != "" {
		g.printf("mux.HandleFunc(%q, netmanOpenAPI)\n", "GET "+p)
	}
	g.printf("return mux, nil\n}\n\n")
}

// openapi writes the handler of //netman:openapi, with openapi.json in a
// constant.
func (g *generator) openapi(spec []byte) {
	http, io := g.pkg("net/http", "http"), g.pkg("io", "io")
	g.printf(`// netmanOpenAPI serves openapi.json, the description of the API, for
// //netman:openapi.
func netmanOpenAPI(w %[1]s.ResponseWriter, r *%[1]s.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = %[2]s.WriteString(w, netmanOpenAPISpec)
}

// netmanOpenAPISpec is openapi.json.
const netmanOpenAPISpec = %[3]s

`, http, io, strconv.Quote(string(spec)))
}

// object names a package-level function or variable from the output
// package.
func (g *generator) object(obj types.Object) string {
	if obj.Pkg() == g.prog.Out {
		return obj.Name()
	}
	return g.pkg(obj.Pkg().Path(), obj.Pkg().Name()) + "." + obj.Name()
}

// access is the expression that gets a module. newmanInstance.<method>(),
// s.<method>() on the scope of newmanBeginScope, and the newmanStart and
// newmanClose of init and serve, are what newman documents of its
// generated code (Program and Module.Method in its gen/describe.go): the
// versions of newman that an application may use keep them.
func access(a analysis.Access) string {
	if a.InScope {
		return "s." + a.Method + "()"
	}
	return "newmanInstance." + a.Method + "()"
}

func (g *generator) route(r *analysis.Route) {
	http, netman := g.pkg("net/http", "http"), g.pkg("github.com/gucodero/netman", "netman")
	// The name of the handler goes in a comment only: g.typ would import
	// its package, which the code may not use.
	handler := types.TypeString(r.Type, func(p *types.Package) string {
		if p == g.prog.Out {
			return ""
		}
		return p.Name()
	}) + "." + r.Handler
	g.printf("// netman%s serves %s %s with %s.\n", r.Func, r.Method, r.Pattern, handler)
	g.printf("func netman%s(w %s.ResponseWriter, r *%s.Request) {\n", r.Func, http, http)
	g.printf("s := newmanBeginScope(r.Context(), r)\n")
	g.printf("out, err := netmanCall%s(r, s)\n", r.Func)
	g.printf("if err = s.End(err); err != nil {\n%s.WriteError(w, r, err)\nreturn\n}\n", netman)
	if r.Status == nethttp.StatusNoContent {
		g.printf("_ = out\nw.WriteHeader(%s.StatusNoContent)\n}\n\n", http)
	} else {
		g.printf("%s.Respond(w, r, %s, out)\n}\n\n", netman, statusExpr(http, r.Status))
	}

	g.printf("// netmanCall%s runs %s %s in the scope s.\n", r.Func, r.Method, r.Pattern)
	g.printf("func netmanCall%s(r *%s.Request, s *newmanScope) (out %s, err error) {\n", r.Func, http, g.typ(r.Out))
	for i, a := range r.Guards {
		g.printf("g%d, err := %s\nif err != nil {\nreturn out, err\n}\n", i, access(a))
		g.printf("if err := g%d.Allow(r.Context(), r); err != nil {\nreturn out, err\n}\n", i)
	}
	g.printf("var in %s\n", g.typ(r.In))
	g.params(r)
	if r.Body != nil {
		g.printf("if err := %s.DecodeJSON(r, &in.%s); err != nil {\nreturn out, err\n}\n", netman, r.Body.Name)
	}
	switch {
	case r.Validate:
		g.printf("if err := in.Validate(); err != nil {\nreturn out, %s.Invalid(err, netmanParams%s)\n}\n", netman, r.Func)
	case r.BodyValidate:
		tagman := g.pkg("github.com/gucodero/tagman", "tagman")
		g.printf("if err := in.%s.Validate(); err != nil {\n", r.Body.Name)
		g.printf("var errs %s.Errors\nerrs.Nested(%s.Path{%s.Field(%q)}, err)\n", tagman, tagman, tagman, r.Body.JSON)
		g.printf("return out, %s.Invalid(errs.Err(), netmanParams%s)\n}\n", netman, r.Func)
	}
	g.printf("c, err := %s\nif err != nil {\nreturn out, err\n}\n", access(r.Controller))
	g.printf("return c.%s(r.Context(), in)\n}\n\n", r.Handler)

	if r.Validate || r.BodyValidate {
		g.printf("// netmanParams%s places the errors of validation in the request.\n", r.Func)
		g.printf("var netmanParams%s = []%s.Param{\n", r.Func, netman)
		for _, p := range r.Params {
			g.printf("{Field: %q, In: %q, Name: %q},\n", p.JSON, p.In, p.Key)
		}
		if r.Body != nil {
			g.printf("{Field: %q, In: \"body\"},\n", r.Body.JSON)
		}
		g.printf("}\n\n")
	}
}

func statusExpr(pkg string, status int) string {
	names := map[int]string{200: "StatusOK", 201: "StatusCreated", 202: "StatusAccepted"}
	if n, ok := names[status]; ok {
		return pkg + "." + n
	}
	return strconv.Itoa(status)
}

// params writes the reading of the parameters of r into in.
func (g *generator) params(r *analysis.Route) {
	query := false
	for _, p := range r.Params {
		if p.In == "query" && !query {
			g.printf("q := r.URL.Query()\n")
			query = true
		}
		target := "in." + p.Name
		switch {
		case p.Slice:
			src := "q[" + strconv.Quote(p.Key) + "]"
			if p.In == "header" {
				src = "r.Header.Values(" + strconv.Quote(p.Key) + ")"
			}
			g.printf("for _, v := range %s {\n", src)
			if b, ok := p.Elem.(*types.Basic); ok && b.Kind() == types.String {
				g.printf("%s = append(%s, v)\n}\n", target, target)
				break
			}
			g.printf("var x %s\n", g.typ(p.Elem))
			g.parse("x", p, "v")
			g.printf("%s = append(%s, x)\n}\n", target, target)
		case p.In == "path":
			g.printf("{\nv := r.PathValue(%q)\n", p.Key)
			g.parse(target, p, "v")
			g.printf("}\n")
		case p.In == "query":
			g.printf("if q.Has(%q) {\nv := q.Get(%q)\n", p.Key, p.Key)
			g.parse(target, p, "v")
			g.printf("}\n")
		case p.In == "header":
			g.printf("if vs := r.Header.Values(%q); len(vs) > 0 {\nv := vs[0]\n", p.Key)
			g.parse(target, p, "v")
			g.printf("}\n")
		case p.In == "cookie":
			g.printf("if ck, err := r.Cookie(%q); err == nil {\nv := ck.Value\n", p.Key)
			g.parse(target, p, "v")
			g.printf("}\n")
		default:
			g.failf("the field %s is read from %q, and params of internal/codegen has no case for it", p.Name, p.In)
		}
	}
}

// parse writes target = the value of the text in variable v, read as p
// says, returning a 400 if it cannot be read.
func (g *generator) parse(target string, p analysis.Param, v string) {
	netman := g.pkg("github.com/gucodero/netman", "netman")
	bad := func(want string) string {
		return fmt.Sprintf("return out, %s.BadParam(%q, %q, %q)", netman, p.In, p.Key, want)
	}
	conv := func(expr string) string { // expr converted to the type of target
		if b, ok := p.Elem.(*types.Basic); ok && (b.Kind() == types.Int64 || b.Kind() == types.Uint64 || b.Kind() == types.Float64 || b.Kind() == types.Bool) {
			return expr
		}
		return g.typ(p.Elem) + "(" + expr + ")"
	}
	switch p.Kind {
	case analysis.String:
		if b, ok := p.Elem.(*types.Basic); ok && b.Kind() == types.String {
			g.printf("%s = %s\n", target, v)
		} else {
			g.printf("%s = %s(%s)\n", target, g.typ(p.Elem), v)
		}
	case analysis.Text:
		g.printf("if err := %s.UnmarshalText([]byte(%s)); err != nil {\n%s\n}\n", target, v, bad("is not valid"))
	case analysis.Bool:
		strconv := g.pkg("strconv", "strconv")
		g.printf("b, err := %s.ParseBool(%s)\nif err != nil {\n%s\n}\n%s = %s\n", strconv, v, bad("must be true or false"), target, conv("b"))
	case analysis.Int:
		strconv := g.pkg("strconv", "strconv")
		g.printf("n, err := %s.ParseInt(%s, 10, %d)\nif err != nil {\n%s\n}\n%s = %s\n", strconv, v, p.Bits, bad(intWant(p.Bits, false)), target, conv("n"))
	case analysis.Uint:
		strconv := g.pkg("strconv", "strconv")
		g.printf("n, err := %s.ParseUint(%s, 10, %d)\nif err != nil {\n%s\n}\n%s = %s\n", strconv, v, p.Bits, bad(intWant(p.Bits, true)), target, conv("n"))
	case analysis.Float:
		strconv := g.pkg("strconv", "strconv")
		g.printf("f, err := %s.ParseFloat(%s, %d)\nif err != nil {\n%s\n}\n%s = %s\n", strconv, v, p.Bits, bad("must be a number"), target, conv("f"))
	default:
		g.failf("the field %s has the kind %d, and parse of internal/codegen has no case for it", p.Name, p.Kind)
	}
}

func intWant(bits int, unsigned bool) string {
	switch {
	case unsigned && bits != 0 && bits != 64:
		return fmt.Sprintf("must be an integer from 0 to %d", uint64(1)<<bits-1)
	case unsigned:
		return "must be an integer from 0"
	case bits != 0 && bits != 64:
		return fmt.Sprintf("must be an integer from %d to %d", -(int64(1) << (bits - 1)), int64(1)<<(bits-1)-1)
	}
	return "must be an integer"
}
