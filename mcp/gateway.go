package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// Decision confirms exposure and access for one operation. Nil metadata
// fields preserve the pinned values. Name is local to the service, without
// the gateway prefix.
type Decision struct {
	Exposed, Allowed  bool
	Name, Description *string
	Annotations       *Annotations
}

// GatewayPolicy is called with the verified principal and the operation's
// stable ID. Operation.Action is "list" or "call". On calls the hook receives
// a copy of the arguments. Returned metadata is public, and the effective name
// may appear in telemetry. Do not include arguments or secrets in the metadata.
// The hook may run concurrently and must respect ctx cancellation.
type GatewayPolicy func(context.Context, Principal, Operation) (Decision, error)

// GatewayService pairs pinned routes with one service's live policy and API.
type GatewayService struct {
	Name, Prefix string
	Remote       RemoteConfig
	Routes       []Route
	OpenAPI      bool // use local policy for an imported HTTP contract
	Policy       GatewayPolicy
}

// NewGateway starts a gateway registration. Each service prefix is joined to
// the service's effective tool name with a dot.
func NewGateway(mount string) *Config {
	return &Config{Path: mount, gateway: []GatewayService{}}
}

var gatewayPrefix = regexp.MustCompile(`^[a-z0-9_-]+$`)

// AddService registers a service with an independent route ID namespace.
func (c *Config) AddService(service GatewayService) error {
	if c.gateway == nil || !toolName.MatchString(service.Name) {
		return fmt.Errorf("netman/mcp: invalid gateway service %q", service.Name)
	}
	if !gatewayPrefix.MatchString(service.Prefix) {
		return fmt.Errorf("netman/mcp: invalid prefix %q for gateway service %q", service.Prefix, service.Name)
	}
	for _, other := range c.gateway {
		if service.Name == other.Name {
			return fmt.Errorf("netman/mcp: duplicate gateway service %q", service.Name)
		}
		if service.Prefix == other.Prefix {
			return fmt.Errorf("netman/mcp: duplicate gateway service prefix %q", service.Prefix)
		}
	}
	service.Routes = slices.Clone(service.Routes)
	c.gateway = append(c.gateway, service)
	return nil
}

func (r *remoteService) policyQuery(action, name string, args json.RawMessage) policyQuery {
	ids := make([]string, 0, len(r.tools))
	for id := range r.tools {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return policyQuery{Version: policyVersion, RouteIDs: ids, Action: action, Name: name, Arguments: args}
}

func (s *server) remotePolicy(ctx context.Context, remote *remoteService, q policyQuery) (policy policyResponse, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	if ctx.Err() != nil || len(q.RouteIDs) == 0 {
		return policyResponse{}, false
	}
	if remote.policy != nil {
		return s.localGatewayPolicy(ctx, remote, q)
	}
	return s.queryPolicy(ctx, remote, q)
}

func (s *server) localGatewayPolicy(ctx context.Context, remote *remoteService, q policyQuery) (policyResponse, bool) {
	timeout := remote.cfg.PolicyTimeout
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline)/2)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	principal := requestIdentity(ctx).principal
	response := policyResponse{Version: policyVersion, Principal: principal, Routes: make(map[string]policyDecision)}
	for _, id := range q.RouteIDs {
		if ctx.Err() != nil {
			return policyResponse{}, false
		}
		item := remote.tools[id]
		op := item.op
		op.Action = "list"
		if q.Action == "call" && id == q.targetID {
			op.Action, op.Arguments = "call", bytes.Clone(q.Arguments)
			op.Name = remote.prefix + "." + q.Name
		}
		d, err := remote.policy(ctx, principal, op)
		if err != nil {
			// An unconfirmed route cannot participate in discovery or dispatch.
			continue
		}
		effective := policyDecision{Exposed: d.Exposed, Allowed: d.Allowed, Name: item.info.Name,
			Description: item.info.Description, Annotations: Annotations(*item.info.Annotations),
			ContractHash: remote.contracts[id]}
		if d.Name != nil {
			effective.Name = *d.Name
		}
		if d.Description != nil {
			effective.Description = *d.Description
		}
		if d.Annotations != nil {
			effective.Annotations = *d.Annotations
		}
		response.Routes[id] = effective
	}
	return response, ctx.Err() == nil
}

func (s *server) serviceTools(ctx context.Context, remote *remoteService, action string, args json.RawMessage, name string) map[string]registeredTool {
	q := remote.policyQuery(action, name, args)
	if action == "resolve" {
		q.Action, q.Name = "list", ""
	}
	policy, ok := s.remotePolicy(ctx, remote, q)
	catalog := make(map[string]registeredTool)
	if !s.gateway {
		maps.Copy(catalog, s.tools)
	}
	if !ok {
		if s.cfg.standaloneLocal {
			for name := range s.knownRemoteCollisions(ctx) {
				delete(catalog, name)
			}
		}
		return catalog
	}
	names := make(map[string]int)
	for id, item := range remote.tools {
		d := policy.Routes[id]
		if !d.Exposed || !toolName.MatchString(d.Name) {
			continue
		}
		public := d.Name
		if s.gateway {
			if strings.Contains(d.Name, ".") {
				continue
			}
			public = remote.prefix + "." + d.Name
			if !toolName.MatchString(public) {
				continue
			}
		}
		names[public]++
		if (!d.Allowed && action != "resolve") || (name != "" && d.Name != name) ||
			d.ContractHash != remote.contracts[id] {
			continue
		}
		info := *item.info
		annotations := sdk.ToolAnnotations(d.Annotations)
		info.Name, info.Description, info.Annotations = public, d.Description, &annotations
		item.info, item.op.Name, item.routeName = &info, public, d.Name
		catalog[public] = item
	}
	if s.cfg.standaloneLocal {
		// Only successful policy queries replace the last confirmed collisions.
		collisions := make(map[string]struct{})
		for name := range s.tools {
			if names[name] != 0 {
				collisions[name] = struct{}{}
			}
		}
		principal := requestIdentity(ctx).principal
		if len(collisions) == 0 {
			s.remoteCollisions.Delete(principal)
		} else {
			s.remoteCollisions.Store(principal, collisions)
		}
	}
	for name, count := range names {
		if count > 1 || (!s.gateway && s.tools[name].info != nil) {
			delete(catalog, name)
		}
	}
	return catalog
}

