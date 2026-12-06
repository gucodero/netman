// Package gen runs the generators of a netman application in memory, in
// order: tagman (the Validate methods), newman (the container) and netman
// (the registration of the application and the routes). Each one sees the
// output of those before it as an overlay; the packages are compiled once
// with all of it, and nothing is written unless everything is right:
//
//	res, err := gen.Run(ctx, gen.Config{Dir: dir, Patterns: []string{"./..."}})
//	if err != nil { ... }    // the environment failed: no go command, cancelled
//	if !res.OK() { ... }     // problems in the code: res.Diagnostics
//	err = res.Write()        // or res.Apply(), or res.Check()
package gen

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	newman "github.com/gucodero/newman/gen"
	tagman "github.com/gucodero/tagman/gen"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/codegen"
	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/openapi"
)

// defaultPattern is the pattern of a Config without Patterns: the package of
// Dir alone, as in the go command, tagman and newman.
const defaultPattern = "."

// Config configures a run.
type Config struct {
	// Dir is the working directory, where //go:generate runs: the directory
	// of the package main, or one above it, such as the root of the module,
	// whose Patterns take it. Empty means the current directory.
	Dir string
	// Patterns select the packages, e.g. "./...". Empty means ".": the
	// package of Dir alone. A package of the module with //netman
	// directives, that those import or that is below Dir, is not served
	// unless it is among them (NT008).
	Patterns []string
	// Tags are build tags, added to those of GOFLAGS.
	Tags []string
	// Overlay holds files that are not written yet, by absolute path.
	Overlay map[string][]byte
	// NoVerify skips compiling the packages with the generated code.
	NoVerify bool
}

// File is a generated file.
type File struct {
	// Path is absolute.
	Path string
	// Source is nil for a file that is no longer generated, which Write
	// removes.
	Source []byte
}

// Result is the outcome of a run. When there are errors, only Diagnostics
// is set.
type Result struct {
	// Files are those of tagman, newman and netman (netman_gen.go,
	// openapi.json, netman_gen_test.go and netman_scope_gen.go, which has
	// no NewmanScope if the application declares it), in that order. A file
	// to remove, with a nil Source, is among those of its generator: the
	// ones of netman come last. A newman_gen.go that newman wrote in a
	// package that is no longer the output package is among those of
	// newman: netman removes it, since newman does not.
	Files []File
	// Diagnostics are those of the three generators, errors and warnings,
	// sorted by position.
	Diagnostics Diagnostics
	// Program describes the routes and the programs of newman and tagman.
	Program *Program
}

// OK reports whether there are no errors, so the files can be written.
func (r *Result) OK() bool { return !r.Diagnostics.HasErrors() }

// Run runs tagman, newman and netman on the packages of cfg. It returns an
// error only when it cannot run; problems in the code are in the
// Diagnostics of the Result.
func Run(ctx context.Context, cfg Config) (*Result, error) {
	res, err := run(ctx, cfg)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return res, err
}

