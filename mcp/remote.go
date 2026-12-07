package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gucodero/netman/internal/dispatch"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Destination identifies the receiver of a delegated Authorization value.
// Kind is "api" or "policy". URL is the configured base URL or policy mount.
type Destination struct {
	Kind string
	URL  string
}

// RemoteConfig connects pinned HTTP routes to a live service. Credential hooks
// must verify or obtain credentials for the same principal at the destination.
type RemoteConfig struct {
	// APIBaseURL and PolicyURL must share an origin and use HTTPS outside loopback.
	APIBaseURL string
	PolicyURL  string
	Client     *http.Client
	// AcceptAudience verifies that incoming is valid for this destination and
	// principal. The MCP OAuth bearer is never eligible for API passthrough.
	AcceptAudience func(ctx context.Context, p Principal, destination Destination, incoming string) bool
	// Delegate returns a destination Authorization value for the actor and
	// tenant, or an error if they cannot be delegated. It may use token exchange.
	Delegate func(ctx context.Context, p Principal, destination Destination, incoming string) (string, error)
	// PolicyTimeout defaults to two seconds and reserves time for API dispatch
	// within the MCP operation deadline.
	PolicyTimeout time.Duration
}

type remoteService struct {
	cfg      RemoteConfig
	api      url.URL
	client   http.Client
	mu       sync.Mutex
	failures map[[32]byte]time.Time
}

func (c *RemoteConfig) build() (*remoteService, error) {
	if c == nil {
		return nil, nil
	}
	api, err := serviceURL(c.APIBaseURL)
	if err != nil {
		return nil, fmt.Errorf("netman/mcp: remote API base URL: %w", err)
	}
	policy, err := serviceURL(c.PolicyURL)
	if err != nil {
		return nil, fmt.Errorf("netman/mcp: remote policy URL: %w", err)
	}
	if policy.Path == "" || policy.Path == "/" {
		return nil, errors.New("netman/mcp: invalid remote policy URL")
	}
	if api.Scheme != policy.Scheme || serviceHost(api) != serviceHost(policy) ||
		servicePort(api) != servicePort(policy) {
		return nil, errors.New("netman/mcp: remote API and policy URLs must share an origin")
	}
	if c.AcceptAudience == nil && c.Delegate == nil {
		return nil, errors.New("netman/mcp: remote credentials require an audience verifier or a delegate")
	}
	if c.PolicyTimeout < 0 {
		return nil, errors.New("netman/mcp: invalid remote policy timeout")
	}
	remote := &remoteService{cfg: *c, api: *api, failures: make(map[[32]byte]time.Time)}
	if c.Client != nil {
		remote.client = *c.Client
	}
	remote.client.Jar = nil
	remote.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if remote.cfg.PolicyTimeout == 0 {
		remote.cfg.PolicyTimeout = 2 * time.Second
	}
	return remote, nil
}

func serviceURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		u.RawPath != "" || (u.Path != "" && path.Clean(u.Path) != strings.TrimSuffix(u.Path, "/") && u.Path != "/") {
		return nil, errors.New("invalid service URL")
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return nil, errors.New("invalid service port")
		}
	}
	if u.Scheme == "http" {
		host := serviceHost(u)
		ip, _ := netip.ParseAddr(host)
		if host != "localhost" && (!ip.IsLoopback() || ip.Zone() != "") {
			return nil, errors.New("remote service URL must use HTTPS outside loopback")
		}
	}
	return u, nil
}

func serviceHost(u *url.URL) string {
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.String()
	}
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, host)
}

func servicePort(u *url.URL) uint64 {
	if port := u.Port(); port != "" {
		n, _ := strconv.ParseUint(port, 10, 16)
		return n
	}
	if u.Scheme == "https" {
		return 443
	}
	return 80
}

func (r *remoteService) credential(ctx context.Context, dest Destination, oauth bool) (string, bool) {
	id := requestIdentity(ctx)
	cfg := r.cfg
	blockPassthrough := oauth && dest.Kind == "api"
	if !blockPassthrough && id.incoming != "" && cfg.AcceptAudience != nil &&
		cfg.AcceptAudience(ctx, id.principal, dest, id.incoming) {
		return id.incoming, ctx.Err() == nil
	}
	if cfg.Delegate == nil {
		return "", false
	}
	value, err := cfg.Delegate(ctx, id.principal, dest, id.incoming)
	if err != nil || value == "" || ctx.Err() != nil {
		return "", false
	}
	if sameCredential(value, id.incoming) || blockPassthrough && containsBearer(value, id.incoming) {
		// The adapter must not turn failed audience verification into passthrough.
		return "", false
	}
	return value, true
}

func sameCredential(a, b string) bool {
	left, right := strings.Fields(a), strings.Fields(b)
	return len(left) == 2 && len(right) == 2 && strings.EqualFold(left[0], right[0]) && left[1] == right[1] ||
		strings.TrimSpace(a) == strings.TrimSpace(b)
}

func containsBearer(value, incoming string) bool {
	bearer := strings.Fields(incoming)
	return len(bearer) == 2 && slices.Contains(strings.Fields(value), bearer[1])
}

