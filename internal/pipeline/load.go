// Package pipeline loads and analyzes an application with generator overlays.
package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	newman "github.com/gucodero/newman/gen"
	tagman "github.com/gucodero/tagman/gen"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/codegen"
	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/entry"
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
	MCPDir  string
}

type Loaded struct {
	Program                  *analysis.Program
	Diagnostics              Diagnostics
	Tagman                   *tagman.Result
	Newman                   *newman.Result
	Dir                      string
	Patterns                 []string
	Tags                     string
	NetmanFiles, NewmanFiles []string
	MCPObsolete              []string
	Scope                    string
	ScopeSource              []byte
}

const MissingSum = "missing go.sum entry"

// ModuleSetupError reports missing checksums once, omitting secondary errors
// from packages whose imports loaded only partly.
func ModuleSetupError(err error, hasMissingSum func() bool) error {
	if err != nil && strings.Contains(err.Error(), MissingSum) || hasMissingSum() {
		return errors.New("netman: missing go.sum entries; run go mod tidy in the application module")
	}
	return nil
}

// Load runs tagman and Newman, then loads the typed application with both
// overlays. The caller can request a catalog before analysis drops the ASTs.
func Load(ctx context.Context, cfg Config, collectCatalog bool) (*Loaded, error) {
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
	var selection Config
	if cfg.MCPDir != "" {
		// Discover the directive before loading the MCP build graph. Its tags
		// can change the files of packages that both commands already select.
		selection, _, err = APISelection(ctx, dir, analysis.TagsFlag(dir, cfg.Tags), cfg.Overlay)
		if err != nil {
			return nil, err
		}
		cfg.Tags = selection.Tags
	}
	tags := analysis.TagsFlag(dir, cfg.Tags)
	own, err := ownFiles(ctx, cfg, tags, selection)
	if err != nil {
		return nil, err
	}
	// Entry point and scope errors stop generation before tagman.
	if len(own.reserved) > 0 || own.app.HasErrors() {
		return failed(FromList(slices.Concat(own.reserved, own.unanalyzed, own.app))), nil
	}

	if own.patterns != nil {
		cfg.Patterns = own.patterns
	}

	// tagman: without the files of newman, which may be stale, and with a
	// stub of netman_gen.go, so that the code that uses serve or
	// netmanConfig compiles before netman runs, and with
	// netman_scope_gen.go, where newman finds NewmanScope. What the code uses of
	// the files of newman, tagman leaves to newman (Pending), which runs
	// next: a name that newman does not declare after all is an error when
	// netman loads the packages with its files.
	ncfg := newman.Config{Dir: dir, Patterns: cfg.Patterns, Tags: cfg.Tags, NoVerify: true}
	if own.out != nil {
		ncfg.TargetPackage = own.out.PkgPath
	}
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
	diags := slices.Concat(FromList(own.unanalyzed), FromList(own.app), fromTagman(tres.Diagnostics))
	if !tres.OK() {
		cdiags, err := configErrors(ctx, ncfg, tres.Diagnostics, merge(cfg.Overlay, own.stubs))
		if err != nil {
			return nil, err
		}
		return failed(append(diags, cdiags...)), nil
	}
	tagmanOverlay := tres.Overlay()

	ncfg.Overlay = merge(cfg.Overlay, own.stubs, staleNewman, tagmanOverlay)
	var scan *analysis.LocalMCP
	var positions map[string]token.Position
	if cfg.MCPDir != "" {
		const typed = packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports | packages.NeedDeps | packages.NeedModule
		pkgs, err := entry.Load(ctx, dir, tags, typed, merge(ncfg.Overlay, own.blankNewman), cfg.Patterns)
		if err != nil {
			return nil, err
		}
		for _, pkg := range pkgs {
			if pkg.PkgPath == ncfg.TargetPackage {
				var scanDiags diag.List
				scan, scanDiags = analysis.ScanOwnMCP(pkgs, pkg, own.isStub)
				diags = append(diags, FromList(scanDiags)...)
				break
			}
		}
		if diags.HasErrors() {
			return failed(diags), nil
		}
		if scan == nil {
			return nil, fmt.Errorf("could not load mcp target %s", ncfg.TargetPackage)
		}
		ncfg.Roots, positions = scan.Roots()
	}
	nres, err := newman.Run(ctx, ncfg)
	if err != nil {
		return nil, err
	}
	if scan != nil && !nres.OK() {
		missing := make(map[string]bool)
		for _, d := range nres.Diagnostics {
			if d.Code == "NM409" {
				key, _ := strings.CutPrefix(d.Message, "no module matches root ")
				missing[key] = true
			}
		}
		if scan.ValueRoots(ncfg.Roots, missing) {
			nres, err = newman.Run(ctx, ncfg)
			if err != nil {
				return nil, err
			}
		}
	}
	if own.out != nil {
		nres.Diagnostics = omitUnusedSharedMCP(nres.Diagnostics, own.out.Module)
	}
	if scan != nil {
		diags = append(diags, localNewmanDiagnostics(nres.Diagnostics, scan, positions)...)
	} else {
		diags = append(diags, fromNewman(nres.Diagnostics)...)
	}
	if !nres.OK() {
		return failed(diags), nil
	}
	newmanOverlay := nres.Overlay()

	prog, adiags, err := analysis.Load(analysis.Config{
		Context: ctx, Dir: dir, Patterns: cfg.Patterns, Tags: tags,
		Overlay: merge(cfg.Overlay, own.stubs, staleNewman, tagmanOverlay, newmanOverlay),
		Newman:  nres.Program, Stubs: own.isStub, Catalog: collectCatalog, InProcessMCP: scan != nil, HasOwnMCP: func() bool { return hasOwnMCP(ctx, cfg, tags, own) },
	})
	if err != nil {
		return nil, err
	}
	diags = append(diags, FromList(adiags)...)
	if adiags.HasErrors() {
		return failed(diags), nil
	}
	return &Loaded{Program: prog, Diagnostics: sorted(diags), Tagman: tres, Newman: nres,
		Dir: dir, Patterns: cfg.Patterns, Tags: tags, NetmanFiles: own.netman,
		NewmanFiles: own.newman, MCPObsolete: own.mcpObsolete, Scope: own.scope, ScopeSource: own.stubs[own.scope]}, nil
}

