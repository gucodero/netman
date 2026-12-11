package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/textproto"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/internal/buildversion"
	"github.com/gucodero/netman/internal/dispatch"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/yosida95/uritemplate/v3"
)

type server struct {
	cfg             Config
	oauth           *oauthMount
	api             http.Handler
	protocol        *sdk.Server
	slots           chan struct{}
	cursorKey       []byte
	wireOverhead    int
	tools           map[string]registeredTool
	prompts         map[string]*sdk.Prompt
	resources       map[string]*sdk.Resource
	templates       map[string]registeredTemplate
	structPrompts   map[string]structOperation
	structResources map[string]structOperation
}

type registeredTool struct {
	info      *sdk.Tool
	op        Operation
	authorize Authorizer
	run       sdk.ToolHandler
}

type registeredTemplate struct {
	info  *sdk.ResourceTemplate
	match *uritemplate.Template
}

type identity struct {
	principal     Principal
	authorization string
	requestID     string
}

type identityKey struct{}

func requestIdentity(ctx context.Context) identity {
	id, _ := ctx.Value(identityKey{}).(identity)
	return id
}

// PrincipalFromContext returns the verified MCP principal in a policy,
// extension handler or synthetic API request.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	id, ok := ctx.Value(identityKey{}).(identity)
	return id.principal, ok
}

// Compose builds the MCP server. With embedded routes, api must be the
// application's ServeMux wrapped by netman.Handler. It may be nil if no
// routes are registered.
func (c *Config) Compose(api http.Handler) (http.Handler, error) {
	return c.ComposeWithRoutes(api)
}

// ComposeInProcess mounts MCP and OAuth metadata with an internal API router.
func (c *Config) ComposeInProcess(api http.Handler) (http.Handler, error) {
	if api == nil || c.Authenticate == nil || c.Authorize == nil {
		return nil, errors.New("netman/mcp: in-process router, authenticate and authorize policies are required")
	}
	s, err := c.build(api)
	if err != nil {
		return nil, err
	}
	return s.httpHandler(true), nil
}

// ComposeWithRoutes also checks the API's HTTP path patterns against the
// reserved OAuth metadata paths. Pass every ServeMux path pattern, without
// its method or host, including routes that are not exposed as MCP tools.
func (c *Config) ComposeWithRoutes(api http.Handler, patterns ...string) (http.Handler, error) {
	s, err := c.build(api)
	if err != nil {
		return nil, err
	}
	if s.oauth != nil {
		for _, pattern := range patterns {
			if err := s.oauth.checkAPIPattern(pattern); err != nil {
				return nil, err
			}
		}
		for _, route := range s.cfg.routes {
			if err := s.oauth.checkAPIPattern(route.Pattern); err != nil {
				return nil, err
			}
		}
	}
	return s.httpHandler(false), nil
}

