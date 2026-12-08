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
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	tagman "github.com/gucodero/tagman/gen"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/codegen"
	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/openapi"
	"github.com/gucodero/netman/internal/pipeline"
)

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
	// openapi.json, netman_gen_test.go, optional MCP files and netman_scope_gen.go, which has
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
	Program     *Program
	ownMCPRoot  string
	ownMCPPaths map[string]bool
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
	// Verification can also report a missing checksum, for a test import.
	if check := pipeline.ModuleSetupError(err, func() bool {
		return res != nil && slices.ContainsFunc(res.Diagnostics, func(d Diagnostic) bool {
			return d.IsError() && strings.Contains(d.Message, pipeline.MissingSum)
		})
	}); check != nil {
		return nil, check
	}
	return res, err
}

func run(ctx context.Context, cfg Config) (*Result, error) {
	loaded, err := pipeline.Load(ctx, pipeline.Config{Dir: cfg.Dir, Patterns: cfg.Patterns, Tags: cfg.Tags, Overlay: cfg.Overlay}, false)
	if err != nil {
		return nil, err
	}
	diags := pipelineDiagnostics(loaded.Diagnostics)
	if diags.HasErrors() {
		return failed(diags), nil
	}
	cfg.Dir, cfg.Patterns = loaded.Dir, loaded.Patterns
	prog, tres, nres, tags := loaded.Program, loaded.Tagman, loaded.Newman, loaded.Tags
	// The files of netman go next to the file of newman.
	outDir := filepath.Dir(nres.Path)
	switch d, err := foreignSpec(filepath.Join(outDir, openapi.Filename), cfg.Overlay); {
	case err != nil:
		return nil, err
	case d != nil:
		return failed(append(diags, pipelineDiagnostics(pipeline.FromList(d))...)), nil
	}
	// The tests of the output package are compiled with netman_gen.go and
	// netman_gen_test.go: what they declare is taken too.
	taken, tdiags := testNames(outDir, prog.Out.Name(), cfg.Overlay)
	diags = append(diags, pipelineDiagnostics(pipeline.FromList(tdiags))...)
	if tdiags.HasErrors() {
		return failed(diags), nil
	}
	files, odiags, bug := netmanFiles(prog, tres.Program, taken, outDir)
	diags = append(diags, odiags...)
	if bug != nil {
		return failed(append(diags, *bug)), nil
	}
	contracts, err := openapi.MCPContracts(prog, tres.Program)
	if err != nil {
		return nil, err
	}
	mcpFiles, err := generateMCP(prog, tres.Program, outDir, cfg.Overlay, loaded.NetmanFiles, contracts)
	if err != nil {
		return nil, err
	}
	if mcpFiles.diagnostic != nil {
		return failed(append(diags, *mcpFiles.diagnostic)), nil
	}
	files = append(files, mcpFiles.files...)
	if loaded.Scope != "" {
		files = append(files, File{Path: loaded.Scope, Source: loaded.ScopeSource})
	}
	// Stale: in another package. Nothing is removed in the output package,
	// where go generate runs netman and reads the files after the one with
	// the directive: a file that is gone stops it.
	for _, f := range loaded.NetmanFiles {
		if f != loaded.Scope && filepath.Dir(f) != outDir {
			files = append(files, File{Path: f})
		}
	}

	res := &Result{Program: describe(prog, nres.Program, tres.Program, contracts...)}
	for _, f := range tres.Files {
		res.Files = append(res.Files, File{Path: f.Path, Source: f.Source})
	}
	res.Files = append(res.Files, File{Path: nres.Path, Source: nres.Source})
	for _, f := range nres.Files {
		res.Files = append(res.Files, File{Path: f.Path, Source: f.Source})
	}
	for _, f := range loaded.NewmanFiles {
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
	warnings := pipelineDiagnostics(pipeline.FromList(odiags)) // what openapi.json leaves out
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
	if pipeline.OwnSpec(src) {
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

// The code of tagman and of newman for generated code that does not compile,
// and where each documents it, to say whose bug an error in a generated file
// is. They are copies of what the two keep internal: TestGeneratorContract
// fails when one is not what the versions of go.mod have.
const (
	tagmanInternal, tagmanInternalDoc = "TM901", "https://github.com/gucodero/tagman/blob/main/README.md#diagnósticos"
	newmanInternal, newmanInternalDoc = "NM901", "https://github.com/gucodero/newman/blob/main/doc/diagnostics.md#nm901"
)

func failed(diags Diagnostics) *Result { return &Result{Diagnostics: sorted(diags)} }

// testNames returns the names that the tests of the package name, in dir,
// declare: the generated files of the package are compiled with them, and
// cannot give those names to an import. It reports the ones that are
// reserved for netman, the uses of serve, which was removed (NT011), and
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
		for _, id := range pipeline.TopLevel(file) {
			if analysis.IsReserved(id.Name) {
				diags.Report(diag.Reserved, fset.Position(id.Pos()), "%s is reserved for code generated by netman; rename it", id.Name)
			}
			names = append(names, id.Name)
		}
		// What the file does not resolve is of the package, or undefined: a
		// serve there refers to the old entry point, called or not.
		for _, id := range file.Unresolved {
			if id.Name == "serve" {
				analysis.ReportServe(&diags, fset.Position(id.Pos()), true)
			}
		}
	}
	return names, diags
}

// firstDirective returns the position of the first //netman directive in
// files, which read returns the source of.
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
	for _, d := range pipelineDiagnostics(pipeline.FromList(l)) {
		switch base := filepath.Base(d.File); {
		case base == tagman.Filename:
			d.Code, d.Doc = tagmanInternal, tagmanInternalDoc
			d.Message = "tagman generated code that does not compile: " + d.Message
		case pipeline.IsNewmanFile(base):
			d.Code, d.Doc = newmanInternal, newmanInternalDoc
			d.Message = "newman generated code that does not compile: " + d.Message
		case base == analysis.Filename || base == codegen.TestFilename || base == codegen.ScopeFilename || base == analysis.MCPFilename:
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
		} else if filepath.Ext(f.Path) == ".go" {
			if src, err := os.ReadFile(f.Path); err == nil {
				out[f.Path] = packageClause(src)
			}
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
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		out = append(out, FileStatus{f.Path, Status(pipeline.FileStatus(f.Source, current, err == nil))})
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
	if r.ownMCPRoot != "" {
		return r.applyOwnMCP()
	}
	done := make([]FileStatus, 0, len(r.Files))
	for _, f := range r.Files {
		name := f.Path
		if owned := pipeline.MCPOwner(f.Path); owned != nil {
			src, err := os.ReadFile(name)
			switch {
			case err == nil && !owned(src):
				return done, fmt.Errorf("netman: %s was not generated by netman; move it or rename it", f.Path)
			case err != nil && !errors.Is(err, os.ErrNotExist):
				return done, err
			}
		}
		if f.Source == nil {
			switch err := os.Remove(name); {
			case err == nil:
				done = append(done, FileStatus{f.Path, Removed})
			case !errors.Is(err, os.ErrNotExist):
				return done, err
			}
			continue
		}
		if current, err := os.ReadFile(name); err == nil && bytes.Equal(current, f.Source) {
			done = append(done, FileStatus{f.Path, UpToDate})
			continue
		}
		tmp, err := os.CreateTemp(filepath.Dir(name), "."+filepath.Base(name)+".*")
		if err != nil {
			return done, err
		}
		tempName := tmp.Name()
		_, werr := tmp.Write(f.Source)
		if werr == nil {
			werr = tmp.Chmod(0o644)
		}
		if cerr := tmp.Close(); werr == nil {
			werr = cerr
		}
		if werr == nil {
			werr = os.Rename(tempName, name)
		}
		if werr != nil {
			_ = os.Remove(tempName)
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
