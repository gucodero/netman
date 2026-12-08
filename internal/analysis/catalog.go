package analysis

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"

	"github.com/gucodero/netman/internal/catalog"
	newman "github.com/gucodero/newman/gen"
)

type catalogBuilder struct {
	root      string
	packages  map[string]string
	locations map[string]string
	pieces    map[string]*catalog.Piece
	err       error
}

func (b *catalogBuilder) add(kind, id, feature, doc, at string) *catalog.Piece {
	if other := b.pieces[id]; other != nil {
		if b.err == nil {
			b.err = fmt.Errorf("netman: duplicate catalog %s id %q at %s and %s", kind, id, other.At, at)
		}
		return nil
	}
	p := &catalog.Piece{Kind: kind, ID: id, Feature: feature, Doc: doc, At: at, Uses: []catalog.Relation{}}
	b.pieces[id] = p
	return p
}

func (b catalogBuilder) use(from, to, evidence, at string) {
	if p := b.pieces[from]; p != nil && from != to && b.pieces[to] != nil {
		p.Uses = append(p.Uses, catalog.Relation{ID: to, Evidence: evidence, At: at})
	}
}

func (b catalogBuilder) at(file string, line int) string {
	if file == "" || line <= 0 {
		return ""
	}
	rel, known := b.locations[file]
	if !known {
		if real, err := filepath.EvalSymlinks(file); err == nil {
			if path, err := filepath.Rel(b.root, real); err == nil && filepath.IsLocal(path) {
				rel = filepath.ToSlash(path)
			}
		}
		b.locations[file] = rel
	}
	if rel == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d", rel, line)
}

func (b catalogBuilder) pos(pkg *packages.Package, pos token.Pos) string {
	p := pkg.Fset.PositionFor(pos, false)
	return b.at(p.Filename, p.Line)
}

func (b catalogBuilder) symbolID(obj types.Object) string {
	if obj == nil || obj.Name() == "_" || obj.Pkg() == nil || obj.Parent() != obj.Pkg().Scope() {
		return ""
	}
	return b.localID(obj.Pkg().Path() + "." + obj.Name())
}

func (b catalogBuilder) localID(qualified string) string {
	i := strings.LastIndexByte(qualified, '.')
	if i < 0 {
		return ""
	}
	pkg, ok := b.packages[qualified[:i]]
	if !ok {
		return ""
	}
	return pkg + qualified[i:]
}

func (b catalogBuilder) receiverID(t types.Type) string {
	t = types.Unalias(t)
	if ptr, ok := t.(*types.Pointer); ok {
		t = types.Unalias(ptr.Elem())
	}
	if n, ok := t.(*types.Named); ok {
		return b.symbolID(n.Obj())
	}
	return ""
}

func catalogKind(obj types.Object, layer string) string {
	errorType := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	switch obj := obj.(type) {
	case *types.TypeName:
		t := obj.Type()
		_, isStruct := t.Underlying().(*types.Struct)
		switch layer {
		case "api":
			if isStruct && strings.HasSuffix(obj.Name(), "Controller") {
				return "controller"
			}
		case "usecase":
			if isStruct && strings.HasSuffix(obj.Name(), "UseCase") {
				return "usecase"
			}
		case "data":
			if isStruct && strings.HasSuffix(obj.Name(), "Repository") {
				return "repositoryImplementation"
			}
		case "data/datasource":
			if isStruct && strings.HasSuffix(obj.Name(), "DataSource") {
				return "datasource"
			}
		case "domain":
			switch {
			case !types.IsInterface(t) && (types.Implements(t, errorType) || types.Implements(types.NewPointer(t), errorType)):
				return "domainError"
			case types.IsInterface(t) && strings.HasSuffix(obj.Name(), "Repository"):
				return "repository"
			case isStruct:
				return "entity"
			}
		}
		return "type"
	case *types.Var:
		if layer == "domain" && types.Implements(obj.Type(), errorType) {
			return "domainError"
		}
		return "variable"
	case *types.Const:
		if layer == "domain" && types.Implements(obj.Type(), errorType) {
			return "domainError"
		}
		return "constant"
	case *types.Func:
		return "function"
	}
	return ""
}

type catalogDecl struct {
	pkg       *packages.Package
	node      ast.Node
	id        string
	value     ast.Expr
	generated bool
}

