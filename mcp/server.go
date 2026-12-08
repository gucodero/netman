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
	"slices"
	"strings"
	"sync"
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
	cfg              Config
	oauth            *oauthMount
	api              http.Handler
	remotes          []*remoteService
	remoteCollisions sync.Map // Principal to immutable set of colliding tool names
	gateway          bool
	routesByID       map[string]Route
	protocol         *sdk.Server
	slots            chan struct{}
	cursorKey        []byte
	wireOverhead     int
	tools            map[string]registeredTool
	prompts          map[string]*sdk.Prompt
	resources        map[string]*sdk.Resource
	templates        map[string]registeredTemplate
	structPrompts    map[string]structOperation
	structResources  map[string]structOperation
}

type registeredTool struct {
	info      *sdk.Tool
	op        Operation
	authorize Authorizer
	remote    *remoteService
	routeName string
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
	incoming      string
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
// application's ServeMux wrapped by netman.Handler. A standalone server
// configures Remote and can pass nil for api. A gateway uses AddService and
// passes nil for api.
func (c *Config) Compose(api http.Handler) (http.Handler, error) {
	return c.ComposeWithRoutes(api)
}

// ComposeStandalone starts a server with local authentication and authorization.
func (c *Config) ComposeStandalone() (http.Handler, error) {
	if c.Authenticate == nil || c.Authorize == nil {
		return nil, errors.New("netman/mcp: standalone local authenticate and authorize policies are required")
	}
	if len(c.routes) != 0 && c.Remote == nil {
		return nil, errors.New("netman/mcp: pinned routes require remote configuration")
	}
	cfg := *c
	cfg.standaloneLocal = true
	return cfg.Compose(nil)
}

// ComposeInProcess mounts MCP and OAuth metadata with an internal API router.
func (c *Config) ComposeInProcess(api http.Handler) (http.Handler, error) {
	if api == nil || c.Authenticate == nil || c.Authorize == nil {
		return nil, errors.New("netman/mcp: in-process router, authenticate and authorize policies are required")
	}
	if c.Remote != nil || c.gateway != nil {
		return nil, errors.New("netman/mcp: in-process composition cannot use remote or gateway services")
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
		if len(s.remotes) == 0 && !s.gateway {
			for _, route := range s.cfg.routes {
				if err := s.oauth.checkAPIPattern(route.Pattern); err != nil {
					return nil, err
				}
			}
		}
	}
	return s.httpHandler(false), nil
}

func (c *Config) build(api http.Handler) (*server, error) {
	cfg := *c
	if cfg.gateway != nil && (cfg.Remote != nil || api != nil || len(cfg.routes) != 0) {
		return nil, errors.New("netman/mcp: gateway cannot be combined with embedded or standalone routes")
	}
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
	if len(cfg.routes) != 0 && api == nil && cfg.Remote == nil {
		return nil, errors.New("netman/mcp: routes require a wrapped API handler")
	}
	remote, err := cfg.Remote.build(nil)
	if err != nil {
		return nil, err
	}
	s := &server{
		cfg: cfg, oauth: oauth, api: api, routesByID: make(map[string]Route), slots: make(chan struct{}, cfg.Limits.MaxConcurrent),
		cursorKey: make([]byte, 32), tools: make(map[string]registeredTool),
		prompts: make(map[string]*sdk.Prompt), resources: make(map[string]*sdk.Resource),
		templates: make(map[string]registeredTemplate), wireOverhead: wireOverhead,
	}
	rand.Read(s.cursorKey)
	capabilities := &sdk.ServerCapabilities{}
	if remote != nil {
		s.remotes = append(s.remotes, remote)
	}
	s.gateway = cfg.gateway != nil
	for _, service := range cfg.gateway {
		if service.OpenAPI && service.Policy == nil {
			return nil, fmt.Errorf("netman/mcp: service %q: OpenAPI requires a policy hook", service.Name)
		}
		if !service.OpenAPI && service.Policy != nil {
			return nil, fmt.Errorf("netman/mcp: service %q: policy hook requires an OpenAPI service", service.Name)
		}
		remote, err := service.Remote.build(service.Policy)
		if err != nil {
			return nil, fmt.Errorf("netman/mcp: service %q: %w", service.Name, err)
		}
		remote.name, remote.prefix = service.Name, service.Prefix
		s.remotes = append(s.remotes, remote)
	}
	if len(cfg.routes)+len(cfg.tools)+len(cfg.gateway) != 0 {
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
	if s.gateway {
		for i, service := range s.cfg.gateway {
			if err := s.registerRoutes(service.Routes, s.remotes[i], reserved); err != nil {
				return fmt.Errorf("netman/mcp: service %q: %w", service.Name, err)
			}
		}
	} else {
		var remote *remoteService
		if len(s.remotes) != 0 {
			remote = s.remotes[0]
		}
		if err := s.registerRoutes(s.cfg.routes, remote, reserved); err != nil {
			return err
		}
	}
	for _, tool := range s.cfg.tools {
		if s.cfg.Remote != nil && slices.ContainsFunc(s.cfg.routes, func(route Route) bool {
			return route.Name == tool.Name
		}) {
			return fmt.Errorf("netman/mcp: invalid or duplicate tool name %q", tool.Name)
		}
		if len(tool.InputSchema) == 0 {
			return fmt.Errorf("netman/mcp: composed tool %q requires an input schema", tool.Name)
		}
		if len(tool.OutputSchema) == 0 {
			return fmt.Errorf("netman/mcp: composed tool %q requires an output schema", tool.Name)
		}
		op := Operation{Kind: "tool", ID: tool.Name, Name: tool.Name}
		if err := s.registerTool(s.tools, op, tool.Description, tool.InputSchema, tool.OutputSchema, tool.Annotations, false,
			func(ctx context.Context, op Operation, _ map[string]any, out *jsonschema.Schema, _ func() error) (*sdk.CallToolResult, error) {
				p := requestIdentity(ctx).principal
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if s.gateway {
					ctx = context.WithValue(ctx, gatewayKey{}, s)
				}
				value, err := tool.Handler(ctx, p, op.Arguments)
				if err != nil {
					if errors.Is(err, errGatewayRouteUnavailable) {
						return toolError("route_unavailable", "The route is unavailable."), nil
					}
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

func (s *server) registerRoutes(routes []Route, remote *remoteService, reserved map[string]bool) error {
	catalog := s.tools
	if remote != nil {
		catalog = make(map[string]registeredTool)
		remote.tools = make(map[string]registeredTool)
		remote.contracts = make(map[string]string)
	}
	mount := s.cfg.Path
	if remote != nil {
		mount = ""
	}
	ids := make(map[string]bool)
	for _, route := range routes {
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
		if remote == nil {
			s.routesByID[route.RouteID] = route
		} else {
			remote.contracts[route.RouteID] = contractHash(route)
		}
		op := Operation{Kind: "route", ID: route.RouteID, Name: route.Name}
		if remote != nil {
			op.Service = remote.name
		}
		if err := s.registerTool(catalog, op, route.Description, route.InputSchema, route.OutputSchema, routeAnnotations(route), false,
			func(ctx context.Context, op Operation, args map[string]any, out *jsonschema.Schema, _ func() error) (*sdk.CallToolResult, error) {
				id := requestIdentity(ctx)
				if !tenantMatches(args, id.principal.Tenant, route.TenantSelectors) {
					if remote != nil {
						return nil, s.remoteUnavailable(ctx, op.Name, "tenant_denied")
					}
					return nil, unavailable()
				}
				if remote != nil {
					id.authorization = ""
				}
				req, err := route.request(ctx, args, op.Arguments, id)
				if err != nil {
					return toolError("invalid_arguments", "The arguments do not match the route bindings."), nil
				}
				if remote != nil {
					return s.dispatchRemote(ctx, remote, op, route, req, out)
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
		if remote != nil {
			item := catalog[route.Name]
			item.remote = remote
			remote.tools[route.RouteID] = item
		}
	}
	return nil
}

func (s *server) registerTool(catalog map[string]registeredTool, op Operation, desc string, in, out json.RawMessage, a Annotations, local bool,
	run func(context.Context, Operation, map[string]any, *jsonschema.Schema, func() error) (*sdk.CallToolResult, error)) error {
	if !toolName.MatchString(op.Name) || catalog[op.Name].info != nil {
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
	catalog[op.Name] = registeredTool{info: info, op: op, run: func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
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