func (s *server) queryPolicy(ctx context.Context, remote *remoteService, q policyQuery) (policyResponse, bool) {
	timeout := remote.cfg.PolicyTimeout
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline)/2)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var response policyResponse
	start := time.Now()
	event := Event{Stage: "policy", RequestID: requestIdentity(ctx).requestID, Method: "netman/policy", Outcome: "unavailable"}
	defer func() {
		event.Duration = time.Since(start)
		s.observe(event)
	}()
	dest := Destination{Kind: "policy", URL: remote.cfg.PolicyURL}
	credential, ok := remote.credential(ctx, dest, s.oauth != nil)
	if !ok {
		return response, false
	}
	key := sha256.Sum256([]byte(credential))
	remote.mu.Lock()
	coolingDown := time.Now().Before(remote.failures[key])
	remote.mu.Unlock()
	if coolingDown {
		return response, false
	}
	body, err := json.Marshal(q)
	if err != nil || int64(len(body)) > s.cfg.Limits.MaxRequestBodyBytes {
		return response, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, dest.URL, bytes.NewReader(body))
	if err != nil {
		return response, false
	}
	req.Header.Set("Authorization", credential)
	req.Header.Set("Content-Type", policyMediaType)
	req.Header.Set("Cache-Control", "no-store")
	res, err := remote.client.Do(req)
	if res != nil {
		event.Status = res.StatusCode
	}
	if err != nil || res.StatusCode == http.StatusServiceUnavailable {
		if res != nil {
			res.Body.Close()
		}
		if ctx.Err() == nil || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			remote.mu.Lock()
			if len(remote.failures) >= 256 {
				clear(remote.failures)
			}
			remote.failures[key] = time.Now().Add(250 * time.Millisecond)
			remote.mu.Unlock()
		}
		return response, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != policyMediaType {
		return response, false
	}
	limit := int64(s.cfg.Limits.MaxOutputBytes)
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	ok = err == nil && int64(len(data)) <= limit && decodePolicy(data, &response) == nil &&
		response.Version == policyVersion && response.Principal == requestIdentity(ctx).principal && ctx.Err() == nil
	if ok {
		event.Outcome = "ok"
	}
	return response, ok
}

func (s *server) remoteTools(ctx context.Context, action string, args json.RawMessage, name string) map[string]registeredTool {
	catalog := make(map[string]registeredTool)
	ids := make([]string, 0, len(s.routesByID))
	for id := range s.routesByID {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var decisions policyResponse
	var ok bool
	if len(ids) > 0 && (action == "list" || toolName.MatchString(name)) {
		decisions, ok = s.queryPolicy(ctx, s.remote, policyQuery{Version: policyVersion, RouteIDs: ids, Action: action, Name: name, Arguments: args})
	}
	counts := make(map[string]int)
	if ok {
		for _, id := range ids {
			d := decisions.Routes[id]
			if d.Exposed && toolName.MatchString(d.Name) {
				counts[d.Name]++
			}
		}
		for _, id := range ids {
			d := decisions.Routes[id]
			if !d.Exposed || !d.Allowed || counts[d.Name] != 1 || (action == "call" && d.Name != name) {
				continue
			}
			route := s.routesByID[id]
			if d.ContractHash != contractHash(route) {
				continue
			}
			item := s.tools[route.Name]
			info := *item.info
			annotations := sdk.ToolAnnotations(d.Annotations)
			info.Name, info.Description, info.Annotations = d.Name, d.Description, &annotations
			item.info, item.op.Name = &info, d.Name
			catalog[d.Name] = item
		}
	}
	// Local extensions share the public namespace with effective route names.
	for name, item := range s.tools {
		if item.op.Kind == "tool" && counts[name] == 0 {
			catalog[name] = item
		} else if item.op.Kind == "tool" {
			delete(catalog, name)
		}
	}
	return catalog
}

func (s *server) dispatchRemote(ctx context.Context, op Operation, route Route, req *http.Request, out *jsonschema.Schema) (result *sdk.CallToolResult) {
	// Keep the complete escaped target, including escaped slash parameters.
	base := s.remote.api
	escaped := strings.TrimSuffix(base.EscapedPath(), "/") + req.URL.EscapedPath()
	for _, segment := range strings.Split(strings.TrimPrefix(escaped, "/"), "/") {
		value, _ := url.PathUnescape(segment)
		if value == "." || value == ".." {
			return toolError("invalid_arguments", "The arguments do not match the route bindings.")
		}
	}
	base.Path, _ = url.PathUnescape(escaped)
	base.RawPath, base.RawQuery = escaped, req.URL.RawQuery
	req.URL, req.RequestURI = &base, ""
	if req.ContentLength > s.cfg.Limits.MaxRequestBodyBytes {
		return toolError("invalid_arguments", "The request body exceeds the limit.")
	}
	credential, ok := s.remote.credential(ctx, Destination{Kind: "api", URL: s.remote.cfg.APIBaseURL}, s.oauth != nil)
	if !ok {
		return toolError("access_denied", "The API credential is unavailable.")
	}
	req.Header.Set("Authorization", credential)
	req.Header.Set(dispatch.RouteHeader, route.RouteID)
	start := time.Now()
	event := Event{Stage: "dispatch", RequestID: requestIdentity(ctx).requestID, Method: "tools/call", Tool: op.Name}
	defer func() {
		event.Outcome = "tool_error"
		if result != nil && !result.IsError {
			event.Outcome = "ok"
		}
		event.Duration = time.Since(start)
		s.observe(event)
	}()
	res, err := s.remote.client.Do(req)
	if err != nil {
		return internalError(ctx)
	}
	defer res.Body.Close()
	event.Status = res.StatusCode
	w := &capture{sent: res.Header, status: res.StatusCode, limit: s.cfg.Limits.MaxOutputBytes, wroteHeader: true}
	n, err := io.Copy(&w.body, io.LimitReader(res.Body, int64(w.limit)+1))
	if err != nil {
		return internalError(ctx)
	}
	w.overflow = n > int64(w.limit)
	return s.routeResult(ctx, op, route, w, out)
}
