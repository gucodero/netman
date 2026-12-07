package openapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/gucodero/netman/internal/analysis"
	tagman "github.com/gucodero/tagman/gen"
)

// MCPRoute is the static contract shared by the manifest and the Go emitter.
type MCPRoute struct {
	RouteID  string         `json:"routeId"`
	Method   string         `json:"method"`
	Path     string         `json:"path"`
	Status   int            `json:"status"`
	Bindings map[string]any `json:"bindings"`
	Tool     MCPTool        `json:"tool"`
}

type MCPTool struct {
	Name         string          `json:"name"`
	Description  string          `json:"description,omitempty"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	OutputSchema json.RawMessage `json:"outputSchema"`
	Annotations  map[string]bool `json:"annotations"`
}

// MCP uses the operation schemas before OpenAPI merges operations by path.
func MCP(prog *analysis.Program, rules *tagman.Program) ([]MCPRoute, []byte, error) {
	routes := []MCPRoute{}
	var g *generator
	for _, r := range prog.Routes {
		if r.MCPName == "" {
			continue
		}
		if g == nil {
			g = operationGenerator(prog, rules)
		}
		op := g.operation(r)
		bindings := object{}
		input := object{}
		var required []string
		params, _ := op["parameters"].([]any)
		for _, raw := range params {
			p := raw.(object)
			group, name := p["in"].(string), p["name"].(string)
			if group == "header" {
				group = "headers"
			}
			if input[group] == nil {
				input[group] = closedObject(object{}, nil)
				bindings[group] = map[string]string{}
			}
			bindings[group].(map[string]string)[name] = name
			groupSchema := input[group].(object)
			schema := p["schema"].(object)
			if description, ok := p["description"]; ok {
				schema["description"] = description
			}
			groupSchema["properties"].(object)[name] = schema
			if p["required"] == true {
				fields, _ := groupSchema["required"].([]string)
				if len(fields) == 0 {
					required = append(required, group)
				}
				groupSchema["required"] = append(fields, name)
			}
		}
		if body, ok := op["requestBody"].(object); ok {
			schema := contentSchema(body)
			setDescription(schema, g.docs.Lookup(r.Body.Decl))
			input["body"] = schema
			bindings["body"] = "json"
			required = append(required, "body")
		}
		output := closedObject(object{"status": object{"type": "integer", "const": 204}}, []string{"status"})
		if r.Status != http.StatusNoContent {
			response := op["responses"].(object)[strconv.Itoa(r.Status)].(object)
			output = closedObject(object{"data": contentSchema(response)}, []string{"data"})
		}
		in, err := json.Marshal(g.mcpSchema(closedObject(input, required), true))
		if err != nil {
			return nil, nil, err
		}
		out, err := json.Marshal(g.mcpSchema(output, false))
		if err != nil {
			return nil, nil, err
		}
		readOnly := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		routes = append(routes, MCPRoute{
			RouteID: r.MCPRouteID, Method: r.Method, Path: r.Pattern, Status: r.Status, Bindings: bindings,
			Tool: MCPTool{Name: r.MCPName, Description: r.Doc, InputSchema: in, OutputSchema: out,
				Annotations: map[string]bool{"readOnlyHint": readOnly, "destructiveHint": !readOnly,
					"idempotentHint": r.Method == http.MethodPut || r.Method == http.MethodDelete}},
		})
	}
	if len(routes) == 0 && prog.API.MCP == "" {
		return nil, nil, nil
	}
	src, err := json.MarshalIndent(object{"x-generator": "netman", "version": 1, "routes": routes}, "", "  ")
	return routes, append(src, '\n'), err
}

func contentSchema(o object) object {
	return o["content"].(object)["application/json"].(object)["schema"].(object)
}

func closedObject(properties object, required []string) object {
	o := object{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

func (g *generator) mcpSchema(root object, closed bool) object {
	defs := object{}
	var convert func(any) any
	convert = func(value any) any {
		switch val := value.(type) {
		case object:
			out := object{}
			for k, v := range val {
				switch k {
				case "$ref":
					name := strings.TrimPrefix(v.(string), "#/components/schemas/")
					out[k] = "#/$defs/" + name
					if defs[name] == nil {
						defs[name] = object{}
						defs[name] = convert(g.schemas[name])
					}
				case "properties":
					props := object{}
					for name, schema := range v.(object) {
						props[name] = convert(schema)
					}
					out[k] = props
				default:
					out[k] = convert(v)
				}
			}
			if closed && out["properties"] != nil && out["additionalProperties"] == nil {
				out["additionalProperties"] = false
			}
			return out
		case []any:
			items := make([]any, len(val))
			for i, item := range val {
				items[i] = convert(item)
			}
			return items
		default:
			return value
		}
	}
	out := convert(root).(object)
	if len(defs) > 0 {
		out["$defs"] = defs
	}
	return out
}
