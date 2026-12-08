package codegen

import (
	"bytes"
	"fmt"
	"go/format"
	"slices"
	"strings"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/openapi"
)

const (
	MCPLocalFilename = "mcp_local_gen.go"
	MCPScopeFilename = "mcp_scope_gen.go"
)

// MCPScope defines the only input supplied to a standalone operation's scope.
func MCPScope() []byte {
	return []byte(analysis.Header + "\n\npackage main\n\nimport \"context\"\n\nfunc NewmanScope(ctx context.Context) {}\n")
}

// MCP emits the descriptors and startup composition for a mounted server.
func MCP(prog *analysis.Program, routes []openapi.MCPRoute, contracts []openapi.MCPContract) ([]byte, error) {
	var src bytes.Buffer
	fmt.Fprintf(&src, "%s\n\npackage %s\n", analysis.Header, prog.Out.Name())
	if prog.API.MCP == "" {
		return src.Bytes(), nil
	}
	g := newGenerator(prog, []string{"panicValue", "values", "value", "ok", "api", "cfg", "err", "ctx", "in", "encode", "s", "receiver", "out"})
	http := g.pkg("net/http", "netmanHTTP")
	runtime := g.pkg("github.com/gucodero/netman/mcp", "netmanMCPRuntime")
	g.printf("func composeNetmanMCP(api %[1]s.Handler) (%[1]s.Handler, error) {\ncfg := %[2]s.NewConfig(%[3]q,", http, runtime, prog.API.MCP)
	for _, r := range routes {
		g.printf(`
	%s.Route{
		RouteID: %q, Name: %q, Description: %q, Method: %q, Pattern: %q, Status: %d,
		InputSchema: []byte(%q), OutputSchema: []byte(%q),
		Bindings: %s.Bindings{
`, runtime, r.RouteID, r.Tool.Name, r.Tool.Description, r.Method, r.Path, r.Status, string(r.Tool.InputSchema), string(r.Tool.OutputSchema), runtime)
		for _, group := range []struct{ key, field string }{{"path", "Path"}, {"query", "Query"}, {"headers", "Headers"}} {
			if bindings, ok := r.Bindings[group.key].(map[string]string); ok {
				keys := make([]string, 0, len(bindings))
				for key := range bindings {
					keys = append(keys, key)
				}
				slices.Sort(keys)
				g.printf("%s: map[string]string{", group.field)
				for _, key := range keys {
					g.printf("%q: %q,", key, bindings[key])
				}
				g.buf.WriteString("},\n")
			}
		}
		if r.Bindings["body"] != nil {
			g.printf("Body: \"json\",\n")
		}
		g.buf.WriteString("},\n},")
	}
	g.buf.WriteString(")\n")
	if len(contracts) != 0 {
		g.printf("if err := netmanRegisterMCPStructs(cfg); err != nil { return nil, err }\n")
	}
	g.mcpHook(prog.MCPHook, "return nil, err")
	if prog.InProcessMCP {
		g.printf("return cfg.ComposeInProcess(api)\n}\n")
	} else {
		g.printf("return cfg.ComposeWithRoutes(api")
		for _, route := range prog.Routes {
			g.printf(", %q", route.Pattern)
		}
		if prog.API.OpenAPI != "" {
			g.printf(", %q", prog.API.OpenAPI)
		}
		g.buf.WriteString(")\n}\n")
	}
	if len(contracts) != 0 {
		g.mcpRegistration(runtime, contracts, "ctx, nil")
	}
	src.WriteByte('\n')
	g.writeImports(&src)
	src.Write(g.buf.Bytes())
	return format.Source(src.Bytes())
}

func (g *generator) mcpHook(hook *analysis.ServerConfig, onError string) {
	args := []string{"cfg"}
	for i, param := range hook.Params {
		name := fmt.Sprintf("p%d", i)
		g.printf("%s, err := newmanInstance.%s()\nif err != nil { %s }\n", name, param.Method, onError)
		args = append(args, name)
	}
	g.printf("if err := NetmanMCP(%s); err != nil { %s }\n", strings.Join(args, ", "), onError)
}

func (g *generator) mcpRegistration(runtime string, contracts []openapi.MCPContract, scope string) {
	g.printf("func netmanRegisterMCPStructs(cfg *%s.Config) error {\n", runtime)
	for i, op := range g.prog.MCPOperations {
		g.mcpStruct(runtime, op, contracts[i], scope)
	}
	g.printf("return nil\n}\n")
}

