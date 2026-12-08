package analysis

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"mime"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	newman "github.com/gucodero/newman/gen"
	"golang.org/x/tools/go/packages"

	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/mcpuri"
)

// MCPOperation describes an operation dispatched directly to a Newman module.
type MCPOperation struct {
	Kind, ID, Name, Doc, MIME string
	Pos                       token.Position
	Receiver                  *types.Named
	Method                    string
	Access                    Access
	In, Out                   types.Type
	Validate                  bool
	Annotations               map[string]bool
	Arguments                 []MCPArgument
	uri                       mcpuri.URI
}

type MCPArgument struct {
	Name     string
	Decl     *types.Var
	Required bool
}

var mcpExplicitName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func mcpOperation(name string) bool {
	return name == "tool" || name == "resource" || name == "prompt"
}

func (a *analyzer) scanMCPOperation(pkg *packages.Package, fd *ast.FuncDecl, dirs []directive) bool {
	index := slices.IndexFunc(dirs, func(d directive) bool { return mcpOperation(d.name) })
	if index < 0 {
		return false
	}
	d := dirs[index]
	if len(dirs) != 1 {
		a.diags.Report(diag.BadMCPDirective, d.pos, "an mcp method takes one operation directive and no HTTP directives")
		return true
	}
	if fd.Recv == nil {
		a.mcpReceiver(d)
		return true
	}
	fn, ok := pkg.TypesInfo.Defs[fd.Name].(*types.Func)
	if !ok {
		return true // The package loader reports the malformed declaration.
	}
	sig := fn.Signature()
	ptr, _ := types.Unalias(sig.Recv().Type()).(*types.Pointer)
	feature := a.mcpFeature(pkg.PkgPath)
	var recv *types.Named
	if ptr != nil {
		recv, _ = types.Unalias(ptr.Elem()).(*types.Named)
	}
	if feature == "" || recv == nil || !recv.Obj().Exported() ||
		!strings.HasSuffix(recv.Obj().Name(), "MCP") || !fd.Name.IsExported() {
		a.mcpReceiver(d)
		return true
	}
	if _, ok := recv.Underlying().(*types.Struct); !ok {
		a.mcpReceiver(d)
		return true
	}
	stem := strings.TrimSuffix(recv.Obj().Name(), "MCP")
	if stem == "" {
		stem = "MCP"
	}
	op := &MCPOperation{Kind: d.name, Pos: d.pos, Receiver: recv, Method: fd.Name.Name,
		Name: mcpSnake(stem + "_" + fd.Name.Name), Doc: commentText(fd.Doc)}
	if !a.mcpOperationArgs(op, d) || !a.mcpSignature(op, sig) {
		return true
	}
	if a.cfg.Newman == nil || a.bindMCPOperation(op) {
		a.mcpOperations = append(a.mcpOperations, op)
	}
	return true
}

func (a *analyzer) bindMCPOperation(op *MCPOperation) bool {
	recv := op.Receiver
	module, ok := a.modules[moduleKey(types.NewPointer(recv))]
	if !ok || module.Struct == "" {
		a.diags.Report(diag.MCPModule, a.fset.Position(recv.Obj().Pos()), "mcp receiver needs a struct module rule in newman.yaml")
		return false
	}
	op.Access = Access{Method: module.Method, InScope: module.InScope}
	if at, chain := a.httpDependency(module, map[int]bool{}); len(chain) != 0 {
		if !at.IsValid() {
			at = op.Pos
		}
		a.diags.Report(diag.MCPDependency, at, "mcp operation dependency is unavailable in this process or requires an http request").
			Details = []string{strings.Join(chain, " -> ")}
		return false
	}
	return true
}

func (a *analyzer) mcpFeature(pkg string) string {
	if a.out.Module == nil {
		return ""
	}
	for _, root := range []string{a.out.Module.Path, a.out.PkgPath} {
		if rel, ok := strings.CutPrefix(pkg, root+"/"); ok {
			if feature, layer, direct := layerOf(rel); direct && layer == "api" {
				return feature
			}
		}
	}
	return ""
}