func run(ctx context.Context, cfg Config) (*Result, error) {
	dir, err := filepath.Abs(orDot(cfg.Dir))
	if err != nil {
		return nil, err
	}
	cfg.Dir = dir
	if len(cfg.Patterns) == 0 {
		// The only place with the default: every step below, and tagman and
		// newman, get the patterns from cfg.
		cfg.Patterns = []string{defaultPattern}
	}
	tags := analysis.TagsFlag(dir, cfg.Tags)
	own, err := ownFiles(ctx, cfg, tags)
	if err != nil {
		return nil, err
	}
	// Without an output package there is nowhere to generate: every
	// correction goes in this run, before tagman.
	if len(own.reserved) > 0 || own.app.HasErrors() {
		return failed(fromList(slices.Concat(own.reserved, own.unanalyzed, own.app))), nil
	}

	// tagman: without the files of newman, which may be stale, and with a
	// stub of netman_gen.go, so that the code that uses serve or
	// netmanConfig compiles before netman runs, and with
	// netman_scope_gen.go, where newman finds NewmanScope. What the code uses of
	// the files of newman, tagman leaves to newman (Pending), which runs
	// next: a name that newman does not declare after all is an error when
	// netman loads the packages with its files.
	ncfg := newman.Config{Dir: dir, Patterns: cfg.Patterns, Tags: cfg.Tags, NoVerify: true}
	// The newman_gen.go that run removes may refer to code that moved
	// with main, as its settings: newman and netman load the packages
	// without it, as tagman does.
	staleNewman := make(map[string][]byte)
	for _, f := range own.newman {
		if f != filepath.Join(filepath.Dir(own.scope), newman.DefaultFilename) {
			staleNewman[f] = own.blankNewman[f]
		}
	}
	tres, err := tagman.Run(ctx, tagman.Config{
		Dir: dir, Patterns: cfg.Patterns, Tags: cfg.Tags, NoVerify: true,
		Overlay: merge(cfg.Overlay, own.stubs, own.blankNewman),
		Pending: newman.Declares(ncfg),
	})
	if err != nil {
		return nil, err
	}
	diags := slices.Concat(fromList(own.unanalyzed), fromList(own.app), fromTagman(tres.Diagnostics))
	if !tres.OK() {
		cdiags, err := configErrors(ctx, ncfg, tres.Diagnostics, merge(cfg.Overlay, own.stubs))
		if err != nil {
			return nil, err
		}
		return failed(append(diags, cdiags...)), nil
	}
	tagmanOverlay := tres.Overlay()

	ncfg.Overlay = merge(cfg.Overlay, own.stubs, staleNewman, tagmanOverlay)
	nres, err := newman.Run(ctx, ncfg)
	if err != nil {
		return nil, err
	}
	diags = append(diags, fromNewman(nres.Diagnostics)...)
	if !nres.OK() {
		return failed(diags), nil
	}
	newmanOverlay := nres.Overlay()

	prog, adiags, err := analysis.Load(analysis.Config{
		Context: ctx, Dir: dir, Patterns: cfg.Patterns, Tags: tags,
		Overlay: merge(cfg.Overlay, own.stubs, staleNewman, tagmanOverlay, newmanOverlay),
		Newman:  nres.Program, Stubs: own.isStub,
	})
	if err != nil {
		return nil, err
	}
	diags = append(diags, fromList(adiags)...)
	if adiags.HasErrors() {
		return failed(diags), nil
	}
	// The files of netman go next to the file of newman.
	outDir := filepath.Dir(nres.Path)
	switch d, err := foreignSpec(filepath.Join(outDir, openapi.Filename), cfg.Overlay); {
	case err != nil:
		return nil, err
	case d != nil:
		return failed(append(diags, fromList(d)...)), nil
	}
	// The tests of the output package are compiled with netman_gen.go and
	// netman_gen_test.go: what they declare is taken too.
	taken, tdiags := testNames(outDir, prog.Out.Name(), cfg.Overlay)
	diags = append(diags, fromList(tdiags)...)
	if tdiags.HasErrors() {
		return failed(diags), nil
	}
	files, odiags, bug := netmanFiles(prog, tres.Program, taken, outDir)
	diags = append(diags, odiags...)
	if bug != nil {
		return failed(append(diags, *bug)), nil
	}
	if own.scope != "" {
		files = append(files, File{Path: own.scope, Source: own.stubs[own.scope]})
	}
	// Stale: in another package. Nothing is removed in the output package,
	// where go generate runs netman and reads the files after the one with
	// the directive: a file that is gone stops it.
	for _, f := range own.netman {
		if f != own.scope && filepath.Dir(f) != outDir {
			files = append(files, File{Path: f})
		}
	}

	res := &Result{Program: describe(prog, nres.Program, tres.Program)}
	for _, f := range tres.Files {
		res.Files = append(res.Files, File{Path: f.Path, Source: f.Source})
	}
	res.Files = append(res.Files, File{Path: nres.Path, Source: nres.Source})
	for _, f := range nres.Files {
		res.Files = append(res.Files, File{Path: f.Path, Source: f.Source})
	}
	for _, f := range own.newman {
		if filepath.Dir(f) != outDir {
			res.Files = append(res.Files, File{Path: f})
		}
	}
	res.Files = append(res.Files, files...)
	if !cfg.NoVerify {
		vdiags, err := verify(ctx, cfg, tags, res.Files)
		if err != nil {
			return nil, err
		}
		diags = append(diags, vdiags...)
		if vdiags.HasErrors() {
			return failed(diags), nil
		}
	}
	res.Diagnostics = sorted(diags)
	return res, nil
}

// generate are the generators of netman. A test replaces one to see what
// Run does when it fails, which no application is known to cause.
var generate = struct {
	openapi func(*analysis.Program, *tagman.Program) ([]byte, diag.List, error)
	code    func(*analysis.Program, []byte, []string) ([]byte, error)
	client  func(*analysis.Program, []string) ([]byte, error)
}{openapi.Generate, codegen.Generate, codegen.GenerateClient}

// netmanFiles generates the files of netman in dir: netman_gen.go,
// openapi.json and netman_gen_test.go. A generator that fails is a bug in
// netman, like its code that does not compile: it is the diagnostic, with
// the file that it was writing.
func netmanFiles(prog *analysis.Program, rules *tagman.Program, taken []string, dir string) ([]File, Diagnostics, *Diagnostic) {
	code, spec, client := filepath.Join(dir, analysis.Filename), filepath.Join(dir, openapi.Filename), filepath.Join(dir, codegen.TestFilename)
	specSrc, odiags, err := generate.openapi(prog, rules)
	warnings := fromList(odiags) // what openapi.json leaves out
	if err != nil {
		return nil, warnings, internalError(spec, err)
	}
	codeSrc, err := generate.code(prog, specSrc, taken)
	if err != nil {
		return nil, warnings, internalError(code, err)
	}
	clientSrc, err := generate.client(prog, taken)
	if err != nil {
		return nil, warnings, internalError(client, err)
	}
	return []File{{Path: code, Source: codeSrc}, {Path: spec, Source: specSrc}, {Path: client, Source: clientSrc}}, warnings, nil
}