// LocalMCP emits the standalone lifecycle and the shared operation adapters.
func LocalMCP(prog *analysis.Program, contracts []openapi.MCPContract) ([]byte, error) {
	var src bytes.Buffer
	fmt.Fprintf(&src, "%s\n\npackage %s\n", analysis.Header, prog.Out.Name())
	g := newGenerator(prog, []string{"panicValue", "values", "value", "ok", "serve", "routes", "cfg", "err", "ctx", "in", "encode", "s", "receiver", "out"})
	http := g.pkg("net/http", "netmanHTTP")
	errs := g.pkg("errors", "netmanErrors")
	runtime := g.pkg("github.com/gucodero/netman/mcp", "netmanMCPRuntime")
	g.printf(`func servePinnedMCP(serve func(%s.Handler) error) (err error) {
	routes, err := pinnedRoutes()
	if err != nil { return err }
	if err := newmanStart(); err != nil { return err }
	defer func() { err = %s.Join(err, newmanClose()) }()
	cfg := %s.NewConfig("/mcp", routes...)
	if err := netmanRegisterMCPStructs(cfg); err != nil { return err }
	`, http, errs, runtime)
	g.mcpHook(prog.MCPHook, "return err")
	g.printf(`handler, err := cfg.ComposeStandalone()
	if err != nil { return err }
	return serve(handler)
	}
	`)
	g.mcpRegistration(runtime, contracts, "ctx")
	src.WriteByte('\n')
	g.writeImports(&src)
	src.Write(g.buf.Bytes())
	return format.Source(src.Bytes())
}

func (g *generator) mcpStruct(runtime string, op *analysis.MCPOperation, c openapi.MCPContract, scope string) {
	ctx := g.pkg("context", "netmanContext")
	fmtPkg := g.pkg("fmt", "netmanFmt")
	inType := "struct{}"
	if op.In != nil {
		inType = g.typ(op.In)
	}
	g.printf("if err := %s.RegisterStruct(cfg, %s.StructOperation{Kind:%q, ID:%q, Name:%q, Description:%q, MIME:%q,\n",
		runtime, runtime, op.Kind, op.ID, op.Name, op.Doc, op.MIME)
	if op.Kind == "tool" {
		g.printf("InputSchema: []byte(%q), OutputSchema: []byte(%q),\n", string(c.InputSchema), string(c.OutputSchema))
		g.printf("Annotations: %s.Annotations{ReadOnlyHint:%t, IdempotentHint:%t, DestructiveHint:new(%t), OpenWorldHint:new(%t)},\n",
			runtime, c.Annotations["readOnlyHint"], c.Annotations["idempotentHint"], c.Annotations["destructiveHint"], c.Annotations["openWorldHint"])
	}
	if op.Kind == "prompt" && len(c.Arguments) != 0 {
		sdk := g.pkg("github.com/modelcontextprotocol/go-sdk/mcp", "netmanMCPSDK")
		g.printf("Arguments: []*%s.PromptArgument{", sdk)
		for _, arg := range c.Arguments {
			g.printf("{Name:%q, Description:%q, Required:%t},", arg.Name, arg.Description, arg.Required)
		}
		g.buf.WriteString("},\n")
	}
	g.buf.WriteString("}, ")
	if len(op.Arguments) == 0 {
		g.buf.WriteString("nil, ")
	} else {
		g.printf("func(in *%s, values map[string]string) {\n", inType)
		for _, arg := range op.Arguments {
			if arg.Required {
				g.printf("in.%s = values[%q]\n", arg.Decl.Name(), arg.Name)
			} else {
				g.printf("if value, ok := values[%q]; ok { in.%s = &value }\n", arg.Name, arg.Decl.Name())
			}
		}
		g.buf.WriteString("}, ")
	}
	if op.Validate {
		g.printf("func(in *%s) error { return in.Validate() }, ", inType)
	} else {
		g.buf.WriteString("nil, ")
	}
	g.printf(`func(ctx %s.Context, in %s, encode func(any) error) (err error) {
	s := newmanBeginScope(%s)
	defer func() {
 if panicValue := recover(); panicValue != nil {
 err = s.End(%s.Errorf("mcp operation panicked: %%v", panicValue))
 return
 }
		if err == nil { err = ctx.Err() }
		err = s.End(err)
	}()
	receiver, err := %s
	if err != nil { return err }
	if err = ctx.Err(); err != nil { return err }
	`, ctx, inType, scope, fmtPkg, access(op.Access))
	args := "ctx"
	if op.In != nil {
		args += ", in"
	}
	g.printf(`out, err := receiver.%s(%s)
	if err != nil { return err }
	if err = ctx.Err(); err != nil { return err }
	return encode(out)
	}); err != nil { return err }
	`, op.Method, args)
}
