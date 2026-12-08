// Package mcp exposes selected netman HTTP routes and declared MCP operations. A standalone
// server can dispatch routes from a pinned contract after consulting a service.
//
// Register route descriptors with NewConfig, install the service's authentication
// and authorization hooks, and use Config.Compose to mount Streamable HTTP
// around the wrapped API. Every HTTP request is authenticated and the policy
// runs again when a tool is called, a prompt is fetched, or a resource is read.
//
// Reserve application security headers in Config.ReservedHeaders. Declare
// every path, query and body field that can select a tenant in
// Route.TenantSelectors. Application guards must check effective access to
// the tenant and resource, and can read the verified
// principal with PrincipalFromContext. Composed tools have their own additional
// Authorizer and are responsible for the checks and scopes of their operations.
package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Principal is the actor and tenant verified by the application.
type Principal struct{ Actor, Tenant string }

// Operation identifies an item for authorization. ID is stable across
// renames. Target is the concrete URI for resource reads and is canonical
// for resources declared with structs.
type Operation struct {
	Kind             string // "route", "tool", "prompt", "resource" or "resource_template"
	ID, Name, Target string
	Service          string // configured service for a gateway route
	Action           string // "list" or "call"
	Arguments        json.RawMessage
}

// Authorizer decides visibility and execution. It may run concurrently.
// Arguments are read-only and present only during execution.
type Authorizer func(context.Context, Principal, Operation) bool

// Annotations describes a tool's effects.
type Annotations struct {
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  bool   `json:"idempotentHint"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
	ReadOnlyHint    bool   `json:"readOnlyHint"`
	Title           string `json:"title,omitempty"`
}

// Bindings maps MCP property names to HTTP parameter names. Body is "json"
// when the route accepts a JSON body.
type Bindings struct {
	Path    map[string]string `json:"path,omitempty"`
	Query   map[string]string `json:"query,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    string            `json:"body,omitempty"`
}

// TenantSelector requires a string equal to the verified tenant at the given
// location. Keys are argument property names, from the group down.
type TenantSelector struct {
	Group string
	Keys  []string
}

// Route describes a selected HTTP operation. OutputSchema describes the
// complete MCP result, including the data wrapper or the 204 acknowledgment.
type Route struct {
	RouteID                   string `json:"routeId"`
	Name, Description         string
	Method, Pattern           string
	Status                    int
	Bindings                  Bindings
	InputSchema, OutputSchema json.RawMessage
	// Annotations defaults to the method's effects when nil.
	Annotations     *Annotations
	TenantSelectors []TenantSelector
}

// Tool is a composed operation. Handler returns the complete structured
// result. It may return a netman Problem for a public tool error.
type Tool struct {
	Name, Description         string
	InputSchema, OutputSchema json.RawMessage
	Annotations               Annotations
	Authorize                 Authorizer
	Handler                   func(context.Context, Principal, json.RawMessage) (any, error)
}

// Limits govern one MCP server. Zero selects the documented defaults.
type Limits struct {
	MaxRequestBodyBytes int64 // 1 MiB
	// MaxOutputBytes caps captured HTTP bodies and serialized MCP results,
	// including initialization, discovery and pagination. It excludes the
	// JSON-RPC envelope, transport framing and JSON-RPC error responses.
	// It defaults to 1 MiB. The minimum is 288 bytes or the size of an internal
	// error with its request ID and protocol fields, whichever is greater.
	MaxOutputBytes int
	MaxConcurrent  int           // 16 operations
	Timeout        time.Duration // 30 seconds
	PageSize       int           // 50 items
}

// Event is redacted telemetry. Stage is "http", "decoded", "operation",
// "policy" (outbound policy query), or "dispatch" (outbound API request).
// Hooks may run concurrently. RequestID is for correlation. Use Method, Tool
// and Outcome as metric labels. Unknown methods and tools use fixed labels.
type Event struct {
	Stage, RequestID, Method, Tool, Outcome string
	Status                                  int
	Duration                                time.Duration
}

// Config registers an MCP server before Compose or Connect starts it.
type Config struct {
	Path         string
	Instructions string
	// Authenticate verifies incoming credentials and returns the principal and
	// the verified Authorization value to send to route guards, or an empty
	// string to omit it. Leave the request body unread. With OAuth, the hook
	// runs after bearer verification and must return the same principal,
	// available through PrincipalFromContext. Any returned bearer credential
	// must be a separate token issued for the API. Returning the incoming
	// OAuth bearer token fails the request.
	// OAuth alone leaves the synthetic Authorization header empty.
	Authenticate func(*http.Request) (Principal, string, error)
	// OAuth optionally enables OAuth discovery and bearer verification.
	OAuth *OAuthConfig
	// Remote configures dispatch for routes compiled from a pinned manifest.
	Remote *RemoteConfig
	// ReservedHeaders lists application security headers that cannot be bound
	// as tool arguments, such as API keys and tenant or identity headers.
	// Names are matched case-insensitively in addition to the built-in list.
	ReservedHeaders  []string
	Authorize        Authorizer
	Challenge        string // defaults to Bearer without OAuth
	Limits           Limits
	MapProblem       ProblemMapper
	Telemetry        func(Event)
	standaloneLocal  bool
	gateway          []GatewayService
	routes           []Route
	tools            []Tool
	prompts          []prompt
	resources        []resource
	templates        []resourceTemplate
	structOperations []structOperation
}