// reportIt is the last line of the details of a bug in netman.
const reportIt = "please report it at https://github.com/gucodero/netman/issues"

// internalError is the diagnostic of a generator of netman that could not
// write the file at path. An error of codegen has the position and the
// lines of the source that go/format rejects, which is not written
// anywhere.
func internalError(path string, err error) *Diagnostic {
	d := &Diagnostic{File: path, Severity: diag.Error.String(), Code: string(diag.Internal), Doc: diag.DocURL}
	if e := (*codegen.Error)(nil); errors.As(err, &e) {
		d.Line, d.Column, d.Message, d.Details = e.Line, e.Column, e.Message, slices.Clone(e.Details)
	} else {
		d.Message = "netman could not generate " + filepath.Base(path) + ": " + strings.TrimPrefix(err.Error(), "netman: ")
	}
	d.Details = append(d.Details, reportIt)
	return d
}

// foreignSpec reports the openapi.json at path if netman did not generate
// it, since Write would replace a file of the application. A generated
// netman_gen.go next to it does not make it one of netman. Whose file it is
// is not known of one that cannot be read: that is the error.
func foreignSpec(path string, overlay map[string][]byte) (diag.List, error) {
	src, ok := overlay[path]
	if !ok {
		var err error
		switch src, err = os.ReadFile(path); {
		case errors.Is(err, os.ErrNotExist):
			return nil, nil
		case err != nil:
			return nil, fmt.Errorf("netman: %w", err)
		}
	}
	if ownSpec(src) {
		return nil, nil
	}
	var l diag.List
	l.Report(diag.ForeignSpec, token.Position{Filename: path}, "%s was not generated by netman, which writes the description of the API there; move it or rename it", openapi.Filename).
		Details = []string{
		`netman replaces only an openapi.json that it generated: one with its mark at the root, "x-generator": "netman"`,
		`or one of netman v0.3.0 or earlier, which has no mark: openapi, info, paths and components at the root and nothing else, with "openapi": "3.1.0" and the Problem schema of netman in components.schemas`,
		"if netman generated it and it was edited since, delete it: netman writes it again",
	}
	return l, nil
}

// ownSpec reports whether src is an openapi.json that netman generated, the
// only one that it replaces or removes: it has the mark of netman, or it is
// one of v0.3.0 or earlier, which has no mark and is known by its content
// (see openapi.IsLegacy). The next Write gives that one the mark.
func ownSpec(src []byte) bool { return openapi.IsGenerated(src) || openapi.IsLegacy(src) }

// newmanConfig is the name of the file with the rules of newman.
const newmanConfig = "newman.yaml"