func failed(ds Diagnostics) *Loaded { return &Loaded{Diagnostics: sorted(ds)} }

// ownSpec reports whether src is an openapi.json that netman generated, the
// only one that it replaces or removes: it has the mark of netman, or it is
// one of v0.3.0 or earlier, which has no mark and is known by its content
// (see openapi.IsLegacy). The next Write gives that one the mark.
func OwnSpec(src []byte) bool { return openapi.IsGenerated(src) || openapi.IsLegacy(src) }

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
	mcpObsolete []string
	// patterns excludes standalone MCP commands when a pattern matched one.
	patterns []string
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
	// scope is the path of netman_scope_gen.go in out, or empty without out.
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

// IsNewmanFile reports whether name is a file name Newman generates.
func IsNewmanFile(name string) bool {
	return name == newman.DefaultFilename || name == newman.StructsFilename
}

// ownFiles lists the packages of cfg, and those of the main module they
// import, without type-checking them, to find the generated files. It lists
// those below Dir too, when the patterns may leave one out, to warn of the
// ones with directives.
func ownFiles(ctx context.Context, cfg Config, tags string, selection Config) (*own, error) {
	pkgs, err := entry.Load(ctx, cfg.Dir, tags, packages.NeedImports|packages.NeedDeps|packages.NeedModule, cfg.Overlay, cfg.Patterns)
	if err != nil {
		return nil, fmt.Errorf("netman: loading packages: %w", err)
	}
	read := func(f string) []byte {
		if src, ok := cfg.Overlay[f]; ok {
			return src
		}
		src, _ := os.ReadFile(f)
		return src
	}
	isStandalone := func(p *packages.Package) bool {
		if p.Name != "main" || len(p.GoFiles) == 0 {
			return false
		}
		dir := filepath.Dir(p.GoFiles[0])
		header := []byte(analysis.Header + "\n")
		return entry.IsOwnMCP(p, read) || hasMCPDestination(dir, read) ||
			bytes.HasPrefix(read(filepath.Join(dir, codegen.MCPScopeFilename)), header) ||
			bytes.HasPrefix(read(filepath.Join(dir, codegen.MCPLocalFilename)), header)
	}
	fset := token.NewFileSet()
	o := &own{}
	var target *packages.Package
	if cfg.MCPDir != "" {
		server, serverDiags := entry.Select(fset, slices.DeleteFunc(slices.Clone(pkgs), isStandalone), read, false)
		if serverDiags.HasErrors() {
			o.app = serverDiags
			return o, nil
		}
		if server == nil {
			return nil, fmt.Errorf("could not select the api package calling netman.Run for the mcp command")
		}
		o.app = serverRouteDependencies(fset, server, read)
		if o.app.HasErrors() {
			return o, nil
		}
		for _, pkg := range pkgs {
			if pkg.Module == nil || pkg.Module.Dir != cfg.Dir || pkg.Name != "main" || len(pkg.GoFiles) == 0 {
				continue
			}
			dir := filepath.Dir(pkg.GoFiles[0])
			if dir == cfg.MCPDir {
				continue
			}
			all := *pkg
			all.GoFiles = slices.Concat(pkg.GoFiles, pkg.IgnoredFiles)
			if declares(fset, &all, read, "main") {
				continue
			}
			o.mcpObsolete = append(o.mcpObsolete, ownedMCPFiles(cfg.Dir, dir, read)...)
		}
		apiPackages, err := entry.Load(ctx, selection.Dir, tags, packages.NeedModule, cfg.Overlay, selection.Patterns)
		if err != nil {
			return nil, err
		}
		selected := make(map[string]bool, len(apiPackages))
		for _, pkg := range apiPackages {
			selected[pkg.PkgPath] = true
		}
		pkgs = slices.DeleteFunc(pkgs, func(pkg *packages.Package) bool {
			return !selected[pkg.PkgPath] && (len(pkg.GoFiles) == 0 || filepath.Dir(pkg.GoFiles[0]) != cfg.MCPDir)
		})
		pkgs, target = targetPackages(pkgs, cfg.Dir, cfg.MCPDir)
		if target == nil || !entry.IsOwnMCP(target, read) {
			return nil, fmt.Errorf("%s must contain a main package calling netman.RunMCP", cfg.MCPDir)
		}
		o.patterns = packagePatterns(pkgs)
	} else if slices.ContainsFunc(pkgs, isStandalone) {
		pkgs = slices.DeleteFunc(pkgs, isStandalone)
		if len(pkgs) == 0 {
			_, o.app = entry.Select(fset, nil, read, true)
			return o, nil
		}
		for _, p := range pkgs {
			o.patterns = append(o.patterns, p.PkgPath)
		}
	}
	o.stubs = make(map[string][]byte)
	o.isStub = make(map[string]bool)
	o.blankNewman = make(map[string][]byte)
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
		if (p != target && isStandalone(p)) || !roots[p] && (p.Module == nil || !p.Module.Main) {
			return
		}
		seen[p.PkgPath] = true
		if !roots[p] {
			left(p)
		}
		if len(p.GoFiles) > 0 {
			manifest := filepath.Join(filepath.Dir(p.GoFiles[0]), analysis.MCPManifest)
			if OwnsMCPManifest(read(manifest)) {
				o.netman = append(o.netman, manifest)
			}
		}
		for _, f := range slices.Concat(p.GoFiles, p.IgnoredFiles) {
			switch base := filepath.Base(f); {
			case IsNewmanFile(base) && newman.IsGenerated(read(f)):
				o.blankNewman[f] = fmt.Appendf(nil, "package %s\n", p.Name)
				if base == newman.DefaultFilename {
					newmanFiles[f] = p
				}
			case (base == codegen.ScopeFilename || base == analysis.MCPFilename || base == analysis.MCPOwnFilename) && bytes.HasPrefix(read(f), []byte(analysis.Header+"\n")):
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
				if g := filepath.Join(filepath.Dir(f), openapi.Filename); OwnSpec(read(g)) {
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
	if target == nil {
		o.out, o.app = entry.Select(fset, pkgs, read, false)
	} else {
		o.out, o.app = entry.SelectMCP(fset, target, read)
		for _, name := range target.GoFiles {
			file, _ := parser.ParseFile(fset, name, read(name), parser.SkipObjectResolution)
			if file == nil {
				continue
			}
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == applicationName {
					o.app.Report(diag.HasApplication, fset.Position(fn.Name.Pos()), "an mcp command has no NewmanApplication: netman.RunMCP() is its entry point")
				}
			}
		}
	}
	switch {
	case o.out != nil && !o.app.HasErrors():
		dir := filepath.Dir(o.out.GoFiles[0])
		stub(filepath.Join(dir, analysis.Filename), o.out)
		o.scope = filepath.Join(dir, codegen.ScopeFilename)
		o.stubs[o.scope] = codegen.Scope(o.out.Name)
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
			if !seen[p.PkgPath] && !isStandalone(p) {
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
			for _, id := range TopLevel(file) {
				if analysis.IsReserved(id.Name) {
					o.reserved.Report(diag.Reserved, fset.Position(id.Pos()), "%s is reserved for code generated by netman; rename it", id.Name)
				}
			}
		}
	}
	return o, nil
}

func hasOwnMCP(ctx context.Context, cfg Config, tags string, own *own) bool {
	if own.out == nil || own.out.Module == nil {
		return false
	}
	root := own.out.Module.Dir
	pkgs, err := entry.Load(ctx, root, tags, packages.NeedModule, cfg.Overlay, []string{"./..."})
	if err != nil {
		return false
	}
	fset := token.NewFileSet()
	read := func(name string) []byte {
		if source, ok := cfg.Overlay[name]; ok {
			return source
		}
		return entry.ReadSource(name)
	}
	var patterns []string
	for _, pkg := range pkgs {
		if pkg.Module != nil && pkg.Module.Dir == root && declaresOwnMount(fset, pkg, read) {
			patterns = append(patterns, pkg.PkgPath)
		}
	}
	if len(patterns) == 0 {
		return false
	}
	typed, err := entry.Load(ctx, root, tags, packages.NeedTypes, cfg.Overlay, patterns)
	return err == nil && slices.ContainsFunc(typed, func(pkg *packages.Package) bool {
		return analysis.ValidMCPHook(pkg.Types)
	})
}

// OwnMCPCommands finds source entry points in the current module.
func OwnMCPCommands(ctx context.Context, root string) ([]string, error) {
	pkgs, err := entry.Load(ctx, root, analysis.TagsFlag(root, nil), packages.NeedModule, nil, []string{"./..."})
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, pkg := range pkgs {
		if pkg.Module != nil && pkg.Module.Dir == root && entry.IsOwnMCP(pkg, entry.ReadSource) {
			dirs = append(dirs, filepath.Dir(pkg.GoFiles[0]))
		}
	}
	slices.Sort(dirs)
	return dirs, nil
}

func serverRouteDependencies(fset *token.FileSet, pkg *packages.Package, read func(string) []byte) diag.List {
	var diags diag.List
	for _, name := range pkg.GoFiles {
		file, _ := parser.ParseFile(fset, name, read(name), parser.ParseComments|parser.SkipObjectResolution)
		if file == nil || ast.IsGenerated(file) {
			continue
		}
		diags = append(diags, analysis.CheckServerRouteDependencies(pkg.PkgPath, fset, file)...)
	}
	return diags
}

func declaresOwnMount(fset *token.FileSet, pkg *packages.Package, read func(string) []byte) bool {
	if !entry.IsOwnMCP(pkg, read) || !declares(fset, pkg, read, analysis.MCPHookName) {
		return false
	}
	mounts := 0
	for _, name := range pkg.GoFiles {
		file, _ := parser.ParseFile(fset, name, read(name), parser.ParseComments|parser.PackageClauseOnly)
		if file == nil || file.Doc == nil {
			continue
		}
		for _, comment := range file.Doc.List {
			fields := strings.Fields(comment.Text)
			if len(fields) == 0 || fields[0] != "//netman:mcp" {
				continue
			}
			if len(fields) != 2 || !analysis.ValidMCPMount(fields[1]) {
				return false
			}
			mounts++
		}
	}
	return mounts == 1
}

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
// topLevel returns the names that a file declares in its package: its
// functions, without the methods, and its types, constants and variables.
func TopLevel(file *ast.File) []*ast.Ident {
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

// ownsMCPManifest checks the exact root marker before replacing or removing JSON.
func OwnsMCPManifest(src []byte) bool {
	var doc map[string]json.RawMessage
	var generator string
	return json.Unmarshal(src, &doc) == nil &&
		json.Unmarshal(doc["x-generator"], &generator) == nil && generator == "netman"
}
