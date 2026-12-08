package analysis

import (
	"go/ast"
	"go/token"
	"go/types"

	newman "github.com/gucodero/newman/gen"
	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/internal/diag"
)

// LocalMCP analyzes the standalone operations before selecting the Newman
// graph, then binds their accessors once the selected graph is available.
type LocalMCP struct {
	analyzer *analyzer
	params   *types.Tuple
	at       token.Position
	diags    *diag.List
}

func ScanLocalMCP(pkgs []*packages.Package, out *packages.Package) (*LocalMCP, diag.List) {
	var diags diag.List
	a := &analyzer{out: out, pkgs: pkgs, fset: out.Fset, diags: &diags,
		mcpPos: token.Position{Filename: out.GoFiles[0]}}
	for _, pkg := range pkgs {
		if a.mcpFeature(pkg.PkgPath) == "" {
			continue
		}
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				if fd, ok := decl.(*ast.FuncDecl); ok && fd.Doc != nil {
					a.scanMCPOperation(pkg, fd, directives(a.fset, fd.Doc))
				}
			}
		}
	}
	a.checkMCPOperationNames()
	params, at := a.mcpHookSignature()
	return &LocalMCP{analyzer: a, params: params, at: at, diags: &diags}, diags
}

func (l *LocalMCP) Roots() ([]newman.ModuleKey, map[string]token.Position) {
	roots := []newman.ModuleKey{}
	positions := map[string]token.Position{}
	add := func(key newman.ModuleKey, pos token.Position) {
		if _, exists := positions[key.Type]; !exists {
			roots = append(roots, key)
			positions[key.Type] = pos
		}
	}
	for _, op := range l.analyzer.mcpOperations {
		recv := op.Receiver.Obj()
		add(newman.NamedTypeKey(recv.Pkg().Path(), "*"+recv.Name(), ""), l.analyzer.fset.Position(recv.Pos()))
	}
	for i := 1; i < l.params.Len(); i++ {
		p := l.params.At(i)
		add(newman.ModuleKey{Type: moduleKey(p.Type())}, l.analyzer.fset.Position(p.Pos()))
	}
	return roots, positions
}

func (l *LocalMCP) IsReceiver(key string) bool {
	for _, op := range l.analyzer.mcpOperations {
		if moduleKey(types.NewPointer(op.Receiver)) == key {
			return true
		}
	}
	return false
}

func (l *LocalMCP) Bind(graph *newman.Program) (*Program, diag.List) {
	a := l.analyzer
	a.cfg.Newman = graph
	a.modules = modules(graph)
	for _, op := range a.mcpOperations {
		a.bindMCPOperation(op)
	}
	hook := a.startupParams(&ServerConfig{Pos: l.at, Err: true}, MCPHookName, diag.MCPDependency, l.params, 1)
	return &Program{Out: a.out.Types, MCPOperations: a.mcpOperations, MCPHook: hook,
		Descriptions: collectDescriptions(a.pkgs, a.out)}, *l.diags
}