// configErrors returns the errors of newman.yaml, for a run that tagman
// stopped with an undefined name that has the form of the constructor of a
// struct module, New<T> or new<T>. tagman leaves to newman the constructors
// of the rules of newman.yaml, and a file with errors has no rules: tagman
// reports as undefined a constructor that the code is right to use, and
// newman, which would report the file, does not get to run. Here it runs
// for that alone: it stops at the file before it loads the packages. What
// it reports with a file that is right, of packages that do not have the
// output of tagman, is left out.
func configErrors(ctx context.Context, cfg newman.Config, tdiags tagman.Diagnostics, overlay map[string][]byte) (Diagnostics, error) {
	if !slices.ContainsFunc(tdiags, func(d tagman.Diagnostic) bool { return undefinedConstructor(d.Message) }) {
		return nil, nil
	}
	cfg.Overlay = overlay
	res, err := newman.Run(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(fromNewman(res.Diagnostics), func(d Diagnostic) bool {
		return !d.IsError() || filepath.Base(d.File) != newmanConfig
	}), nil
}

// undefinedConstructor reports whether msg is the error of the compiler for
// a name that starts as the constructors of newman do, with or without its
// package: "undefined: users.NewUsersController".
func undefinedConstructor(msg string) bool {
	name, ok := strings.CutPrefix(msg, "undefined: ")
	name = name[strings.LastIndexByte(name, '.')+1:]
	return ok && (strings.HasPrefix(name, "New") || strings.HasPrefix(name, "new"))
}

func failed(diags Diagnostics) *Result { return &Result{Diagnostics: sorted(diags)} }

func orDot(s string) string {
	if s == "" {
		return "."
	}
	return s
}

// merge returns the union of overlays; later ones win.
func merge(overlays ...map[string][]byte) map[string][]byte {
	out := make(map[string][]byte)
	for _, o := range overlays {
		maps.Copy(out, o)
	}
	return out
}

// own describes the files of newman and netman on disk.
type own struct {
	// netman are the paths of the files of netman on disk: each
	// netman_gen.go with its header, and next to it the netman_gen_test.go
	// with the header and the openapi.json that netman generated (ownSpec);
	// and each netman_scope_gen.go with its header.
	netman []string
	// stubs replace each netman_gen.go, and add one in the output package,
	// with a serve that does nothing, so that the code that calls it
	// compiles before netman runs. They have netman_scope_gen.go too, in
	// the output package, and only its package clause elsewhere. isStub has
	// their paths.
	stubs  map[string][]byte
	isStub map[string]bool
	// out is the output package, where netman generates: the package main
	// of the patterns that calls netman.Run or, in an application of
	// netman v0.4 that does not, the package that declares NewmanScope. It
	// is nil when there is none, which app reports, and when a file of a
	// package main does not parse, which tagman reports.
	out *packages.Package
	// appScope says that the application declares NewmanScope in out:
	// netman does not declare it there.
	appScope bool
	// scope is the path of netman_scope_gen.go in out, whose source is in
	// stubs: NewmanScope, or only the header and the package clause when the
	// application declares NewmanScope (codegen.AppScope). It is "" without
	// out.
	scope string
	// newman are the newman_gen.go files of newman on disk in packages
	// that were an output package of netman: those with a netman_gen.go of
	// netman, with or without func main, and the packages main without
	// func main; in both, unless the package declares NewmanApplication,
	// which is a program of newman. When the output package moves, newman
	// does not remove the one of the package before, and there it leaves a
	// package main without func main, which go build rejects; run removes
	// it with the files of netman. A package main with func main that never
	// had a netman_gen.go of netman may be one that runs newman with -out:
	// its newman_gen.go stays.
	newman []string
	// app reports a missing or ambiguous output package (NT012) and the
	// NewmanScope of the application (NT010 and NT013).
	app diag.List
	// blankNewman empties the files of newman, for tagman: they may refer
	// to code that no longer exists.
	blankNewman map[string][]byte
	// reserved reports the identifiers of the application that the stubs
	// declare too: with them tagman would report a redeclaration in a file
	// that does not exist.
	reserved diag.List
	// unanalyzed warns of the packages of the main module with //netman
	// directives that the patterns leave out: those that the packages of
	// the patterns import, and those below Dir. Their routes are not
	// served, which may be what the application wants: it does not stop
	// the run.
	unanalyzed diag.List
}

// The code of tagman and of newman for generated code that does not compile,
// and where each documents it, to say whose bug an error in a generated file
// is. They are copies of what the two keep internal: TestGeneratorContract
// fails when one is not what the versions of go.mod have.
const (
	tagmanInternal, tagmanInternalDoc = "TM901", "https://github.com/gucodero/tagman/blob/main/README.md#diagnósticos"
	newmanInternal, newmanInternalDoc = "NM901", "https://github.com/gucodero/newman/blob/main/doc/diagnostics.md#nm901"
)

// newmanNames are the names of the files that newman writes.
var newmanNames = map[string]bool{newman.DefaultFilename: true, newman.StructsFilename: true}

// ownFiles lists the packages of cfg, and those of the main module they
// import, without type-checking them, to find the generated files. It lists
// those below Dir too, when the patterns may leave one out, to warn of the
// ones with directives.
func ownFiles(ctx context.Context, cfg Config, tags string) (*own, error) {
	pkgs, err := packages.Load(&packages.Config{
		Context:    ctx,
		Mode:       packages.NeedName | packages.NeedFiles | packages.NeedImports | packages.NeedDeps | packages.NeedModule,
		Dir:        cfg.Dir,
		BuildFlags: []string{tags},
		Overlay:    cfg.Overlay,
	}, cfg.Patterns...)
	if err != nil {
		return nil, fmt.Errorf("netman: loading packages: %w", err)
	}
	o := &own{stubs: make(map[string][]byte), isStub: make(map[string]bool), blankNewman: make(map[string][]byte)}
	read := func(f string) []byte {
		if src, ok := cfg.Overlay[f]; ok {
			return src
		}
		src, _ := os.ReadFile(f)
		return src
	}
	roots := make(map[*packages.Package]bool)
	for _, p := range pkgs {
		roots[p] = true
	}
	stubbed := make(map[*packages.Package]bool)
	stub := func(path string, p *packages.Package) {
		o.stubs[path] = codegen.Stub(p.Name)
		o.isStub[path] = true
		stubbed[p] = true
	}
	fset := token.NewFileSet()
	// left warns of a package that the patterns leave out, if it has
	// directives.
	left := func(p *packages.Package) {
		if at, ok := firstDirective(fset, p.GoFiles, read); ok {
			o.unanalyzed.Report(diag.NotAnalyzed, at, "package %s has //netman directives, but it is not among the packages that netman analyzes (%s): its routes are not served", p.PkgPath, strings.Join(cfg.Patterns, " ")).
				Details = []string{"to serve them, name its package too: netman ./... takes those below the current directory, and without packages netman analyzes only the one of the current directory"}
		}
	}
	seen := make(map[string]bool)
	newmanFiles := make(map[string]*packages.Package)
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if !roots[p] && (p.Module == nil || !p.Module.Main) {
			return
		}
		seen[p.PkgPath] = true
		if !roots[p] {
			left(p)
		}
		for _, f := range slices.Concat(p.GoFiles, p.IgnoredFiles) {
			switch base := filepath.Base(f); {
			case newmanNames[base] && newman.IsGenerated(read(f)):
				o.blankNewman[f] = fmt.Appendf(nil, "package %s\n", p.Name)
				if base == newman.DefaultFilename {
					newmanFiles[f] = p
				}
			case base == codegen.ScopeFilename && bytes.HasPrefix(read(f), []byte(analysis.Header+"\n")):
				// Only its package clause, unless it is the one of the
				// output package, which is written below.
				o.netman = append(o.netman, f)
				o.stubs[f] = fmt.Appendf(nil, "package %s\n", p.Name)
				o.isStub[f] = true
			case base == analysis.Filename && bytes.HasPrefix(read(f), []byte(analysis.Header+"\n")):
				o.netman = append(o.netman, f)
				stub(f, p)
				// The client goes with it, if it has the header, and the
				// description, if netman generated it: any other
				// openapi.json there is a file of the application.
				if g := filepath.Join(filepath.Dir(f), codegen.TestFilename); bytes.HasPrefix(read(g), []byte(analysis.Header+"\n")) {
					o.netman = append(o.netman, g)
				}
				if g := filepath.Join(filepath.Dir(f), openapi.Filename); ownSpec(read(g)) {
					o.netman = append(o.netman, g)
				}
			}
		}
	})
	// The newman_gen.go of the packages that were the output package.
	outBefore := make(map[string]bool)
	for _, f := range o.netman {
		if filepath.Base(f) == analysis.Filename {
			outBefore[filepath.Dir(f)] = true
		}
	}
	for f, p := range newmanFiles {
		if (outBefore[filepath.Dir(f)] || p.Name == "main" && !declares(fset, p, read, "main")) && !declares(fset, p, read, applicationName) {
			o.newman = append(o.newman, f)
		}
	}
	slices.Sort(o.newman)
	// The output package gets the stub and netman_scope_gen.go, wherever
	// Dir is. Without one because a file of a package main does not parse,
	// the package of Dir gets the stub if it is a package main, as before
	// netman.Run: tagman reports the syntax error, and the code that calls
	// serve compiles. A library there is not the application, and its
	// names are its own.
	switch o.findOut(fset, pkgs, read); {
	case o.out != nil:
		dir := filepath.Dir(o.out.GoFiles[0])
		stub(filepath.Join(dir, analysis.Filename), o.out)
		o.scope = filepath.Join(dir, codegen.ScopeFilename)
		o.stubs[o.scope] = codegen.Scope(o.out.Name)
		if o.appScope {
			o.stubs[o.scope] = codegen.AppScope(o.out.Name)
		}
		o.isStub[o.scope] = true
	case !o.app.HasErrors():
		for _, p := range pkgs {
			if p.Name == "main" && len(p.GoFiles) > 0 && filepath.Dir(p.GoFiles[0]) == cfg.Dir {
				stub(filepath.Join(cfg.Dir, analysis.Filename), p)
			}
		}
	}
	// A package below Dir may be left out and not imported: in an
	// application, the file of newman is the one that imports the packages
	// of the controllers, and it may not be written yet, or be the one of a
	// run with these patterns.
	if !slices.Contains(cfg.Patterns, "./...") {
		below, err := packages.Load(&packages.Config{
			Context:    ctx,
			Mode:       packages.NeedName | packages.NeedFiles,
			Dir:        cfg.Dir,
			BuildFlags: []string{tags},
			Overlay:    cfg.Overlay,
		}, "./...")
		if err != nil {
			return nil, fmt.Errorf("netman: loading packages: %w", err)
		}
		for _, p := range below {
			if !seen[p.PkgPath] {
				left(p)
			}
		}
	}
	for p := range stubbed {
		for _, f := range p.GoFiles {
			if o.isStub[f] {
				continue
			}
			file, err := parser.ParseFile(fset, f, read(f), parser.SkipObjectResolution)
			if err != nil {
				continue // tagman reports it
			}
			for _, id := range topLevel(file) {
				if analysis.IsReserved(id.Name) {
					o.reserved.Report(diag.Reserved, fset.Position(id.Pos()), "%s is reserved for code generated by netman; rename it", id.Name)
				}
			}
		}
	}
	return o, nil
}