func (c *Config) build(api http.Handler) (*server, error) {
	cfg := *c
	mount := cfg.Path
	u, err := url.ParseRequestURI(mount)
	if err != nil || mount == "/" || path.Clean(mount) != mount ||
		u.Path != mount || u.Host != "" || !strings.HasPrefix(mount, "/") ||
		strings.ContainsAny(mount, "{}# \t\r\n") {
		return nil, fmt.Errorf("netman/mcp: invalid mount path %q", mount)
	}
	if (cfg.Authenticate == nil && cfg.OAuth == nil) || cfg.Authorize == nil {
		return nil, errors.New("netman/mcp: authenticate and authorize policies are required")
	}
	var oauth *oauthMount
	if cfg.OAuth != nil {
		oauth, err = buildOAuth(*cfg.OAuth, mount)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Challenge == "" {
		cfg.Challenge = "Bearer"
	}
	impl := &sdk.Implementation{Name: "netman-mcp", Version: buildversion.Netman()}
	// The SDK adds server info and the result type after receiving middleware.
	// Reserve room for both fields on the new protocol, including a separator.
	fields, _ := json.Marshal(map[string]any{
		"_meta": sdk.Meta{sdk.MetaKeyServerInfo: impl}, "resultType": "input_required",
	})
	wireOverhead := len(fields) - 1
	// A long module version also increases the size of the smallest error
	// response that must carry our correlation ID.
	ctx := context.WithValue(context.Background(), identityKey{}, identity{requestID: rand.Text()})
	failure, _ := json.Marshal(internalError(ctx))
	if err := defaults(&cfg.Limits, max(minOutputBytes, len(failure)+wireOverhead)); err != nil {
		return nil, err
	}
	if len(cfg.routes) != 0 && api == nil {
		return nil, errors.New("netman/mcp: routes require a wrapped API handler")
	}
	s := &server{
		cfg: cfg, oauth: oauth, api: api, slots: make(chan struct{}, cfg.Limits.MaxConcurrent),
		cursorKey: make([]byte, 32), tools: make(map[string]registeredTool),
		prompts: make(map[string]*sdk.Prompt), resources: make(map[string]*sdk.Resource),
		templates: make(map[string]registeredTemplate), wireOverhead: wireOverhead,
	}
	rand.Read(s.cursorKey)
	capabilities := &sdk.ServerCapabilities{}
	if len(cfg.routes)+len(cfg.tools) != 0 {
		capabilities.Tools = &sdk.ToolCapabilities{}
	}
	for _, op := range cfg.structOperations {
		switch op.info.Kind {
		case "tool":
			capabilities.Tools = &sdk.ToolCapabilities{}
		case "prompt":
			capabilities.Prompts = &sdk.PromptCapabilities{}
		default:
			capabilities.Resources = &sdk.ResourceCapabilities{}
		}
	}
	s.protocol = sdk.NewServer(impl, &sdk.ServerOptions{
		Instructions: cfg.Instructions,
		Capabilities: capabilities,
		SetCacheable: func(_ context.Context, _ sdk.Request, cache *sdk.Cacheable) {
			*cache = privateCache()
		},
	})
	if err := s.register(); err != nil {
		return nil, err
	}
	s.protocol.AddReceivingMiddleware(s.receive)
	return s, nil
}

// minOutputBytes is the lower bound for the limit, even in a development build.
const minOutputBytes = 288

func defaults(l *Limits, minOutput int) error {
	if l.MaxRequestBodyBytes < 0 || (l.MaxOutputBytes != 0 && l.MaxOutputBytes < minOutput) || l.MaxConcurrent < 0 ||
		l.Timeout < 0 || l.PageSize < 0 {
		return fmt.Errorf("netman/mcp: limits must be positive and output must allow at least %d bytes", minOutput)
	}
	if l.MaxRequestBodyBytes == 0 {
		l.MaxRequestBodyBytes = 1 << 20
	}
	if l.MaxOutputBytes == 0 {
		l.MaxOutputBytes = 1 << 20
	}
	if l.MaxConcurrent == 0 {
		l.MaxConcurrent = 16
	}
	if l.Timeout == 0 {
		l.Timeout = 30 * time.Second
	}
	if l.PageSize == 0 {
		l.PageSize = 50
	}
	return nil
}

// Connect starts an in-memory server for application tests with a verified
// principal. Each connection has its own registration and cursor scope.
func (c *Config) Connect(ctx context.Context, api http.Handler, t *sdk.InMemoryTransport, p Principal) (*sdk.ServerSession, error) {
	if p.Actor == "" {
		return nil, errors.New("netman/mcp: a verified actor is required")
	}
	s, err := c.build(api)
	if err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, identityKey{}, identity{principal: p, requestID: rand.Text()})
	return s.protocol.Connect(ctx, t, nil)
}

func (s *server) register() error {
	reserved := make(map[string]bool, len(s.cfg.ReservedHeaders))
	for _, name := range s.cfg.ReservedHeaders {
		if !httpToken.MatchString(name) {
			return fmt.Errorf("netman/mcp: invalid reserved header %q", name)
		}
		reserved[textproto.CanonicalMIMEHeaderKey(name)] = true
	}
	if err := s.registerRoutes(reserved); err != nil {
		return err
	}
	for _, tool := range s.cfg.tools {
		if len(tool.InputSchema) == 0 {
			return fmt.Errorf("netman/mcp: composed tool %q requires an input schema", tool.Name)
		}
		if len(tool.OutputSchema) == 0 {
			return fmt.Errorf("netman/mcp: composed tool %q requires an output schema", tool.Name)
		}
		op := Operation{Kind: "tool", ID: tool.Name, Name: tool.Name}
		if err := s.registerTool(op, tool.Description, tool.InputSchema, tool.OutputSchema, tool.Annotations, false,
			func(ctx context.Context, op Operation, _ map[string]any, out *jsonschema.Schema, _ func() error) (*sdk.CallToolResult, error) {
				p := requestIdentity(ctx).principal
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				value, err := tool.Handler(ctx, p, op.Arguments)
				if err != nil {
					var problem *netman.Problem
					if errors.As(err, &problem) && problem != nil && problem.Status >= 400 && problem.Status < 600 {
						if problem.Status < 500 || (problem.Type != "" && problem.Type != "about:blank") {
							return s.problem(ctx, op, *problem, ""), nil
						}
					}
					return internalError(ctx), nil
				}
				return success(value, out, s.cfg.Limits.MaxOutputBytes), nil
			}); err != nil {
			return err
		}
		item := s.tools[tool.Name]
		item.authorize = tool.Authorize
		s.tools[tool.Name] = item
	}
	if err := s.registerExtensions(); err != nil {
		return err
	}
	if err := s.registerStructs(); err != nil {
		return err
	}
	s.installExtensions()
	return nil
}

