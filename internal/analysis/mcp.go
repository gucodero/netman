package analysis

import (
	"go/token"
	"go/types"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/gucodero/netman/internal/diag"
	"github.com/gucodero/netman/internal/dispatch"
)

const (
	MCPFilename    = "mcp_gen.go"
	MCPOwnFilename = "netman_mcp_gen.go"
	MCPManifest    = "mcp.json"
	MCPHookName    = "NetmanMCP"
)

func (a *analyzer) mountMCP(d directive) {
	if a.mcpPos.IsValid() {
		a.diags.Report(diag.BadMCPDirective, d.pos, "the output package has two //netman:mcp directives")
		return
	}
	a.mcpPos = d.pos
	mount := strings.Join(d.args, " ")
	if len(d.args) != 1 || !ValidMCPMount(mount) {
		a.diags.Report(diag.BadMCPDirective, d.pos, "//netman:mcp takes a literal mount path such as /mcp")
		return
	}
	a.api.MCP = mount
}

func ValidMCPMount(mount string) bool {
	u, err := url.ParseRequestURI(mount)
	return err == nil && mount != "/" && path.Clean(mount) == mount &&
		u.Path == mount && u.Host == "" && strings.HasPrefix(mount, "/") && !strings.ContainsAny(mount, "{}#? \t\r\n")
}

var (
	mcpAcronym = regexp.MustCompile("([A-Z])([A-Z][a-z])")
	mcpWord    = regexp.MustCompile("([a-z0-9])([A-Z])")
	mcpName    = regexp.MustCompile("^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$")
	mcpRouteID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

func toolName(r *Route) string {
	stem := r.Func
	controller := r.Type.Obj().Name()
	// Keep any package prefix or numeric suffix added to the operation ID.
	identifier := upper(controller) + r.Handler
	if i := strings.LastIndex(stem, identifier); i >= 0 {
		base := strings.TrimSuffix(controller, "Controller")
		if base == "" {
			base = controller
		}
		stem = strings.ToValidUTF8(stem[:i], "�") + base + "_" + r.Handler + stem[i+len(identifier):]
	}
	return mcpSnake(stem)
}

func mcpSnake(stem string) string {
	stem = mcpAcronym.ReplaceAllString(stem, "${1}_${2}")
	stem = mcpWord.ReplaceAllString(stem, "${1}_${2}")
	return strings.ToLower(strings.Join(strings.FieldsFunc(stem, func(r rune) bool { return r == '_' }), "_"))
}

func (a *analyzer) checkMCP() {
	if mount := a.api.MCP; mount != "" {
		if a.api.OpenAPI != "" {
			a.checkMCPMount(mount, "GET", a.api.OpenAPI)
		}
		for _, r := range a.routes {
			a.checkMCPMount(mount, r.Method, r.Pattern)
		}
	}
	names, ids := make(map[string]string), make(map[string]string)
	for _, r := range a.routes {
		if !r.mcp.IsValid() {
			continue
		}
		if r.MCPRouteID == "" {
			r.MCPRouteID = r.Func
		}
		if other := ids[r.MCPRouteID]; other != "" {
			a.diags.Report(diag.BadMCPDirective, r.mcp, "%s and %s declare the same mcp route id %q", other, r.Func, r.MCPRouteID)
		}
		ids[r.MCPRouteID] = r.Func
		name := toolName(r)
		switch {
		case len(name) > 128 || !mcpName.MatchString(name):
			a.diags.Report(diag.BadMCPName, r.mcp, "%s.%s produces an invalid mcp tool name %q", r.Type.Obj().Name(), r.Handler, name)
		case names[name] != "":
			a.diags.Report(diag.BadMCPName, r.mcp, "%s and %s produce the same mcp tool name %q", names[name], r.Func, name)
		default:
			names[name], r.MCPName = r.Func, name
		}
		if _, err := url.PathUnescape(r.Pattern); err != nil || strings.ContainsAny(r.Pattern, "?# \t\r\n") || strings.HasPrefix(r.Pattern, "//") {
			a.diags.Report(diag.BadMCPBinding, r.Pos, "mcp cannot dispatch the route pattern %q", r.Pattern)
		}
		bindings := make(map[[2]string]bool)
		for _, p := range r.Params {
			key := p.Key
			if p.In == "header" {
				key = textproto.CanonicalMIMEHeaderKey(key)
			}
			binding := [2]string{p.In, key}
			switch {
			case p.In == "cookie" || p.In == "header" && !dispatch.FunctionalHeader(p.Key):
				a.diags.Report(diag.BadMCPBinding, a.fset.Position(p.Decl.Pos()), "mcp cannot bind %s parameter %q on %s", p.In, p.Key, r.Func)
			case bindings[binding]:
				a.diags.Report(diag.BadMCPBinding, a.fset.Position(p.Decl.Pos()), "mcp cannot bind %s parameter %q twice on %s", p.In, p.Key, r.Func)
			}
			bindings[binding] = true
		}
		if r.Doc == "" {
			a.diags.Report(diag.MCPNoDoc, r.Pos, "mcp tool %q has no handler comment; describe what the operation does", name)
		}
	}
}

// The outer MCP handler intercepts the mount before ServeMux can select
// an HTTP route. Probe each route with its own method, even when that
// method is not part of the MCP transport.
func (a *analyzer) checkMCPMount(mount, method, path string) {
	pattern := method + " " + path
	mux := http.NewServeMux()
	if refusal(mux, pattern) != "" {
		return
	}
	req := &http.Request{Method: method, URL: &url.URL{Path: mount}}
	if _, matched := mux.Handler(req); matched != "" {
		a.diags.Report(diag.MCPMountConflict, a.mcpPos, "mcp mount %s conflicts with HTTP route %s", mount, pattern)
	}
}

func (a *analyzer) mcpHook() *ServerConfig {
	if a.api.MCP == "" {
		return nil
	}
	params, at := a.mcpHookSignature()
	if params == nil {
		return nil
	}
	return a.startupParams(&ServerConfig{Pos: at, Err: true}, MCPHookName, diag.BadMCPHook, params, 1)
}

func (a *analyzer) mcpHookSignature() (*types.Tuple, token.Position) {
	obj := a.out.Types.Scope().Lookup(MCPHookName)
	if obj == nil {
		a.diags.Report(diag.BadMCPHook, a.mcpPos, "an mcp mount requires NetmanMCP to configure authentication and authorization")
		return nil, a.mcpPos
	}
	at := a.fset.Position(obj.Pos())
	if params := mcpHookParams(obj); params != nil {
		return params, at
	}
	a.diags.Report(diag.BadMCPHook, at, "declare func NetmanMCP(m *mcp.Config, modules...) error with singleton dependencies")
	return nil, at
}

// ValidMCPHook reports whether the command declares the required hook signature.
func ValidMCPHook(pkg *types.Package) bool {
	return pkg != nil && mcpHookParams(pkg.Scope().Lookup(MCPHookName)) != nil
}

func mcpHookParams(obj types.Object) *types.Tuple {
	fn, ok := obj.(*types.Func)
	if ok {
		sig := fn.Type().(*types.Signature)
		if sig.TypeParams().Len() == 0 && !sig.Variadic() && sig.Params().Len() > 0 &&
			sig.Results().Len() == 1 && isError(sig.Results().At(0).Type()) {
			if ptr, ok := types.Unalias(sig.Params().At(0).Type()).(*types.Pointer); ok && isNamed(ptr.Elem(), runtimePath+"/mcp", "Config") {
				return sig.Params()
			}
		}
	}
	return nil
}
