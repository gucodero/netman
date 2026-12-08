package gen

import (
	"encoding/json"
	"go/types"

	newman "github.com/gucodero/newman/gen"
	tagman "github.com/gucodero/tagman/gen"

	"github.com/gucodero/netman/internal/analysis"
	"github.com/gucodero/netman/internal/openapi"
)

// Program describes what netman generated: the routes, and the programs of
// newman and tagman behind them. `netman -inspect` prints it.
type Program struct {
	// Package is the import path of the package of main, which receives
	// netman_gen.go.
	Package string `json:"package"`
	// Routes are in the order of their files.
	Routes        []Route        `json:"routes"`
	MCPOperations []MCPOperation `json:"mcpOperations,omitempty"`
	// API comes from the doc comment of the package of main.
	API API `json:"api"`
	// Server is NetmanConfig, if the application declares it.
	Server *Server         `json:"server,omitempty"`
	Newman *newman.Program `json:"newman"`
	Tagman *tagman.Program `json:"tagman"`
}

// MCPOperation describes a declaration and its static protocol contract.
type MCPOperation struct {
	Kind         string          `json:"kind"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Package      string          `json:"package"`
	Receiver     string          `json:"receiver"`
	Method       string          `json:"method"`
	File         string          `json:"file"`
	Line         int             `json:"line"`
	Column       int             `json:"column"`
	Doc          string          `json:"doc"`
	InputSchema  json.RawMessage `json:"inputSchema,omitempty"`
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	Annotations  map[string]bool `json:"annotations,omitempty"`
	Arguments    []MCPArgument   `json:"arguments,omitempty"`
	URI          string          `json:"uri,omitempty"`
	MIME         string          `json:"mime,omitempty"`
}

// MCPArgument describes a named prompt or resource template argument.
type MCPArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
}

// Route is a route and the handler that serves it.
type Route struct {
	// MCP is the static selection before the application configures the server.
	MCP     *MCPSelection `json:"mcp,omitempty"`
	Method  string        `json:"method"`
	Pattern string        `json:"pattern"`
	// Handler is the method, with the controller type and its full package
	// path: (*example.com/app/users.UsersController).Get.
	Handler string `json:"handler"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Doc     string `json:"doc,omitempty"`
	// In and Out are the types of the request and the response.
	In     string  `json:"in"`
	Out    string  `json:"out"`
	Status int     `json:"status"`
	Params []Param `json:"params,omitempty"`
	Body   *Param  `json:"body,omitempty"`
	// Validate says that In, or its Body, is validated.
	Validate bool `json:"validate,omitempty"`
	// Guards are the modules of newman that run first, by their method.
	Guards []string `json:"guards,omitempty"`
	// Middlewares wrap the request, outermost first, as //netman:use wrote
	// them.
	Middlewares []string `json:"middlewares,omitempty"`
	// Client is the method of netmanClient that calls the route in tests.
	Client string `json:"client"`
}

// MCPSelection identifies a statically selected MCP tool.
type MCPSelection struct {
	RouteID string `json:"routeId"`
	Name    string `json:"name"`
}

// API describes the application, in openapi.json.
type API struct {
	Title       string `json:"title"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	// OpenAPI is the path that serves openapi.json, if any.
	OpenAPI string `json:"openapi,omitempty"`
	MCP     string `json:"mcp,omitempty"`
}

// Server is the NetmanConfig of the application, which configures the
// server.
type Server struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	// Params are the types of the modules it receives.
	Params []string `json:"params,omitempty"`
}

// Param is a field of In read from the request.
type Param struct {
	Field string `json:"field"`
	In    string `json:"in"`             // path, query, header, cookie or body
	Name  string `json:"name,omitempty"` // of the parameter
	Type  string `json:"type"`
}

func describe(prog *analysis.Program, n *newman.Program, t *tagman.Program, contracts ...openapi.MCPContract) *Program {
	p := &Program{Package: prog.Out.Path(), Routes: []Route{}, Newman: n, Tagman: t,
		API: API{Title: prog.API.Title, Version: prog.API.Version, Description: prog.API.Description, OpenAPI: prog.API.OpenAPI, MCP: prog.API.MCP}}
	str := func(t types.Type) string { return types.TypeString(t, nil) }
	if c := prog.Config; c != nil {
		p.Server = &Server{File: c.Pos.Filename, Line: c.Pos.Line, Column: c.Pos.Column, Params: c.Types}
	}
	for _, r := range prog.Routes {
		d := Route{
			Method: r.Method, Pattern: r.Pattern, Handler: "(" + str(types.NewPointer(r.Type)) + ")." + r.Handler,
			File: r.Pos.Filename, Line: r.Pos.Line, Column: r.Pos.Column, Doc: r.Doc,
			In: str(r.In), Out: str(r.Out), Status: r.Status, Validate: r.Validate || r.BodyValidate,
			Client: "netmanClient." + r.Func,
		}
		if r.MCPName != "" {
			d.MCP = &MCPSelection{RouteID: r.MCPRouteID, Name: r.MCPName}
		}
		for _, q := range r.Params {
			d.Params = append(d.Params, Param{Field: q.Name, In: q.In, Name: q.Key, Type: str(q.Type)})
		}
		if r.Body != nil {
			d.Body = &Param{Field: r.Body.Name, In: "body", Type: str(r.Body.Type)}
		}
		for _, g := range r.Guards {
			d.Guards = append(d.Guards, g.Method)
		}
		for _, m := range r.Middlewares {
			d.Middlewares = append(d.Middlewares, m.Name)
		}
		p.Routes = append(p.Routes, d)
	}
	for i, op := range prog.MCPOperations {
		c := contracts[i]
		obj := op.Receiver.Obj()
		d := MCPOperation{Kind: op.Kind, ID: op.ID, Name: op.Name, Package: obj.Pkg().Path(), Receiver: obj.Name(), Method: op.Method,
			File: op.Pos.Filename, Line: op.Pos.Line, Column: op.Pos.Column, Doc: op.Doc,
			InputSchema: c.InputSchema, OutputSchema: c.OutputSchema, Annotations: c.Annotations, URI: c.URI, MIME: c.MIME}
		for _, arg := range c.Arguments {
			d.Arguments = append(d.Arguments, MCPArgument(arg))
		}
		p.MCPOperations = append(p.MCPOperations, d)
	}
	return p
}
