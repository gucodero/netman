package mcpbin

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/codegen"
	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/entry"
	"github.com/gucodero/netman/internal/openapi"
	"github.com/gucodero/netman/internal/pipeline"
	newman "github.com/gucodero/newman/gen"
	tagman "github.com/gucodero/tagman/gen"
	"golang.org/x/tools/go/packages"
)

const legacySetup = `	routes, err := pinnedRoutes()
	if err != nil {
		return err
	}
	cfg := mcp.NewConfig("/mcp", routes...)
	if err := NetmanMCP(cfg); err != nil {
		return err
	}
	handler, err := cfg.Compose(nil)
	if err != nil {
		return err
	}
`

const legacyServe = "return netman.Serve(ctx, netman.Config{Addr: addr}, handler)"
const localServe = `return servePinnedMCP(func(handler http.Handler) error {
		return netman.Serve(ctx, netman.Config{Addr: addr}, handler)
	})`

//go:embed local.go.tmpl
var localMainSource []byte

func initLocal(dir string, data, client []byte) error {
	files := []scaffoldFile{{"main.go", localMainSource}, {manifestFile, data}, {outputFile, client}}
	_, statErr := os.Stat(dir)
	if err := scaffold(dir, files); err != nil {
		return err
	}
	if err := generateLocal(dir, client, false); err != nil {
		for _, f := range files {
			_ = os.Remove(filepath.Join(dir, f.name))
		}
		if errors.Is(statErr, os.ErrNotExist) {
			_ = os.Remove(dir)
		}
		return err
	}
	return nil
}

func generateLocal(dir string, client []byte, check bool) error {
	ctx := context.Background()
	root, err := moduleRoot(dir)
	if err != nil {
		return err
	}
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer rootFS.Close()
	path := func(name string) string { return filepath.Join(dir, name) }
	states := make(map[string]pipeline.FileState)
	for _, name := range []string{outputFile, codegen.MCPLocalFilename, codegen.MCPScopeFilename, newman.DefaultFilename, "main.go"} {
		if err := rememberLocalFile(rootFS, states, path(name)); err != nil {
			return err
		}
	}
	if err := checkLocalMCPOwner(dir, states); err != nil {
		return err
	}
	main, err := upgradeLocalMain(states[path("main.go")].Data)
	if err != nil {
		return err
	}
	scope := codegen.MCPScope()
	stub := []byte(header + "\npackage main\nimport \"net/http\"\nfunc servePinnedMCP(func(http.Handler) error) error { return nil }\n")
	overlay := map[string][]byte{path(outputFile): client, path(codegen.MCPScopeFilename): scope, path(codegen.MCPLocalFilename): stub}
	if main != nil {
		overlay[path("main.go")] = main
	}
	loaded, err := pipeline.LoadLocalMCP(ctx, root, dir, overlay)
	if err != nil {
		return err
	}
	if loaded.Diagnostics.HasErrors() {
		return errors.New(loaded.Diagnostics.Format(root))
	}
	contracts, err := openapi.MCPContracts(loaded.Program, loaded.Tagman.Program)
	if err != nil {
		return err
	}
	local, err := codegen.LocalMCP(loaded.Program, contracts)
	if err != nil {
		return err
	}
	overlay[path(codegen.MCPLocalFilename)] = local
	for k, v := range loaded.Tagman.Overlay() {
		overlay[k] = v
	}
	for k, v := range loaded.Newman.Overlay() {
		overlay[k] = v
	}
	pkgs, err := entry.Load(ctx, root, loaded.Tags, packages.NeedTypes|packages.NeedImports|packages.NeedDeps, overlay, loaded.Patterns)
	if err != nil {
		return err
	}
	var diags diag.List
	analysis.CompileErrors(pkgs, &diags)
	if diags.HasErrors() {
		return errors.New(pipeline.FromList(diags).Format(root))
	}

	var files []scaffoldFile
	for _, f := range loaded.Tagman.Files {
		files = append(files, scaffoldFile{f.Path, f.Source})
	}
	for _, f := range loaded.Newman.Files {
		files = append(files, scaffoldFile{f.Path, f.Source})
	}
	for _, f := range files {
		if err := rememberLocalFile(rootFS, states, f.name); err != nil {
			return err
		}
		state := states[f.name]
		if state.Info != nil && !newman.IsGenerated(state.Data) && !tagman.IsGenerated(state.Data) {
			return foreignLocalMCP(f.name)
		}
	}
	files = append(files,
		scaffoldFile{path(outputFile), client},
		scaffoldFile{path(codegen.MCPLocalFilename), local},
		scaffoldFile{path(codegen.MCPScopeFilename), scope},
		scaffoldFile{loaded.Newman.Path, loaded.Newman.Source})
	if main != nil {
		files = append(files, scaffoldFile{path("main.go"), main})
	}
	tx := pipeline.FileTransaction{Root: rootFS}
	for _, f := range files {
		state := states[f.name]
		if pipeline.FileStatus(f.data, state.Data, state.Info != nil) == "up-to-date" {
			continue
		}
		if check {
			return fmt.Errorf("%s is missing or out of date; run netman mcp generate -remote -local", f.name)
		}
		name, err := filepath.Rel(root, f.name)
		if err != nil {
			return tx.Rollback(err)
		}
		mode := os.FileMode(0o644)
		if state.Info != nil {
			mode = state.Info.Mode().Perm()
		}
		if err := tx.Set(name, state, f.data, mode); err != nil {
			return tx.Rollback(err)
		}
	}
	return nil
}