// runtimePath is the import path of the runtime, whose Run marks the
// output package.
const runtimePath = "github.com/gucodero/netman"

// findOut finds the output package among roots, the packages of the
// patterns, and the NewmanScope of the application, with the parser alone:
// the output package is the package main that calls netman.Run or,
// without one, the package that declares NewmanScope, as in netman v0.4.
// A NewmanScope of the application is a warning in the output package,
// which keeps it (NT010), and an error in another one (NT013), where newman
// would find two. Without an output package, or with more than one, it
// reports NT012, and every NewmanScope as NT010. A file that does not parse
// may hold the call: if a package main has one, or a file whose package
// clause does not parse, which may be main, and no package calls
// netman.Run, findOut decides nothing and reports nothing, and tagman
// reports the syntax error. Without a Go file in the patterns it does not
// either: tagman reports the patterns.
func (o *own) findOut(fset *token.FileSet, roots []*packages.Package, read func(string) []byte) {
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
			if p.Name == "main" && callsRun(file) {
				calls = true
			}
		}
		if calls {
			runs = append(runs, p)
		}
	}
	switch {
	case len(runs) == 1:
		o.out = runs[0]
	case len(runs) > 1:
		var paths []string
		for _, p := range runs {
			paths = append(paths, p.PkgPath)
		}
		o.app.Report(diag.NoOutput, token.Position{}, "packages %s call netman.Run; netman generates one application per run", strings.Join(paths, ", ")).
			Details = []string{"name the packages of one application, as in netman ./cmd/api ./internal/..."}
	case broken || empty:
		return
	case len(scopes) == 1:
		o.out = scopes[0].pkg // an application of netman v0.4
	default:
		o.app.Report(diag.NoOutput, token.Position{}, "no package main among the analyzed packages calls netman.Run; netman generates the application in the one that does").
			Details = []string{
			"write main as: func main() { netman.Run() }",
			"if main calls os.Exit(serve()), replace it with netman.Run()",
			"netman ./... analyzes the packages below the current directory: run it from the directory of main or from the root of the module",
		}
	}
	for _, s := range scopes {
		switch {
		case o.out == nil || s.pkg == o.out:
			if s.pkg == o.out {
				o.appScope = true
			}
			reportAppScope(&o.app, s.at, s.pkg.Name)
		default:
			o.app.Report(diag.ScopeElsewhere, s.at, "NewmanScope is declared in %s, but netman.Run is called in %s, where netman declares it; delete this one", s.pkg.PkgPath, o.out.PkgPath).
				Details = []string{agentsScope}
		}
	}
}