type prompt struct {
	info sdk.Prompt
	run  sdk.PromptHandler
}

type resource struct {
	info sdk.Resource
	run  sdk.ResourceHandler
}

type resourceTemplate struct {
	info sdk.ResourceTemplate
	run  sdk.ResourceHandler
}

// NewConfig starts a registration with routes, before application overrides.
func NewConfig(mount string, routes ...Route) *Config {
	return &Config{Path: mount, routes: slices.Clone(routes)}
}

var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

func (c *Config) editRoute(id string, edit func(*Route)) error {
	for i := range c.routes {
		if c.routes[i].RouteID == id {
			edit(&c.routes[i])
			return nil
		}
	}
	return fmt.Errorf("netman/mcp: unknown route id %q", id)
}

// Rename changes the public name of a route by ID.
func (c *Config) Rename(id, name string) error {
	if !toolName.MatchString(name) {
		return fmt.Errorf("netman/mcp: invalid tool name %q", name)
	}
	return c.editRoute(id, func(r *Route) { r.Name = name })
}

// Describe changes a route's description by ID.
func (c *Config) Describe(id, description string) error {
	return c.editRoute(id, func(r *Route) { r.Description = description })
}

// SetAnnotations replaces a route's annotations.
func (c *Config) SetAnnotations(id string, annotations Annotations) error {
	return c.editRoute(id, func(r *Route) { r.Annotations = &annotations })
}

// SetDestructiveHint changes only the destructive annotation.
func (c *Config) SetDestructiveHint(id string, destructive bool) error {
	return c.editRoute(id, func(r *Route) {
		a := routeAnnotations(*r)
		a.DestructiveHint = &destructive
		r.Annotations = &a
	})
}

// SetTenantSelectors declares the tenant fields to check on a route.
func (c *Config) SetTenantSelectors(id string, selectors ...TenantSelector) error {
	return c.editRoute(id, func(r *Route) { r.TenantSelectors = selectors })
}

// Remove drops routes matching a path.Match pattern against their route IDs.
func (c *Config) Remove(pattern string) error {
	if _, err := path.Match(pattern, ""); err != nil {
		return err
	}
	before := len(c.routes)
	c.routes = slices.DeleteFunc(c.routes, func(r Route) bool {
		matches, _ := path.Match(pattern, r.RouteID)
		return matches
	})
	if len(c.routes) == before {
		return fmt.Errorf("netman/mcp: no route ids match %q", pattern)
	}
	return nil
}

// AddTool registers a composed tool with its own authorization policy.
func (c *Config) AddTool(t Tool) error {
	if !toolName.MatchString(t.Name) || t.Handler == nil || t.Authorize == nil {
		return fmt.Errorf("netman/mcp: composed tool %q requires a valid name, handler and authorizer", t.Name)
	}
	if c.gateway != nil && strings.Contains(t.Name, ".") {
		return fmt.Errorf("netman/mcp: gateway composed tool %q must have a name without dots", t.Name)
	}
	for _, other := range c.tools {
		if other.Name == t.Name {
			return fmt.Errorf("netman/mcp: duplicate tool %q", t.Name)
		}
	}
	c.tools = append(c.tools, t)
	return nil
}

// AddPrompt registers a prompt governed by Authorize.
func (c *Config) AddPrompt(info sdk.Prompt, run sdk.PromptHandler) error {
	if info.Name == "" || run == nil {
		return fmt.Errorf("netman/mcp: prompt requires a name and handler")
	}
	c.prompts = append(c.prompts, prompt{info, run})
	return nil
}

// AddResource registers a resource governed by Authorize.
func (c *Config) AddResource(info sdk.Resource, run sdk.ResourceHandler) error {
	if info.URI == "" || run == nil {
		return fmt.Errorf("netman/mcp: resource requires a URI and handler")
	}
	c.resources = append(c.resources, resource{info, run})
	return nil
}

// AddResourceTemplate registers a resource template governed by Authorize.
func (c *Config) AddResourceTemplate(info sdk.ResourceTemplate, run sdk.ResourceHandler) error {
	if info.URITemplate == "" || run == nil {
		return fmt.Errorf("netman/mcp: resource template requires a URI template and handler")
	}
	c.templates = append(c.templates, resourceTemplate{info, run})
	return nil
}

func routeAnnotations(r Route) Annotations {
	if r.Annotations != nil {
		return *r.Annotations
	}
	readOnly := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
	destructive := !readOnly
	return Annotations{
		ReadOnlyHint: readOnly, DestructiveHint: &destructive,
		IdempotentHint: r.Method == http.MethodPut || r.Method == http.MethodDelete,
	}
}