func (a *analyzer) mcpReceiver(d directive) {
	a.diags.Report(diag.MCPReceiver, d.pos, "declare this mcp operation on an exported pointer method of an exported MCP struct in internal/<feature>/api")
}

func (a *analyzer) mcpOperationArgs(op *MCPOperation, d directive) bool {
	args := d.args
	bad := func() bool {
		a.diags.Report(diag.BadMCPDirective, d.pos, "invalid arguments or options for //netman:%s", d.name)
		return false
	}
	switch op.Kind {
	case "tool":
		op.Annotations = map[string]bool{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true}
		keys := map[string]string{"readonly": "readOnlyHint", "destructive": "destructiveHint", "idempotent": "idempotentHint", "openworld": "openWorldHint"}
		if len(args) != 0 && !strings.Contains(args[0], "=") && keys[args[0]] == "" {
			op.Name, args = args[0], args[1:]
		}
		seen := map[string]bool{}
		for _, arg := range args {
			key, value, explicit := strings.Cut(arg, "=")
			if !explicit {
				value = "true"
			}
			if keys[key] == "" || seen[key] || value != "true" && value != "false" {
				return bad()
			}
			seen[key] = true
			op.Annotations[key] = value == "true"
		}
	case "prompt":
		if len(args) > 1 || len(args) == 1 && strings.Contains(args[0], "=") {
			return bad()
		}
		if len(args) != 0 {
			op.Name = args[0]
		}
	case "resource":
		if len(args) < 1 || len(args) > 2 {
			return bad()
		}
		uri, err := mcpuri.Parse(args[0], true)
		if err != nil {
			a.diags.Report(diag.MCPURI, d.pos, "invalid or overlapping mcp resource uri or template: %q", args[0])
			return false
		}
		op.ID, op.uri, op.MIME = args[0], uri, "application/json"
		if len(uri.Variables()) != 0 {
			op.Kind = "resource_template"
		}
		if len(args) == 2 {
			value, ok := strings.CutPrefix(args[1], "mime=")
			media, params, err := mime.ParseMediaType(value)
			if !ok || err != nil || len(params) != 0 || !strings.Contains(media, "/") || strings.Contains(media, "*") {
				return bad()
			}
			op.MIME = media
		}
		return true
	}
	if !mcpExplicitName.MatchString(op.Name) {
		a.diags.Report(diag.BadMCPName, d.pos, "invalid mcp %s name %q", op.Kind, op.Name)
		return false
	}
	op.ID = op.Name
	return true
}