func (a *analyzer) buildCatalog(pkgs []*packages.Package, docs Descriptions) (catalog.Catalog, error) {
	mod := a.out.Module
	root, err := filepath.EvalSymlinks(mod.Dir)
	if err != nil {
		return nil, err
	}
	b := catalogBuilder{root: root, packages: make(map[string]string), locations: make(map[string]string), pieces: make(map[string]*catalog.Piece)}
	packages.Visit(pkgs, func(pkg *packages.Package) bool {
		if pkg.Module != nil && pkg.Module.Path == mod.Path {
			dir := root
			if pkg.Module.Dir != mod.Dir {
				dir, _ = filepath.EvalSymlinks(pkg.Module.Dir)
			}
			if dir == root {
				b.packages[pkg.PkgPath] = strings.TrimPrefix(strings.TrimPrefix(pkg.PkgPath, mod.Path), "/")
			}
		}
		return true
	}, nil)
	layered := hasLayers(root)
	controllers := make(map[string]bool)
	routes := make(map[string]string)
	for _, r := range a.routes {
		if controller := b.symbolID(r.Type.Obj()); controller != "" {
			controllers[controller] = true
		}
	}
	omittedTypes := make(map[string]bool)
	var decls []catalogDecl
	for _, pkg := range pkgs {
		if _, local := b.packages[pkg.PkgPath]; !local {
			continue
		}
		feature, layer := "", ""
		if rel, ok := strings.CutPrefix(pkg.PkgPath, mod.Path+"/"); ok && layered {
			feature, layer, _ = layerOf(rel)
		}
		declare := func(obj types.Object, node ast.Node, doc string, value ast.Expr) {
			id := b.symbolID(obj)
			if id == "" {
				return
			}
			kind := catalogKind(obj, layer)
			owner := feature
			if typ, ok := obj.(*types.TypeName); ok && typ.Exported() && !typ.IsAlias() && strings.HasSuffix(typ.Name(), "MCP") {
				if _, ok := typ.Type().Underlying().(*types.Struct); ok {
					if feature := a.mcpFeature(pkg.PkgPath); feature != "" {
						kind, owner = "mcpStruct", feature
					}
				}
			}
			if at := b.pos(pkg, obj.Pos()); at != "" && kind != "" {
				b.add(kind, id, owner, doc, at)
				decls = append(decls, catalogDecl{pkg: pkg, node: node, id: id, value: value})
			}
		}
		for _, file := range pkg.Syntax {
			generated := ast.IsGenerated(file)
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					fn, ok := pkg.TypesInfo.Defs[d.Name].(*types.Func)
					if !ok {
						continue
					}
					if recv := fn.Signature().Recv(); recv != nil {
						if receiver := b.receiverID(recv.Type()); receiver != "" && b.pos(pkg, fn.Pos()) != "" {
							decls = append(decls, catalogDecl{pkg: pkg, node: d, id: receiver, generated: generated})
						}
					} else if !generated {
						declare(fn, d, commentText(d.Doc), nil)
					}
				case *ast.GenDecl:
					var previous *ast.ValueSpec
					for _, spec := range d.Specs {
						switch s := spec.(type) {
						case *ast.TypeSpec:
							obj := pkg.TypesInfo.Defs[s.Name]
							id := b.symbolID(obj)
							if !generated || controllers[id] {
								declare(obj, s, docs.Lookup(obj).Text, nil)
							}
							if b.pieces[id] == nil {
								omittedTypes[id] = true
							}
						case *ast.ValueSpec:
							if generated {
								continue
							}
							doc := s.Doc
							if doc == nil && !d.Lparen.IsValid() {
								doc = d.Doc
							}
							values := s
							if d.Tok == token.CONST {
								if len(s.Values) != 0 {
									previous = s
								} else if previous != nil {
									values = previous
								}
							}
							for i, name := range s.Names {
								var value ast.Expr
								if i < len(values.Values) {
									value = values.Values[i]
								} else if len(values.Values) == 1 {
									// A single multi-valued initializer supplies every name.
									value = values.Values[0]
								}
								declare(pkg.TypesInfo.Defs[name], values, commentText(doc), value)
							}
						}
					}
				}
			}
		}
	}

	if b.err != nil {
		return nil, b.err
	}

	// Resolve the physical handler position before adding routes or their edges.
	handlers := make(map[string]string)
	for _, d := range decls {
		if fn, ok := d.node.(*ast.FuncDecl); ok && fn.Recv != nil {
			handlers[d.id+"."+fn.Name.Name] = b.pos(d.pkg, fn.Name.Pos())
		}
	}
	moduleAccess := b.injections(a.cfg.Newman, omittedTypes)
	if b.err != nil {
		return nil, b.err
	}
	for _, r := range a.routes {
		controller := b.symbolID(r.Type.Obj())
		p := b.pieces[controller]
		handler := controller + "." + r.Handler
		at := handlers[handler]
		if p == nil || at == "" {
			continue
		}
		id := "route:" + r.MCPRouteID
		if r.MCPRouteID == "" {
			id = "route:" + r.Func
		}
		route := b.add("route", id, p.Feature, r.Doc, at)
		if b.err != nil {
			return nil, b.err
		}
		routes[handler] = id
		p.Kind = "controller"
		b.use(id, controller, "handler", at)
		route.Method, route.Pattern, route.MCPName = r.Method, r.Pattern, r.MCPName
		if module := moduleAccess[r.Controller]; module != controller {
			b.use(id, module, "controllerInjection", "")
		}
		for _, guard := range r.Guards {
			b.use(id, moduleAccess[guard], "guard", "")
		}
		for _, middleware := range r.Middlewares {
			target := b.symbolID(middleware.Func)
			if middleware.Module != nil {
				target = moduleAccess[*middleware.Module]
			}
			b.use(id, target, "middleware", "")
		}
	}
	mcpKinds := map[string]string{"tool": "mcpTool", "resource": "mcpResource", "resource_template": "mcpResourceTemplate", "prompt": "mcpPrompt"}
	for _, op := range a.mcpOperations {
		receiver := b.symbolID(op.Receiver.Obj())
		id := receiver + "." + op.Method
		piece := b.pieces[receiver]
		if piece == nil || handlers[id] == "" {
			continue
		}
		feature := a.mcpFeature(op.Receiver.Obj().Pkg().Path())
		piece.Kind, piece.Feature = "mcpStruct", feature
		p := b.add(mcpKinds[op.Kind], id, feature, op.Doc, handlers[id])
		if b.err != nil {
			return nil, b.err
		}
		p.MCPName = op.Name
		if op.MIME != "" {
			p.URI = op.ID
		}
		b.use(id, receiver, "receiver", handlers[id])
		if module := moduleAccess[op.Access]; module != receiver {
			b.use(receiver, module, "injection", "")
		}
		routes[id] = id
	}
	for _, d := range decls {
		id := d.id
		if fn, ok := d.node.(*ast.FuncDecl); ok && fn.Recv != nil {
			if route := routes[id+"."+fn.Name.Name]; route != "" {
				id = route
			} else if d.generated {
				continue
			}
		}
		b.sourceUses(id, d)
	}
	return catalog.New(b.pieces), nil
}