func (s *server) knownRemoteCollisions(ctx context.Context) map[string]struct{} {
	cached, _ := s.remoteCollisions.Load(requestIdentity(ctx).principal)
	collisions, _ := cached.(map[string]struct{})
	return collisions
}

func (s *server) hasRemoteCollision(ctx context.Context, name string) bool {
	_, found := s.knownRemoteCollisions(ctx)[name]
	return found
}

func (s *server) remoteTools(ctx context.Context) map[string]registeredTool {
	results := make(chan map[string]registeredTool, len(s.remotes))
	for _, remote := range s.remotes {
		go func() { results <- s.serviceTools(ctx, remote, "list", nil, "") }()
	}
	catalog := make(map[string]registeredTool)
	if s.gateway {
		maps.Copy(catalog, s.tools)
	}
	for range s.remotes {
		select {
		case tools := <-results:
			maps.Copy(catalog, tools)
		case <-ctx.Done():
			return nil
		}
	}
	return catalog
}

func (s *server) remoteCall(ctx context.Context, args json.RawMessage, name string) map[string]registeredTool {
	if !toolName.MatchString(name) {
		return nil
	}
	if !s.gateway {
		return s.serviceTools(ctx, s.remotes[0], "call", args, name)
	}
	prefix, local, dotted := strings.Cut(name, ".")
	if !dotted {
		return s.tools
	}
	if local == "" || strings.Contains(local, ".") {
		return nil
	}
	for _, remote := range s.remotes {
		if remote.prefix == prefix {
			return s.serviceTools(ctx, remote, "resolve", nil, local)
		}
	}
	return nil
}

func (s *server) confirmGatewayCall(ctx context.Context, item registeredTool, args json.RawMessage) bool {
	remote := item.remote
	q := remote.policyQuery("call", item.routeName, args)
	q.targetID = item.op.ID
	response, ok := s.remotePolicy(ctx, remote, q)
	d := response.Routes[item.op.ID]
	if !ok || !d.Exposed || !d.Allowed || d.Name != item.routeName || d.ContractHash != remote.contracts[item.op.ID] {
		return false
	}
	for id := range remote.tools {
		other := response.Routes[id]
		if id != item.op.ID && other.Exposed && other.Name == d.Name {
			return false
		}
	}
	return true
}

var errGatewayRouteUnavailable = errors.New("gateway route unavailable")

func (s *server) remoteUnavailable(ctx context.Context, tool, reason string) error {
	s.observe(Event{Stage: "dispatch", RequestID: requestIdentity(ctx).requestID,
		Method: "tools/call", Tool: tool, Outcome: reason})
	return errGatewayRouteUnavailable
}

type gatewayKey struct{}

// CallGatewayRoute invokes a pinned service route from an AddTool handler.
// Each hop applies live policy, gateway authorization, validation and
// destination-specific delegation under timeout and the parent's deadline.
func CallGatewayRoute(ctx context.Context, service, routeID string, args json.RawMessage, timeout time.Duration) (*sdk.CallToolResult, error) {
	s, ok := ctx.Value(gatewayKey{}).(*server)
	if !ok || timeout <= 0 {
		return nil, fmt.Errorf("netman/mcp: a gateway tool context and positive hop timeout are required")
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	if int64(len(args)) > s.cfg.Limits.MaxRequestBodyBytes {
		return nil, fmt.Errorf("netman/mcp: gateway hop arguments exceed the limit")
	}
	unavailableHop := func(tool, reason string) (*sdk.CallToolResult, error) {
		if err := parent.Err(); err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			reason = "dispatch_deadline"
		}
		return nil, s.remoteUnavailable(ctx, tool, reason)
	}
	if ctx.Err() != nil {
		return unavailableHop("unknown", "dispatch_deadline")
	}
	for _, remote := range s.remotes {
		if remote.name != service {
			continue
		}
		for name, item := range s.serviceTools(ctx, remote, "resolve", nil, "") {
			if item.op.ID != routeID {
				continue
			}
			op := item.op
			op.Action, op.Arguments = "call", args
			if !s.allowed(ctx, op, item.authorize) {
				return unavailableHop(name, "authorization_denied")
			}
			if !s.confirmGatewayCall(ctx, item, args) {
				return unavailableHop(name, "policy_unconfirmed")
			}
			if ctx.Err() != nil {
				return unavailableHop(name, "dispatch_deadline")
			}
			result, err := item.run(ctx, &sdk.CallToolRequest{Params: &sdk.CallToolParamsRaw{Name: name, Arguments: args}})
			if parent.Err() != nil {
				return nil, parent.Err()
			}
			return result, err
		}
		break
	}
	return unavailableHop("unknown", "route_unresolved")
}