func (s *server) registerRoutes(reserved map[string]bool) error {
	mount := s.cfg.Path
	ids := make(map[string]bool)
	for _, route := range s.cfg.routes {
		if route.RouteID == "" || ids[route.RouteID] {
			return fmt.Errorf("netman/mcp: missing or duplicate route id %q", route.RouteID)
		}
		ids[route.RouteID] = true
		// The descriptor is data. Snapshot its maps, slices and schemas.
		data, err := json.Marshal(route)
		if err != nil {
			return fmt.Errorf("netman/mcp: route %q: %w", route.RouteID, err)
		}
		route = Route{}
		if err := json.Unmarshal(data, &route); err != nil {
			return err
		}
		if err := validateRoute(route, mount, reserved); err != nil {
			return fmt.Errorf("netman/mcp: route %q: %w", route.RouteID, err)
		}
		op := Operation{Kind: "route", ID: route.RouteID, Name: route.Name}
		if err := s.registerTool(op, route.Description, route.InputSchema, route.OutputSchema, routeAnnotations(route), false,
			func(ctx context.Context, op Operation, args map[string]any, out *jsonschema.Schema, _ func() error) (*sdk.CallToolResult, error) {
				id := requestIdentity(ctx)
				if !tenantMatches(args, id.principal.Tenant, route.TenantSelectors) {
					return nil, unavailable()
				}
				req, err := route.request(ctx, args, op.Arguments, id)
				if err != nil {
					return toolError("invalid_arguments", "The arguments do not match the route bindings."), nil
				}
				if req.URL.Path == s.cfg.Path {
					return nil, unavailable()
				}
				w := &capture{header: make(http.Header), status: http.StatusOK, limit: s.cfg.Limits.MaxOutputBytes}
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				s.api.ServeHTTP(w, dispatch.ForRoute(req, route.Method+" "+route.Pattern))
				return s.routeResult(ctx, op, route, w, out), nil
			}); err != nil {
			return err
		}
	}
	return nil
}

func (s *server) registerTool(op Operation, desc string, in, out json.RawMessage, a Annotations, local bool,
	run func(context.Context, Operation, map[string]any, *jsonschema.Schema, func() error) (*sdk.CallToolResult, error)) error {
	if !toolName.MatchString(op.Name) || s.tools[op.Name].info != nil {
		return fmt.Errorf("netman/mcp: invalid or duplicate tool name %q", op.Name)
	}
	input, err := compileSchema(in)
	if err != nil {
		return fmt.Errorf("netman/mcp: tool %q input schema: %w", op.Name, err)
	}
	output, err := compileSchema(out)
	if err != nil {
		return fmt.Errorf("netman/mcp: tool %q output schema: %w", op.Name, err)
	}
	annotations, err := cloneJSON(sdk.ToolAnnotations(a))
	if err != nil {
		return err
	}
	info := &sdk.Tool{Name: op.Name, Description: desc, Annotations: annotations,
		InputSchema: json.RawMessage(bytes.Clone(in)), OutputSchema: json.RawMessage(bytes.Clone(out))}
	// Keep the tool catalog in netman so transport-level tool lookup cannot
	// distinguish an unavailable tool from a name absent from the catalog.
	s.tools[op.Name] = registeredTool{info: info, op: op, run: func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		op := op
		op.Name = req.Params.Name
		op.Action, op.Arguments = "call", req.Params.Arguments
		if len(op.Arguments) == 0 {
			op.Arguments = json.RawMessage("{}")
		}
		value, err := parseValue(op.Arguments)
		args, ok := value.(map[string]any)
		if local {
			if err != nil {
				return s.structError(ctx, op, malformedArguments(err))
			}
			if !ok {
				return s.structError(ctx, op, argumentProblem("#", "must be an object"))
			}
			// Let the typed adapter report tagman errors before checking
			// the published schema's constraints.
			return run(ctx, op, nil, output, func() error {
				return schemaArgumentProblem(input.Validate(value))
			})
		}
		if err != nil || !ok || input.Validate(value) != nil {
			return toolError("invalid_arguments", "The arguments do not match the input schema."), nil
		}
		return run(ctx, op, args, output, nil)
	}}
	return nil
}

func unavailable() *jsonrpc.Error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "item is unavailable"}
}

func privateCache() sdk.Cacheable { return sdk.Cacheable{CacheScope: "private"} }