func (b catalogBuilder) sourceUses(id string, d catalogDecl) {
	if b.pieces[id] == nil {
		return
	}
	info := d.pkg.TypesInfo
	visit := func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			// The literal may be stored or passed as a callback.
			return false
		case *ast.CallExpr:
			if fn, ok := typeutil.Callee(info, n).(*types.Func); ok {
				target, evidence := b.symbolID(fn), "call"
				if recv := fn.Signature().Recv(); recv != nil {
					target = b.receiverID(recv.Type())
					if types.IsInterface(recv.Type()) {
						evidence = "interfaceCall"
					}
				}
				b.use(id, target, evidence, b.pos(d.pkg, n.Fun.Pos()))
			}
		case *ast.Ident:
			obj := info.Uses[n]
			switch obj.(type) {
			case *types.TypeName, *types.Var, *types.Const:
				b.use(id, b.symbolID(obj), "reference", b.pos(d.pkg, n.Pos()))
			}
		}
		return true
	}
	if fn, ok := d.node.(*ast.FuncDecl); ok {
		ast.Inspect(fn.Type, visit)
		if fn.Body != nil {
			ast.Inspect(fn.Body, visit)
		}
		return
	}
	if spec, ok := d.node.(*ast.ValueSpec); ok {
		if spec.Type != nil {
			ast.Inspect(spec.Type, visit)
		}
		if d.value != nil {
			ast.Inspect(d.value, visit)
		}
		return
	}
	ast.Inspect(d.node, visit)
}