// scopeName is the function where newman finds what each request brings.
const scopeName = "NewmanScope"

// applicationName is the entry point of a program of newman, next to
// which newman writes newman_gen.go.
const applicationName = "NewmanApplication"

// declares reports whether a file of the package p that is not generated
// declares the function name. A file that does not parse may declare it.
func declares(fset *token.FileSet, p *packages.Package, read func(string) []byte, name string) bool {
	for _, f := range p.GoFiles {
		src := read(f)
		if bytes.HasPrefix(src, []byte(analysis.Header+"\n")) || newman.IsGenerated(src) {
			continue
		}
		file, err := parser.ParseFile(fset, f, src, parser.SkipObjectResolution)
		if err != nil {
			return true
		}
		for _, d := range file.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == name {
				return true
			}
		}
	}
	return false
}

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
	details = append(details, "a later version of netman rejects it")
	l.Report(diag.AppScope, pos, "NewmanScope is declared by netman, in netman_scope_gen.go; delete this one").Details = details
}

// callsRun reports whether file names Run of the runtime of netman, by the
// name with which it imports the runtime: a selector on that name, when the
// file does not declare it. A blank or dot import does not count.
func callsRun(file *ast.File) bool {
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
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Run" {
			if x, ok := sel.X.(*ast.Ident); ok && x.Obj == nil && names[x.Name] {
				found = true
			}
		}
		return !found
	})
	return found
}