func rememberLocalFile(root *os.Root, states map[string]pipeline.FileState, path string) error {
	name, err := pipeline.LocalPath(root, path)
	if err != nil {
		return err
	}
	state, err := pipeline.ReadLocal(root, name)
	if err == nil {
		states[path] = state
	}
	return err
}

func checkLocalMCPOwner(dir string, states map[string]pipeline.FileState) error {
	hasNetmanHeader := func(src []byte) bool {
		return bytes.HasPrefix(src, []byte(analysis.Header+"\n"))
	}
	isLocalCommand := hasNetmanHeader(states[filepath.Join(dir, codegen.MCPScopeFilename)].Data) ||
		hasNetmanHeader(states[filepath.Join(dir, codegen.MCPLocalFilename)].Data)
	for _, name := range []string{outputFile, codegen.MCPLocalFilename, codegen.MCPScopeFilename, newman.DefaultFilename} {
		path := filepath.Join(dir, name)
		state := states[path]
		if state.Info == nil {
			continue
		}
		owned := hasNetmanHeader(state.Data)
		switch name {
		case outputFile:
			owned = bytes.HasPrefix(state.Data, []byte(header))
		case newman.DefaultFilename:
			owned = isLocalCommand && newman.IsGenerated(state.Data)
		}
		if !owned {
			return foreignLocalMCP(path)
		}
	}
	return nil
}

func foreignLocalMCP(path string) error {
	d := pipeline.Diagnostic{File: path, Severity: "error", Code: string(diag.ForeignMCP), Doc: diag.DocURL,
		Message: filepath.Base(path) + " was not generated for this mcp command; move it or rename it"}
	return errors.New(d.String())
}

// Upgrade the old scaffold's run body, preserving the user's hook and all
// other declarations. Custom entry points can use servePinnedMCP directly.
func upgradeLocalMain(src []byte) ([]byte, error) {
	before := []byte("func run() error {\n" + legacySetup)
	after := []byte(legacyServe + "\n}")
	if !bytes.Contains(src, before) || !bytes.Contains(src, after) {
		return nil, nil
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "main.go", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var start, end int
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "run" {
			start, end = fset.Position(fn.Pos()).Offset, fset.Position(fn.End()).Offset
			break
		}
	}
	run := src[start:end]
	if !bytes.HasPrefix(run, before) || !bytes.HasSuffix(run, after) {
		return nil, nil
	}
	httpName := "http"
	hasHTTP := false
	for _, spec := range file.Imports {
		path, _ := strconv.Unquote(spec.Path.Value)
		if path == "net/http" {
			hasHTTP = true
			if spec.Name != nil {
				httpName = spec.Name.Name
			}
			break
		}
	}
	serve := localServe
	switch httpName {
	case ".":
		serve = strings.Replace(serve, "http.Handler", "Handler", 1)
	case "_":
		return nil, errors.New("use a named net/http import in the standalone main.go")
	default:
		serve = strings.Replace(serve, "http.Handler", httpName+".Handler", 1)
	}
	body := run[len(before) : len(run)-len(after)]
	run = bytes.Join([][]byte{[]byte("func run() error {\n"), body, []byte(serve + "\n}")}, nil)
	src = bytes.Join([][]byte{src[:start], run, src[end:]}, nil)
	if !hasHTTP {
		// A separate declaration also works for customized import blocks.
		offset := fset.Position(file.Name.End()).Offset
		src = bytes.Join([][]byte{src[:offset], []byte("\n\nimport \"net/http\""), src[offset:]}, nil)
	}
	return format.Source(src)
}
