// Package entry discovers the application entry point without type checking.
package entry

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	newman "github.com/gucodero/newman/gen"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/diag"
)

// Load lists the active Go files. Callers can request additional package metadata.
func Load(ctx context.Context, dir, tags string, mode packages.LoadMode, overlay map[string][]byte, patterns []string) ([]*packages.Package, error) {
	return packages.Load(&packages.Config{
		Context:    ctx,
		Mode:       packages.NeedName | packages.NeedFiles | mode,
		Dir:        dir,
		BuildFlags: []string{tags},
		Overlay:    overlay,
	}, patterns...)
}

// runtimePath is the import path of the runtime, whose Run marks the
// output package.
const runtimePath = "github.com/gucodero/netman"

// Select finds the output package among roots, the packages of the
// patterns, and the NewmanScope of the application, with the parser alone:
// the output package is the package main that calls netman.Run. Without
// exactly one such package, it reports NT012. A NewmanScope of the
// application is NT010, or NT013 if it is outside the selected package.
// If a file of a possible main package does not parse, generation lets
// tagman report the syntax error, even if the parser recovered a Run call.
// It also lets tagman report patterns without Go files.
func Select(fset *token.FileSet, roots []*packages.Package, read func(string) []byte, entryOnly bool) (out *packages.Package, diags diag.List) {
	return selectEntry(fset, roots, read, entryOnly, CallsRun)
}

func SelectMCP(fset *token.FileSet, pkg *packages.Package, read func(string) []byte) (*packages.Package, diag.List) {
	return selectEntry(fset, []*packages.Package{pkg}, read, false, CallsRunMCP)
}

func selectEntry(fset *token.FileSet, roots []*packages.Package, read func(string) []byte, entryOnly bool, callsEntry func(*ast.File) bool) (out *packages.Package, diags diag.List) {
	type scope struct {
		pkg *packages.Package
		at  token.Position
	}
	var (
		runs   []*packages.Package
		scopes []scope
		broken bool // a file of a package main does not parse
		empty  = true
	)
	for _, p := range roots {
		if len(p.GoFiles) > 0 {
			empty = false
		}
		calls, declared := false, false
		for _, f := range p.GoFiles {
			src := read(f)
			if bytes.HasPrefix(src, []byte(analysis.Header+"\n")) || newman.IsGenerated(src) {
				continue
			}
			// AllErrors keeps what the parser recovers of a half written
			// file; the objects are resolved, to tell the import of netman
			// from a local with its name.
			file, err := parser.ParseFile(fset, f, src, parser.AllErrors)
			// Without a package clause, an empty file or one half written,
			// the go command does not name the package either.
			if err != nil && (p.Name == "main" || p.Name == "" || file == nil || file.Name == nil || file.Name.Name == "" || file.Name.Name == "main") {
				broken = true
			}
			if file == nil {
				continue
			}
			for _, d := range file.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == scopeName && !declared {
					declared = true
					scopes = append(scopes, scope{p, fset.Position(fd.Name.Pos())})
				}
			}
			if p.Name == "main" && callsEntry(file) {
				calls = true
			}
		}
		if calls {
			runs = append(runs, p)
		}
	}
	if !entryOnly && (broken || empty) {
		return
	}
	switch {
	case len(runs) == 1:
		out = runs[0]
	case len(runs) > 1:
		var paths []string
		for _, p := range runs {
			paths = append(paths, p.PkgPath)
		}
		if entryOnly {
			diags.Report(diag.NoOutput, token.Position{}, "packages %s call netman.Run; netman new needs exactly one application calling netman.Run in the module", strings.Join(paths, ", "))
		} else {
			diags.Report(diag.NoOutput, token.Position{}, "packages %s call netman.Run; netman generates one application per run", strings.Join(paths, ", ")).
				Details = []string{"name the packages of one application, as in netman ./cmd/api ./internal/..."}
		}
	default:
		diags.Report(diag.NoOutput, token.Position{}, "no package main among the analyzed packages calls netman.Run; netman generates the application in the one that does").
			Details = []string{
			"write main as: func main() { netman.Run() }",
			"if main calls os.Exit(serve()), replace it with netman.Run()",
			"netman ./... analyzes the packages below the current directory: run it from the directory of main or from the root of the module",
		}
	}
	for _, s := range scopes {
		switch {
		case out == nil || s.pkg == out:
			reportAppScope(&diags, s.at, s.pkg.Name)
		default:
			diags.Report(diag.ScopeElsewhere, s.at, "NewmanScope is declared in %s, but netman.Run is called in %s, where netman declares it; delete this one", s.pkg.PkgPath, out.PkgPath).
				Details = []string{agentsScope}
		}
	}
	return
}

// scopeName is the function where newman finds what each request brings.
const scopeName = "NewmanScope"

// agentsScope is the detail of NT010 and NT013 for the rules of an
// AGENTS.md that netman init wrote before netman.Run: they say to keep
// NewmanScope, and an agent would write it again.
const agentsScope = "if AGENTS.md says to keep NewmanScope, replace that rule: netman declares NewmanScope in netman_scope_gen.go"

// reportAppScope reports the NewmanScope of the application at pos, in a
// package named pkg: netman declares it (NT010). In a package that is not
// main, the output package of an application of netman v0.4, the whole
// application moves to main.
func reportAppScope(l *diag.List, pos token.Position, pkg string) {
	details := []string{
		"each request brings its context.Context and *http.Request; netman begins the scope of newman with them",
		agentsScope,
	}
	if pkg != "main" {
		details = append(details, "the application is generated in the package main that calls netman.Run(): move NetmanConfig and the //netman:title, //netman:version and //netman:openapi directives there, and delete NewmanScope")
	}
	l.Report(diag.AppScope, pos, "NewmanScope is declared by netman, in netman_scope_gen.go; delete this one").Details = details
}

// CallsRun reports whether file calls Run of the runtime of netman, by the
// name with which it imports the runtime: a call on that selector, when the
// file does not declare it. A blank or dot import does not count.
func CallsRun(file *ast.File) bool { return callsEntry(file, "Run") }

func CallsRunMCP(file *ast.File) bool { return callsEntry(file, "RunMCP") }

func IsOwnMCP(pkg *packages.Package, read func(string) []byte) bool {
	if pkg.Name != "main" {
		return false
	}
	for _, name := range pkg.GoFiles {
		file, _ := parser.ParseFile(token.NewFileSet(), name, read(name), 0)
		if file != nil && CallsRunMCP(file) {
			return true
		}
	}
	return false
}

// ReadSource reads a file from disk for entry point discovery.
func ReadSource(name string) []byte {
	src, _ := os.ReadFile(name)
	return src
}

func callsEntry(file *ast.File, name string) bool {
	names := make(map[string]bool)
	for _, imp := range file.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err != nil || path != runtimePath {
			continue
		}
		switch {
		case imp.Name == nil:
			names["netman"] = true
		case imp.Name.Name != "_" && imp.Name.Name != ".":
			names[imp.Name.Name] = true
		}
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return !found
		}
		if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && sel.Sel.Name == name {
			if x, ok := sel.X.(*ast.Ident); ok && x.Obj == nil && names[x.Name] {
				found = true
			}
		}
		return !found
	})
	return found
}