func (a *analyzer) mcpSignature(op *MCPOperation, sig *types.Signature) bool {
	bad := func(at token.Position, detail string) bool {
		a.diags.Report(diag.MCPSignature, at, "invalid mcp operation signature or dto for this directive").Details = []string{detail}
		return false
	}
	at := a.fset.Position(sig.Recv().Pos())
	count := 2
	if op.Kind == "resource" {
		count = 1
	}
	params, results := sig.Params(), sig.Results()
	if sig.Variadic() || op.Receiver.TypeParams().Len() != 0 || params.Len() != count ||
		!isNamed(params.At(0).Type(), "context", "Context") || results.Len() != 2 || !isError(results.At(1).Type()) {
		return bad(at, "use context.Context, an input dto when required, and (Out, error)")
	}
	op.Out = results.At(0).Type()
	stringType := types.Typ[types.String]
	switch {
	case op.Kind == "prompt" || strings.HasPrefix(op.MIME, "text/"):
		if !types.Identical(op.Out, stringType) {
			return bad(at, "this operation returns (string, error)")
		}
	case op.MIME != "" && op.MIME != "application/json":
		if !types.Identical(op.Out, types.NewSlice(types.Typ[types.Byte])) {
			return bad(at, "a binary resource returns ([]byte, error)")
		}
	default:
		if !mcpJSONType(op.Out, map[types.Type]bool{}) {
			return bad(at, "the result needs a representable JSON type")
		}
	}
	if count == 1 {
		return true
	}
	op.In = types.Unalias(params.At(1).Type())
	named, namedOK := op.In.(*types.Named)
	st, structOK := op.In.Underlying().(*types.Struct)
	if !namedOK || !structOK || a.hidden(op.In) != "" {
		return bad(a.fset.Position(params.At(1).Pos()), "use a named struct accessible from the output package")
	}
	op.Validate = hasValidate(named)
	variables := op.uri.Variables()
	names := map[string]bool{}
	for i := range st.NumFields() {
		f, tag := st.Field(i), reflect.StructTag(st.Tag(i))
		fieldAt := a.fset.Position(f.Pos())
		for _, key := range sources {
			if _, present := tag.Lookup(key); present {
				return bad(fieldAt, "remove the HTTP binding tag "+strconv.Quote(key))
			}
		}
		if op.Kind == "tool" {
			if field, key := mcpHTTPField(f.Type(), map[types.Type]bool{}); field != nil {
				return bad(a.fset.Position(field.Pos()), "remove the HTTP binding tag "+strconv.Quote(key))
			}
			if (f.Exported() || f.Embedded()) && tag.Get("json") != "-" && !mcpJSONType(f.Type(), map[types.Type]bool{}) {
				return bad(fieldAt, "use a representable JSON argument type")
			}
			continue
		}
		name, _, _ := strings.Cut(tag.Get("json"), ",")
		if !ValidJSONName(name) {
			name = f.Name()
		}
		required := types.Identical(f.Type(), stringType)
		if !f.Exported() || f.Embedded() || names[name] || tag.Get("json") == "-" ||
			(!required && (op.Kind != "prompt" || !types.Identical(f.Type(), types.NewPointer(stringType)))) ||
			(op.Kind == "resource_template" && !slices.Contains(variables, name)) {
			return bad(fieldAt, "match the resource variables with string fields or declare unique string and *string prompt arguments")
		}
		names[name] = true
		op.Arguments = append(op.Arguments, MCPArgument{Name: name, Decl: f, Required: required})
	}
	if op.Kind == "resource_template" && len(names) != len(variables) {
		return bad(at, "declare exactly one string field per resource template variable")
	}
	return true
}

func mcpHTTPField(t types.Type, seen map[types.Type]bool) (*types.Var, string) {
	t = types.Unalias(t)
	if seen[t] {
		return nil, ""
	}
	seen[t] = true
	switch t := t.Underlying().(type) {
	case *types.Pointer:
		return mcpHTTPField(t.Elem(), seen)
	case *types.Slice:
		return mcpHTTPField(t.Elem(), seen)
	case *types.Array:
		return mcpHTTPField(t.Elem(), seen)
	case *types.Map:
		return mcpHTTPField(t.Elem(), seen)
	case *types.Struct:
		for i := range t.NumFields() {
			f, tag := t.Field(i), reflect.StructTag(t.Tag(i))
			for _, key := range sources {
				if _, present := tag.Lookup(key); present {
					return f, key
				}
			}
			if tag.Get("json") != "-" && (f.Exported() || f.Embedded()) {
				if field, key := mcpHTTPField(f.Type(), seen); field != nil {
					return field, key
				}
			}
		}
	}
	return nil, ""
}

func mcpJSONType(t types.Type, seen map[types.Type]bool) bool {
	t = types.Unalias(t)
	if seen[t] || MarshalMethod(t, "MarshalJSON") != "" || MarshalMethod(t, "MarshalText") != "" {
		return true
	}
	seen[t] = true
	switch t := t.Underlying().(type) {
	case *types.Basic:
		return t.Info()&(types.IsBoolean|types.IsString|types.IsInteger|types.IsFloat) != 0 && t.Kind() != types.Uintptr
	case *types.Pointer:
		return mcpJSONType(t.Elem(), seen)
	case *types.Slice:
		return mcpJSONType(t.Elem(), seen)
	case *types.Array:
		return mcpJSONType(t.Elem(), seen)
	case *types.Map:
		key, _ := t.Key().Underlying().(*types.Basic)
		return ((key != nil && key.Info()&(types.IsString|types.IsInteger) != 0) || MarshalMethod(t.Key(), "MarshalText") != "") &&
			mcpJSONType(t.Elem(), seen)
	case *types.Struct:
		for i := range t.NumFields() {
			f := t.Field(i)
			if (f.Exported() || f.Embedded()) && reflect.StructTag(t.Tag(i)).Get("json") != "-" && !mcpJSONType(f.Type(), seen) {
				return false
			}
		}
		return true
	}
	return false
}

