package codegen

import (
	"bytes"
	"fmt"
	"go/format"
	"go/types"
	"regexp"
	"strconv"
	"strings"

	"github.com/gucodero/netman/internal/analysis"
)

// TestFilename is the name of the file with the client of the tests.
const TestFilename = "netman_gen_test.go"

// GenerateClient returns the source of netman_gen_test.go: netmanClient,
// with a method per route that calls it in memory.
func GenerateClient(prog *analysis.Program) ([]byte, error) {
	g := &generator{prog: prog, names: make(map[string]string), taken: make(map[string]bool)}
	for _, n := range append(locals, "req", "rec", "body", "path", "p", "e") {
		g.taken[n] = true
	}
	for _, n := range prog.Out.Scope().Names() {
		g.taken[n] = true
	}
	g.client()
	for _, r := range prog.Routes {
		g.clientMethod(r)
	}
	if g.usesText {
		g.textHelper()
	}
	var src bytes.Buffer
	src.WriteString(analysis.Header + "\n\n")
	fmt.Fprintf(&src, "package %s\n\n", prog.Out.Name())
	g.writeImports(&src)
	src.Write(g.buf.Bytes())
	out, err := format.Source(src.Bytes())
	if err != nil {
		return src.Bytes(), fmt.Errorf("netman: formatting generated code: %w", err)
	}
	return out, nil
}

func (g *generator) client() {
	http, netman := g.pkg("net/http", "http"), g.pkg("github.com/gucodero/netman", "netman")
	slog, httptest := g.pkg("log/slog", "slog"), g.pkg("net/http/httptest", "httptest")
	json, bytes := g.pkg("encoding/json", "json"), g.pkg("bytes", "bytes")
	g.printf(`// netmanClient calls the routes of the application in memory, through the
// router of serve and netman.Handler, with the modules that newmanReplace
// replaced. Each method takes the request of its route and returns its
// response, or a *netman.Problem as the error when the status is an error.
type netmanClient struct {
	// Header goes in every request, as an Authorization.
	Header %[1]s.Header
	h      %[1]s.Handler
}

// newNetmanClient returns a client with the configuration of the server
// (its middlewares and body limit), except that requests are not logged.
// It panics if the server cannot be configured or a middleware cannot be
// built.
func newNetmanClient() *netmanClient {
	cfg, err := netmanConfig()
	if err != nil {
		panic("netman: configuring the server: " + err.Error())
	}
	cfg.Logger = %[3]s.New(%[3]s.DiscardHandler)
	h, err := netmanRouter()
	if err != nil {
		panic("netman: building the router: " + err.Error())
	}
	return &netmanClient{
		Header: %[1]s.Header{},
		h:      %[2]s.Handler(cfg, h),
	}
}

// netmanDo serves req and decodes the response into out, or into a problem.
func netmanDo[T any](c *netmanClient, req *%[1]s.Request) (out T, err error) {
	for k, vs := range c.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	rec := %[4]s.NewRecorder()
	c.h.ServeHTTP(rec, req)
	if rec.Code >= 400 {
		p := &%[2]s.Problem{}
		if err := %[5]s.Unmarshal(rec.Body.Bytes(), p); err != nil || p.Status == 0 {
			p = &%[2]s.Problem{Status: rec.Code, Detail: rec.Body.String()}
		}
		return out, p
	}
	if rec.Code == %[1]s.StatusNoContent {
		return out, nil
	}
	if err := %[5]s.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		return out, err
	}
	return out, nil
}

// netmanBody encodes the body of a request as JSON.
func netmanBody(v any) *%[6]s.Reader {
	b, err := %[5]s.Marshal(v)
	if err != nil {
		panic("netman: encoding the body of a request: " + err.Error())
	}
	return %[6]s.NewReader(b)
}

`, http, netman, slog, httptest, json, bytes)
}

var segment = regexp.MustCompile(`\{([^{}]*)\}`)

