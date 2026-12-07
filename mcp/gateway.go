package mcp

import (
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

// GatewayService pairs pinned routes with one service's live policy and API.
type GatewayService struct {
	Name, Prefix string
	Remote       RemoteConfig
	Routes       []Route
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
	return s.queryPolicy(ctx, remote, q)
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
	for name, count := range names {
		if count > 1 || (!s.gateway && s.tools[name].info != nil) {
			delete(catalog, name)
		}
	}
	return catalog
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
	response, ok := s.remotePolicy(ctx, remote, remote.policyQuery("call", item.routeName, args))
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