func (a *analyzer) httpDependency(m newman.Module, seen map[int]bool) (token.Position, []string) {
	if seen[m.ID] {
		return token.Position{}, nil
	}
	seen[m.ID] = true
	for _, dep := range m.Dependencies {
		if dep.Module == nil {
			continue
		}
		target := a.cfg.Newman.Modules[*dep.Module]
		if target.Kind == kindInput && target.Type == "*net/http.Request" {
			return a.mcpDependencyPosition(m, dep.Param), []string{fmt.Sprintf("%s.%s", m.Type, dep.Param), target.Type}
		}
		if at, chain := a.httpDependency(target, seen); len(chain) != 0 {
			return at, append([]string{fmt.Sprintf("%s.%s", m.Type, dep.Param)}, chain...)
		}
	}
	return token.Position{}, nil
}

func (a *analyzer) mcpDependencyPosition(m newman.Module, param string) token.Position {
	qualified := m.Func
	if m.Struct != "" {
		qualified = m.Struct
	}
	i := strings.LastIndexByte(qualified, '.')
	at := pos(m.Position)
	if i < 0 {
		return at
	}
	packages.Visit(a.pkgs, func(pkg *packages.Package) bool {
		if pkg.PkgPath != qualified[:i] || pkg.Types == nil {
			return true
		}
		var fields []*types.Var
		switch obj := pkg.Types.Scope().Lookup(qualified[i+1:]).(type) {
		case *types.TypeName:
			if st, ok := obj.Type().Underlying().(*types.Struct); ok {
				fields = slices.Collect(st.Fields())
			}
		case *types.Func:
			fields = slices.Collect(obj.Signature().Params().Variables())
		}
		for i, field := range fields {
			if field.Name() == param || param == "#"+strconv.Itoa(i) {
				at = a.fset.Position(field.Pos())
				break
			}
		}
		return false
	}, nil)
	return at
}

func (a *analyzer) checkMCPStructs() {
	if len(a.mcpOperations) != 0 && a.api.MCP == "" && (a.cfg.HasOwnMCP == nil || !a.cfg.HasOwnMCP()) {
		a.diags.Report(diag.MCPMountRequired, a.mcpOperations[0].Pos, "mcp struct operations require //netman:mcp <path> and a valid NetmanMCP hook in either the api or a standalone RunMCP command")
	}
	a.checkMCPOperationNames()
}

func (a *analyzer) checkMCPOperationNames() {
	type name struct{ kind, id string }
	names := map[name]token.Position{}
	for _, r := range a.routes {
		if r.MCPName != "" {
			names[name{"tool", r.MCPName}] = r.mcp
		}
	}
	for i, op := range a.mcpOperations {
		switch op.Kind {
		case "tool", "prompt":
			key := name{op.Kind, op.ID}
			if other := names[key]; other.IsValid() {
				a.diags.Report(diag.BadMCPName, op.Pos, "duplicate mcp %s name %q", op.Kind, op.Name).Details = []string{other.String()}
			}
			names[key] = op.Pos
		default:
			for _, other := range a.mcpOperations[:i] {
				if other.MIME != "" && op.uri.Overlaps(other.uri) {
					a.diags.Report(diag.MCPURI, op.Pos, "invalid or overlapping mcp resource uri or template: %q", op.ID).
						Details = []string{other.ID + " at " + other.Pos.String()}
				}
			}
		}
	}
}
