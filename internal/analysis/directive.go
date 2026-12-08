package analysis

import (
	"go/ast"
	"go/token"
	"strings"

	"github.com/gucodero/netman/internal/diag"
)

// place is where a directive goes: the doc comment of a method of a
// controller, of the type of a controller or of the package of main.
type place int

const (
	onMethod place = 1 << iota
	onType
	onMain
)

// vocabulary is every directive of netman and where it goes. The passes
// that read directives accept only those that it puts in their place, and
// the messages take their lists from it: to add a directive, add it here and
// to the pass that reads it.
var vocabulary = []struct {
	name  string
	place place
	// verb is the method of HTTP of a directive of route.
	verb string
}{
	{"get", onMethod, "GET"},
	{"post", onMethod, "POST"},
	{"put", onMethod, "PUT"},
	{"patch", onMethod, "PATCH"},
	{"delete", onMethod, "DELETE"},
	{"status", onMethod, ""},
	{"use", onMethod | onType, ""},
	{"prefix", onType, ""},
	{"title", onMain, ""},
	{"version", onMain, ""},
	{"openapi", onMain, ""},
	{"mcp", onMethod | onType | onMain, ""},
	{"tool", onMethod, ""},
	{"resource", onMethod, ""},
	{"prompt", onMethod, ""},
}

// places names each place, for the messages.
var places = []struct {
	place place
	name  string
}{
	{onMethod, "a method of a controller"},
	{onType, "the type of a controller"},
	{onMain, "the package of main"},
}

// goes reports whether netman has the directive name and it goes at p.
func goes(name string, p place) bool {
	for _, v := range vocabulary {
		if v.name == name {
			return v.place&p != 0
		}
	}
	return false
}

// httpMethod returns the method of HTTP of a directive of route, or "".
func httpMethod(name string) string {
	for _, v := range vocabulary {
		if v.name == name {
			return v.verb
		}
	}
	return ""
}

// routeNames lists the directives of route: get, post, put, patch or delete.
func routeNames() string {
	var names []string
	for _, v := range vocabulary {
		if v.verb != "" {
			names = append(names, v.name)
		}
	}
	return list(names, "or")
}

// list writes items as "a, b and c", with word before the last one.
func list(items []string, word string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " " + word + " " + items[len(items)-1]
}

// misplaced reports a directive that does not go where it is: one that
// netman does not have, or one that goes elsewhere. here names what the
// comment documents, or is "" for a comment that documents nothing that
// takes directives.
func (a *analyzer) misplaced(d directive, here string) {
	if mcpOperation(d.name) {
		a.mcpReceiver(d)
		return
	}
	if d.name == "mcp" {
		a.diags.Report(diag.BadMCPDirective, d.pos, "//netman:mcp goes on the output package, a controller or a route method")
		return
	}
	var all []string
	for _, v := range vocabulary {
		all = append(all, v.name)
		if v.name != d.name {
			continue
		}
		var where []string
		for _, p := range places {
			if v.place&p.place != 0 {
				where = append(where, p.name)
			}
		}
		msg := "//netman:%s goes in the doc comment of %s"
		if here != "" {
			msg += ", not of " + here
		}
		a.diags.Report(diag.BadDirective, d.pos, msg, d.name, list(where, "or"))
		return
	}
	a.diags.Report(diag.BadDirective, d.pos, "unknown directive //netman:%s; netman has %s", d.name, list(all, "and"))
}

// unread reports a directive that the vocabulary puts at here, where no
// pass reads it: a bug of netman.
func (a *analyzer) unread(d directive, here string) {
	a.diags.Report(diag.Internal, d.pos, "the vocabulary of netman has //netman:%s for %s, and nothing reads it there", d.name, here)
}

// useArgs checks that a //netman:use names something.
func (a *analyzer) useArgs(d directive) bool {
	if len(d.args) == 0 {
		a.diags.Report(diag.BadDirective, d.pos, "//netman:use takes guards and middlewares, as in //netman:use AuthGuard Gzip")
		return false
	}
	return true
}

type directive struct {
	name string
	args []string
	pos  token.Position
}

func directives(fset *token.FileSet, cg *ast.CommentGroup) []directive {
	var out []directive
	for _, c := range cg.List {
		text, ok := strings.CutPrefix(c.Text, Directive)
		if !ok {
			continue
		}
		f := strings.Fields(text)
		if len(f) == 0 {
			f = []string{""}
		}
		out = append(out, directive{name: f[0], args: f[1:], pos: fset.Position(c.Pos())})
	}
	return out
}