// injections projects newman's graph onto local symbols. Named providers get
// distinct IDs so a binding cannot be confused with another provider of T.
func (b *catalogBuilder) injections(p *newman.Program, omittedTypes map[string]bool) map[Access]string {
	ids := make(map[int]string)
	accesses := make(map[Access]string)
	symbolOf := func(m newman.Module) string {
		if m.Struct != "" {
			return b.localID(m.Struct)
		}
		typ := strings.TrimPrefix(m.Type, "*")
		origin, _, _ := strings.Cut(typ, "[")
		if b.localID(origin) == "" {
			return ""
		}
		return b.relativeType(typ)
	}
	type provider struct{ symbol, name string }
	variants := make(map[provider]int)
	for _, m := range p.Modules {
		variants[provider{symbolOf(m), m.Name}]++
	}
	for _, m := range p.Modules {
		symbol := symbolOf(m)
		base := b.pieces[symbol]
		at := b.at(m.File, m.Line)
		if m.File != "" && at == "" {
			continue
		}
		synthetic := base == nil
		if synthetic {
			origin, _, _ := strings.Cut(symbol, "[")
			if m.Kind != "constructor" || at == "" || omittedTypes[origin] {
				continue
			}
			base = b.pieces[b.localID(m.Func)]
			if base == nil {
				continue
			}
		}
		id := base.ID
		multiple := symbol != "" && variants[provider{symbol, m.Name}] > 1
		if synthetic || m.Name != "" || multiple {
			if m.Kind == "constructor" && m.Struct == "" && b.pieces[b.localID(m.Func)] == nil {
				// An explicit provider needs its own in-module declaration.
				continue
			}
			id = symbol
			if id == "" {
				id = "module:" + b.relativeType(m.Type)
			}
			if m.Name != "" {
				id += "#" + m.Name
			}
			if multiple {
				// Distinguish providers of T and *T even when they share a name.
				id += "#type:" + b.relativeType(m.Type)
			}
			if at == "" {
				at = base.At
			}
			if b.add("module", id, base.Feature, base.Doc, at) == nil {
				return nil
			}
			b.use(id, base.ID, "provider", at)
		}
		ids[m.ID] = id
		if m.Method != "" {
			accesses[Access{Method: m.Method, InScope: m.InScope}] = id
		}
	}
	for _, m := range p.Modules {
		if ids[m.ID] == "" {
			continue
		}
		for _, dep := range m.Dependencies {
			if dep.Module == nil {
				continue
			}
			target := p.Modules[*dep.Module]
			if target.Kind != "collection" {
				continue
			}
			id := "module:" + b.relativeType(target.Type)
			at := b.at(m.File, m.Line)
			if at == "" {
				at = b.pieces[ids[m.ID]].At
			}
			if ids[target.ID] == "" {
				if b.add("collection", id, "", "", at) == nil {
					return nil
				}
				ids[target.ID] = id
			} else if piece := b.pieces[id]; catalog.CompareLocations(at, piece.At) < 0 {
				piece.At = at
			}
		}
	}
	for _, m := range p.Modules {
		for _, dep := range m.Dependencies {
			if dep.Module == nil {
				continue
			}
			evidence := "injection"
			switch {
			case m.Kind == "bound":
				evidence = "binding"
			case m.Kind == "collection":
				evidence = "collection"
			case dep.Via == "provider":
				evidence = "injectionProvider"
			}
			b.use(ids[m.ID], ids[*dep.Module], evidence, b.at(m.File, m.Line))
		}
	}
	return accesses
}

// Newman renders composite types with full import paths. Rewrite qualified
// local names relative to the module and prefix external paths with ext:.
// The colon is not valid in Go import paths.
var typeQualifier = regexp.MustCompile(`\.\.\.|"(?:[^"\\]|\\.)*"|[\pL\pN_./!~+-]+\.[\pL_][\pL\pN_]*`)

func (b catalogBuilder) relativeType(typ string) string {
	return typeQualifier.ReplaceAllStringFunc(typ, func(name string) string {
		if name == "..." || strings.HasPrefix(name, "\"") {
			return name
		}
		if id := b.localID(name); id != "" {
			return id
		}
		return "ext:" + name
	})
}