// testNames returns the names that the tests of the package name, in dir,
// declare: the generated files of the package are compiled with them, and
// cannot give those names to an import. It reports the ones that are
// reserved for netman, the uses of serve, which is deprecated (NT011), and
// those of netman.Register and netman.App (NT014), as the analysis does in
// the package. The tests are not loaded, which would cost another run of
// the go command: these are the _test.go files of dir, whatever their build
// constraints, since a name too many only renames an import.
func testNames(dir, name string, overlay map[string][]byte) ([]string, diag.List) {
	isTest := func(base string) bool {
		return strings.HasSuffix(base, "_test.go") && base != codegen.TestFilename && base[0] != '_' && base[0] != '.'
	}
	var files []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		f := filepath.Join(dir, e.Name())
		if _, replaced := overlay[f]; isTest(e.Name()) && !replaced {
			files = append(files, f)
		}
	}
	for f := range overlay {
		if filepath.Dir(f) == dir && isTest(filepath.Base(f)) {
			files = append(files, f)
		}
	}
	slices.Sort(files)
	var names []string
	var diags diag.List
	fset := token.NewFileSet()
	for _, f := range files {
		src, ok := overlay[f]
		if !ok {
			src, _ = os.ReadFile(f)
		}
		// A half written test still declares what the parser recovered, and
		// verify compiles the generated files with it: AllErrors gives the
		// declarations that the type checker sees there. The objects are
		// resolved, to tell the serve of the package from a local one.
		file, _ := parser.ParseFile(fset, f, src, parser.AllErrors)
		if file == nil || file.Name == nil {
			continue // unreadable
		}
		// The external test package is linked with the package, and its
		// init: it cannot register the application either.
		if file.Name.Name == name || file.Name.Name == name+"_test" {
			analysis.ReportTestRegister(&diags, fset, file)
		}
		if file.Name.Name != name {
			continue // of the external test package
		}
		for _, id := range topLevel(file) {
			if analysis.IsReserved(id.Name) {
				diags.Report(diag.Reserved, fset.Position(id.Pos()), "%s is reserved for code generated by netman; rename it", id.Name)
			}
			names = append(names, id.Name)
		}
		// What the file does not resolve is of the package, or undefined: a
		// serve there is the generated one, called or not.
		for _, id := range file.Unresolved {
			if id.Name == "serve" {
				analysis.ReportServe(&diags, fset.Position(id.Pos()), name, true)
			}
		}
	}
	return names, diags
}

// firstDirective returns the position of the first //netman directive in
// files, which read returns the source of.
func firstDirective(fset *token.FileSet, files []string, read func(string) []byte) (token.Position, bool) {
	for _, f := range files {
		src := read(f)
		if !bytes.Contains(src, []byte(analysis.Directive)) {
			continue
		}
		file, err := parser.ParseFile(fset, f, src, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			continue // not this step's to report
		}
		for _, cg := range file.Comments {
			for _, c := range cg.List {
				if strings.HasPrefix(c.Text, analysis.Directive) {
					return fset.Position(c.Pos()), true
				}
			}
		}
	}
	return token.Position{}, false
}

// verify type-checks the packages with every generated file in place, and
// reports an error in a generated file as a bug of its generator.
func verify(ctx context.Context, cfg Config, tags string, files []File) (Diagnostics, error) {
	overlay := maps.Clone(cfg.Overlay)
	if overlay == nil {
		overlay = make(map[string][]byte)
	}
	for _, f := range files {
		switch {
		case filepath.Ext(f.Path) != ".go":
		case f.Source != nil:
			overlay[f.Path] = f.Source
		default:
			// A file to remove, on disk or in the overlay.
			src, ok := cfg.Overlay[f.Path]
			if !ok {
				var err error
				if src, err = os.ReadFile(f.Path); err != nil {
					continue
				}
			}
			overlay[f.Path] = packageClause(src)
		}
	}
	pkgs, err := packages.Load(&packages.Config{
		Context:    ctx,
		Mode:       packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports | packages.NeedDeps,
		Dir:        cfg.Dir,
		BuildFlags: []string{tags},
		Overlay:    overlay,
		Tests:      true, // for netman_gen_test.go
	}, cfg.Patterns...)
	if err != nil {
		return nil, fmt.Errorf("netman: checking the generated code: %w", err)
	}
	generated := make(map[string]bool)
	for _, f := range files {
		generated[f.Path] = true
	}
	var l diag.List
	analysis.CompileErrors(pkgs, &l)
	// The tests of the user may be half written: only the errors of the
	// generated files count there.
	// A package and its test variant report the same errors once each.
	seen := make(map[string]bool)
	l = slices.DeleteFunc(l, func(d diag.Diagnostic) bool {
		key := d.Pos.String() + d.Message
		if seen[key] {
			return true
		}
		seen[key] = true
		return strings.HasSuffix(d.Pos.Filename, "_test.go") && !generated[d.Pos.Filename]
	})
	var out Diagnostics
	for _, d := range fromList(l) {
		switch base := filepath.Base(d.File); {
		case base == tagman.Filename:
			d.Code, d.Doc = tagmanInternal, tagmanInternalDoc
			d.Message = "tagman generated code that does not compile: " + d.Message
		case newmanNames[base]:
			d.Code, d.Doc = newmanInternal, newmanInternalDoc
			d.Message = "newman generated code that does not compile: " + d.Message
		case base == analysis.Filename || base == codegen.TestFilename || base == codegen.ScopeFilename:
			d.Code, d.Doc = string(diag.Internal), diag.DocURL
			d.Message = "netman generated code that does not compile: " + d.Message
			d.Details = append(d.Details, reportIt)
		}
		out = append(out, d)
	}
	return out, nil
}