func (g *generator) clientMethod(r *analysis.Route) {
	url := func() string { return g.pkg("net/url", "url") }
	httptest := g.pkg("net/http/httptest", "httptest")
	g.printf("// %s calls %s %s.\n", r.Func, r.Method, r.Pattern)
	g.printf("func (c *netmanClient) %s(in %s) (%s, error) {\n", r.Func, g.typ(r.In), g.typ(r.Out))
	params := make(map[string]analysis.Param)
	for _, p := range r.Params {
		if p.In == "path" {
			params[p.Key] = p
		}
	}
	// The path, with each wildcard replaced by its field.
	var parts []string
	last := 0
	for _, loc := range segment.FindAllStringSubmatchIndex(r.Pattern, -1) {
		if loc[0] > last {
			parts = append(parts, strconv.Quote(r.Pattern[last:loc[0]]))
		}
		name := r.Pattern[loc[2]:loc[3]]
		last = loc[1]
		if name == "$" {
			continue
		}
		many := strings.HasSuffix(name, "...")
		p := params[strings.TrimSuffix(name, "...")]
		v := g.text(p, "in."+p.Name)
		if many {
			strings := g.pkg("strings", "strings")
			parts = append(parts, fmt.Sprintf("%s.ReplaceAll(%s.PathEscape(%s), \"%%2F\", \"/\")", strings, url(), v))
		} else {
			parts = append(parts, fmt.Sprintf("%s.PathEscape(%s)", url(), v))
		}
	}
	if last < len(r.Pattern) {
		parts = append(parts, strconv.Quote(r.Pattern[last:]))
	}
	g.printf("path := %s\n", strings.Join(parts, " + "))
	hasQuery := false
	for _, p := range r.Params {
		if p.In == "query" {
			hasQuery = true
		}
	}
	if hasQuery {
		g.printf("q := %s.Values{}\n", url())
		for _, p := range r.Params {
			if p.In == "query" {
				g.add(p, func(v string) string { return fmt.Sprintf("q.Add(%q, %s)", p.Key, v) })
			}
		}
		g.printf("if len(q) > 0 {\npath += \"?\" + q.Encode()\n}\n")
	}
	if r.Body != nil {
		g.printf("req := %s.NewRequest(%q, path, netmanBody(in.%s))\n", httptest, r.Method, r.Body.Name)
		g.printf("req.Header.Set(\"Content-Type\", \"application/json\")\n")
	} else {
		g.printf("req := %s.NewRequest(%q, path, nil)\n", httptest, r.Method)
	}
	for _, p := range r.Params {
		switch p.In {
		case "header":
			g.add(p, func(v string) string { return fmt.Sprintf("req.Header.Add(%q, %s)", p.Key, v) })
		case "cookie":
			g.add(p, func(v string) string {
				return fmt.Sprintf("req.AddCookie(&%s.Cookie{Name: %q, Value: %s})", g.pkg("net/http", "http"), p.Key, v)
			})
		}
	}
	g.printf("return netmanDo[%s](c, req)\n}\n\n", g.typ(r.Out))
}

// add writes the statement that put returns for the value of p, or for
// each element of a slice; a zero value is not sent.
func (g *generator) add(p analysis.Param, put func(v string) string) {
	target := "in." + p.Name
	if p.Slice {
		g.printf("for _, x := range %s {\n%s\n}\n", target, put(g.text(p, "x")))
		return
	}
	switch {
	case p.Kind == analysis.Bool:
		g.printf("if %s {\n%s\n}\n", target, put(g.text(p, target)))
		return
	case p.Kind == analysis.String:
		g.printf("if %s != \"\" {\n%s\n}\n", target, put(g.text(p, target)))
		return
	case p.Kind != analysis.Text:
		g.printf("if %s != 0 {\n%s\n}\n", target, put(g.text(p, target)))
		return
	case types.Comparable(p.Type):
		g.printf("if %s != *new(%s) {\n%s\n}\n", target, g.typ(p.Type), put(g.text(p, target)))
		return
	}
	g.printf("%s\n", put(g.text(p, target)))
}

// text is the expression that writes v, a value of a parameter like p, as
// netman reads it.
func (g *generator) text(p analysis.Param, v string) string {
	strconv := func() string { return g.pkg("strconv", "strconv") }
	switch p.Kind {
	case analysis.String:
		return "string(" + v + ")"
	case analysis.Bool:
		return strconv() + ".FormatBool(bool(" + v + "))"
	case analysis.Int:
		return strconv() + ".FormatInt(int64(" + v + "), 10)"
	case analysis.Uint:
		return strconv() + ".FormatUint(uint64(" + v + "), 10)"
	case analysis.Float:
		return fmt.Sprintf("%s.FormatFloat(float64(%s), 'g', -1, %d)", strconv(), v, p.Bits)
	}
	switch hasMarshalText(p.Elem) {
	case "value":
		g.usesText = true
		return "netmanText(" + v + ")"
	case "pointer":
		g.usesText = true
		return "netmanText(&" + v + ")"
	}
	return g.pkg("fmt", "fmt") + ".Sprint(" + v + ")"
}

// hasMarshalText says whether t has MarshalText on its "value", only on a
// "pointer", or "" if not.
func hasMarshalText(t types.Type) string {
	if types.NewMethodSet(t).Lookup(nil, "MarshalText") != nil {
		return "value"
	}
	if types.NewMethodSet(types.NewPointer(t)).Lookup(nil, "MarshalText") != nil {
		return "pointer"
	}
	return ""
}

// textHelper writes netmanText, for the parameters with MarshalText.
func (g *generator) textHelper() {
	encoding := g.pkg("encoding", "encoding")
	g.printf(`// netmanText writes a parameter with its MarshalText.
func netmanText(v %s.TextMarshaler) string {
	b, err := v.MarshalText()
	if err != nil {
		panic("netman: writing a parameter: " + err.Error())
	}
	return string(b)
}

`, encoding)
}
