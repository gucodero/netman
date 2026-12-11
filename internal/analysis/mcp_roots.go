package analysis

import (
	"go/ast"
	"go/token"
	"go/types"

	newman "github.com/gucodero/newman/gen"
	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/internal/diag"
)

// MCPRoots collects the roots of the MCP command's Newman graph.
type MCPRoots struct {
	analyzer  *analyzer
	params    *types.Tuple
	keys      []newman.ModuleKey
	positions map[string]token.Position
	useValues map[string]types.Type
	required  map[string]bool
}

// ScanOwnMCP collects roots with the same directive and signature passes
// used after graph resolution.
func ScanOwnMCP(pkgs []*packages.Package, out *packages.Package, stubs map[string]bool) (*MCPRoots, diag.List) {
	var diags diag.List
	a := &analyzer{out: out, pkgs: pkgs, fset: out.Fset, diags: &diags,
		cfg: Config{Stubs: stubs, InProcessMCP: true}, typeUses: make(map[*types.TypeName]*typeUse),
		typeDocs: make(map[*ast.CommentGroup]bool), seen: make(map[string]bool),
		noMarshal: make(map[textField]bool), uncalled: make(map[textField]bool)}
	l := &MCPRoots{analyzer: a}
	a.roots = l
	for _, pkg := range pkgs {
		a.scanTypes(pkg)
	}
	for _, pkg := range pkgs {
		a.scan(pkg)
	}
	a.config()
	l.params, _ = a.mcpHookSignature()
	return l, diags
}

func (l *MCPRoots) require(t types.Type, at token.Position) {
	if l.required == nil {
		l.required = make(map[string]bool)
	}
	l.required[moduleKey(t)] = true
	l.add(t, at)
}

func (l *MCPRoots) add(t types.Type, at token.Position) {
	if l.positions == nil {
		l.positions = make(map[string]token.Position)
	}
	key := moduleKey(t)
	if _, exists := l.positions[key]; !exists {
		l.keys = append(l.keys, newman.ModuleKey{Type: key})
		l.positions[key] = at
	}
}

// addUse records the pointer form first, matching use's module lookup order.
func (l *MCPRoots) addUse(t types.Type, at token.Position) {
	ptr := types.NewPointer(t)
	if l.useValues == nil {
		l.useValues = make(map[string]types.Type)
	}
	l.useValues[moduleKey(ptr)] = t
	l.add(ptr, at)
}

// ValueRoots substitutes value modules only for unresolved //netman:use roots.
func (l *MCPRoots) ValueRoots(roots []newman.ModuleKey, missing map[string]bool) bool {
	changed := false
	for i, key := range roots {
		value := l.useValues[key.Type]
		if value != nil && missing[key.Type] && !l.required[key.Type] {
			at := l.positions[key.Type]
			roots[i].Type = moduleKey(value)
			l.positions[roots[i].Type] = at
			changed = true
		}
	}
	return changed
}

func (l *MCPRoots) Roots() ([]newman.ModuleKey, map[string]token.Position) {
	if l.keys == nil {
		l.keys = []newman.ModuleKey{}
	}
	for _, op := range l.analyzer.mcpOperations {
		recv := op.Receiver.Obj()
		l.require(types.NewPointer(op.Receiver), l.analyzer.fset.Position(recv.Pos()))
	}
	if l.params != nil {
		for i := 1; i < l.params.Len(); i++ {
			p := l.params.At(i)
			l.require(p.Type(), l.analyzer.fset.Position(p.Pos()))
		}
	}
	return l.keys, l.positions
}

func (l *MCPRoots) IsReceiver(key string) bool {
	for _, op := range l.analyzer.mcpOperations {
		if moduleKey(types.NewPointer(op.Receiver)) == key {
			return true
		}
	}
	return false
}

// CheckServerRouteDependencies diagnoses routes declared inside the API command.
func CheckServerRouteDependencies(pkg string, fset *token.FileSet, file *ast.File) diag.List {
	var diags diag.List
	for _, decl := range file.Decls {
		method, ok := decl.(*ast.FuncDecl)
		if !ok || method.Recv == nil || method.Doc == nil {
			continue
		}
		for _, d := range directives(fset, method.Doc) {
			if httpMethod(d.name) != "" {
				diags.Report(diag.MCPDependency, d.pos, "mcp router cannot import the route receiver from %s; move it to an importable package", pkg)
			}
		}
	}
	return diags
}