// packageClause returns the package clause of a Go file.
func packageClause(src []byte) []byte {
	for line := range bytes.Lines(src) {
		if name, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("package ")); ok {
			return fmt.Appendf(nil, "package %s\n", name)
		}
	}
	return nil
}

// Overlay returns the files of r for a later step: the new sources, and the
// files to remove as Go files with only their package clause.
func (r *Result) Overlay() map[string][]byte {
	out := make(map[string][]byte, len(r.Files))
	for _, f := range r.Files {
		if f.Source != nil {
			out[f.Path] = f.Source
		} else if src, err := os.ReadFile(f.Path); err == nil {
			out[f.Path] = packageClause(src)
		}
	}
	return out
}

// errNotGenerated is the error of Write and Check on a Result with errors.
var errNotGenerated = errors.New("netman: there are errors; nothing was generated")

// Status is what Check finds for a file, or what Apply did with it.
type Status string

const (
	UpToDate  Status = "up-to-date"
	OutOfDate Status = "out-of-date"
	Missing   Status = "missing"
	Stale     Status = "stale" // no longer generated, and it still exists
	// Written and Removed are of Apply: the file did not have its content,
	// or was no longer generated.
	Written Status = "written"
	Removed Status = "removed"
)

// FileStatus is the status of a generated file.
type FileStatus struct {
	Path   string
	Status Status
}

// Check compares the files of r with those on disk, without writing. It
// lists every file of r, in the order of Files: one that is no longer
// generated and is already gone is UpToDate.
func (r *Result) Check() ([]FileStatus, error) {
	if !r.OK() {
		return nil, errNotGenerated
	}
	out := make([]FileStatus, 0, len(r.Files))
	for _, f := range r.Files {
		current, err := os.ReadFile(f.Path)
		st := UpToDate
		switch {
		case f.Source == nil && errors.Is(err, os.ErrNotExist):
		case f.Source == nil && err == nil:
			st = Stale
		case errors.Is(err, os.ErrNotExist):
			st = Missing
		case err != nil:
			return nil, err
		case !bytes.Equal(current, f.Source):
			st = OutOfDate
		}
		out = append(out, FileStatus{f.Path, st})
	}
	return out, nil
}

// Write writes the files of r and removes those no longer generated. A file
// that already holds its content is not touched, which keeps the build
// cache of its package. Apply does the same and says what it did.
func (r *Result) Write() error {
	_, err := r.Apply()
	return err
}

// Apply writes the files of r as Write does, and returns what it did with
// each one, in the order of Files: Written, Removed, or UpToDate for a file
// that already held its content. A file that is no longer generated and was
// already gone is not listed. When it fails, it returns what it did before
// the error with it.
func (r *Result) Apply() ([]FileStatus, error) {
	if !r.OK() {
		return nil, errNotGenerated
	}
	done := make([]FileStatus, 0, len(r.Files))
	for _, f := range r.Files {
		if f.Source == nil {
			switch err := os.Remove(f.Path); {
			case err == nil:
				done = append(done, FileStatus{f.Path, Removed})
			case !errors.Is(err, os.ErrNotExist):
				return done, err
			}
			continue
		}
		if current, err := os.ReadFile(f.Path); err == nil && bytes.Equal(current, f.Source) {
			done = append(done, FileStatus{f.Path, UpToDate})
			continue
		}
		tmp, err := os.CreateTemp(filepath.Dir(f.Path), "."+filepath.Base(f.Path)+".*")
		if err != nil {
			return done, err
		}
		_, werr := tmp.Write(f.Source)
		if cerr := tmp.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Chmod(tmp.Name(), 0o644)
		}
		if werr == nil {
			werr = os.Rename(tmp.Name(), f.Path)
		}
		if werr != nil {
			_ = os.Remove(tmp.Name())
			return done, werr
		}
		done = append(done, FileStatus{f.Path, Written})
	}
	return done, nil
}

func sorted(ds Diagnostics) Diagnostics {
	slices.SortStableFunc(ds, func(a, b Diagnostic) int {
		if (a.File == "") != (b.File == "") {
			if a.File == "" {
				return 1
			}
			return -1
		}
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return a.Column - b.Column
	})
	return ds
}

// topLevel returns the names that a file declares in its package: its
// functions, without the methods, and its types, constants and variables.
func topLevel(file *ast.File) []*ast.Ident {
	var out []*ast.Ident
	for _, d := range file.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				out = append(out, d.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					out = append(out, spec.Name)
				case *ast.ValueSpec:
					out = append(out, spec.Names...)
				}
			}
		}
	}
	return out
}
