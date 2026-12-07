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

// MCP emits the descriptors and startup composition for a mounted server.
func MCP(prog *analysis.Program, routes []openapi.MCPRoute) ([]byte, error) {
	var src bytes.Buffer
	fmt.Fprintf(&src, "%s\n\npackage %s\n", analysis.Header, prog.Out.Name())
	if prog.API.MCP == "" {
		return src.Bytes(), nil
	}
	fmt.Fprintf(&src, `
import (
	netmanHTTP "net/http"

	netmanMCPRuntime "github.com/gucodero/netman/mcp"
)

func composeNetmanMCP(api netmanHTTP.Handler) (netmanHTTP.Handler, error) {
	cfg := netmanMCPRuntime.NewConfig(%q,`, prog.API.MCP)
	for _, r := range routes {
		fmt.Fprintf(&src, `
	netmanMCPRuntime.Route{
		RouteID: %q, Name: %q, Description: %q, Method: %q, Pattern: %q, Status: %d,
		InputSchema: []byte(%q), OutputSchema: []byte(%q),
		Bindings: netmanMCPRuntime.Bindings{
`, r.RouteID, r.Tool.Name, r.Tool.Description, r.Method, r.Path, r.Status, string(r.Tool.InputSchema), string(r.Tool.OutputSchema))
		for _, group := range []struct{ key, field string }{{"path", "Path"}, {"query", "Query"}, {"headers", "Headers"}} {
			if bindings, ok := r.Bindings[group.key].(map[string]string); ok {
				keys := make([]string, 0, len(bindings))
				for key := range bindings {
					keys = append(keys, key)
				}
				slices.Sort(keys)
				fmt.Fprintf(&src, "%s: map[string]string{", group.field)
				for _, key := range keys {
					fmt.Fprintf(&src, "%q: %q,", key, bindings[key])
				}
				src.WriteString("},\n")
			}
		}
		if r.Bindings["body"] != nil {
			fmt.Fprintln(&src, `Body: "json",`)
		}
		src.WriteString("},\n},")
	}
	src.WriteString(")\n")
	args := []string{"cfg"}
	for i, param := range prog.MCPHook.Params {
		name := fmt.Sprintf("p%d", i)
		fmt.Fprintf(&src, "%s, err := newmanInstance.%s()\nif err != nil { return nil, err }\n", name, param.Method)
		args = append(args, name)
	}
	fmt.Fprintf(&src, "if err := NetmanMCP(%s); err != nil { return nil, err }\nreturn cfg.ComposeWithRoutes(api", strings.Join(args, ", "))
	for _, route := range prog.Routes {
		fmt.Fprintf(&src, ", %q", route.Pattern)
	}
	if prog.API.OpenAPI != "" {
		fmt.Fprintf(&src, ", %q", prog.API.OpenAPI)
	}
	src.WriteString(")\n}\n")
	return format.Source(src.Bytes())
}
