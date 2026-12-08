package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	// Service is the configured gateway service name, or empty in form B.
	Service string
}

// RemoteConfig connects pinned HTTP routes to a live service. Credential hooks
// must verify or obtain credentials for the same principal at the destination.
type RemoteConfig struct {
	// APIBaseURL uses HTTPS outside loopback. PolicyURL shares its origin for
	// netman services and is unused for OpenAPI services.
	APIBaseURL string
	PolicyURL  string
	// Client defaults to the standard HTTP client. Custom transports should
	// emit httptrace connection events to identify failures before dispatch.
	Client *http.Client
	// AcceptAudience verifies that incoming is valid for this destination and
	// principal. An MCP OAuth bearer cannot pass through to an API or from
	// a gateway to a policy endpoint.
	AcceptAudience func(ctx context.Context, p Principal, destination Destination, incoming string) bool
	// Delegate returns a destination Authorization value for the actor and
	// tenant, or an error if they cannot be delegated. It may use token exchange.
	Delegate func(ctx context.Context, p Principal, destination Destination, incoming string) (string, error)
	// PolicyTimeout defaults to two seconds and reserves time for API dispatch
	// within the MCP operation deadline.
	PolicyTimeout time.Duration
}

type remoteService struct {
	name, prefix string
	tools        map[string]registeredTool
	contracts    map[string]string
	cfg          RemoteConfig
	policy       GatewayPolicy
	api          url.URL
	client       http.Client
	mu           sync.Mutex
	failures     map[[32]byte]time.Time
}

func (c *RemoteConfig) build(hook GatewayPolicy) (*remoteService, error) {
	if c == nil {
		return nil, nil
	}
	api, err := serviceURL(c.APIBaseURL)
	if err != nil {
		return nil, fmt.Errorf("netman/mcp: remote API base URL: %w", err)
	}
	if hook == nil {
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
	}
	if c.AcceptAudience == nil && c.Delegate == nil {
		return nil, errors.New("netman/mcp: remote credentials require an audience verifier or a delegate")
	}
	if c.PolicyTimeout < 0 {
		return nil, errors.New("netman/mcp: invalid remote policy timeout")
	}
	remote := &remoteService{cfg: *c, api: *api, policy: hook, failures: make(map[[32]byte]time.Time)}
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
	blockPassthrough := oauth && (dest.Kind == "api" || r.name != "")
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
	if sameCredential(value, id.incoming) || (blockPassthrough || r.name != "") && containsCredentialToken(value, id.incoming) {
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

func containsCredentialToken(value, incoming string) bool {
	fields := strings.Fields(incoming)
	return len(fields) == 2 && slices.Contains(strings.Fields(value), fields[1])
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
	dest := Destination{Kind: "policy", URL: remote.cfg.PolicyURL, Service: remote.name}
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

func (s *server) dispatchRemote(ctx context.Context, remote *remoteService, op Operation, route Route, req *http.Request, out *jsonschema.Schema) (result *sdk.CallToolResult, err error) {
	// Keep the complete escaped target, including escaped slash parameters.
	base := remote.api
	escaped := strings.TrimSuffix(base.EscapedPath(), "/") + req.URL.EscapedPath()
	for _, segment := range strings.Split(strings.TrimPrefix(escaped, "/"), "/") {
		value, _ := url.PathUnescape(segment)
		if value == "." || value == ".." {
			return toolError("invalid_arguments", "The arguments do not match the route bindings."), nil
		}
	}
	base.Path, _ = url.PathUnescape(escaped)
	base.RawPath, base.RawQuery = escaped, req.URL.RawQuery
	req.URL, req.RequestURI = &base, ""
	if req.ContentLength > s.cfg.Limits.MaxRequestBodyBytes {
		return toolError("invalid_arguments", "The request body exceeds the limit."), nil
	}
	if ctx.Err() != nil {
		return nil, s.remoteUnavailable(ctx, op.Name, "dispatch_deadline")
	}
	credential, ok := remote.credential(ctx, Destination{Kind: "api", URL: remote.cfg.APIBaseURL, Service: remote.name}, s.oauth != nil)
	if ctx.Err() != nil {
		return nil, s.remoteUnavailable(ctx, op.Name, "dispatch_deadline")
	}
	if !ok {
		return nil, s.remoteUnavailable(ctx, op.Name, "credential_unavailable")
	}
	req.Header.Set("Authorization", credential)
	if remote.policy == nil {
		req.Header.Set(dispatch.RouteHeader, route.RouteID)
	} else {
		req.Header.Set("Accept", "application/json")
	}
	start := time.Now()
	event := Event{Stage: "dispatch", RequestID: requestIdentity(ctx).requestID, Method: "tools/call", Tool: op.Name}
	defer func() {
		if event.Outcome == "" {
			event.Outcome = "tool_error"
			if result != nil && !result.IsError {
				event.Outcome = "ok"
			}
		}
		event.Duration = time.Since(start)
		s.observe(event)
	}()
	// Once a connection has been handed to the transport, a failed write
	// may have reached the API. Keep that failure on the post-dispatch path.
	var connecting, mayHaveSent atomic.Bool
	markSent := func() { mayHaveSent.Store(true) }
	trace := &httptrace.ClientTrace{
		GetConn:              func(string) { connecting.Store(true) },
		GotConn:              func(httptrace.GotConnInfo) { markSent() },
		WroteHeaders:         markSent,
		WroteRequest:         func(httptrace.WroteRequestInfo) { markSent() },
		GotFirstResponseByte: markSent,
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	res, err := remote.client.Do(req)
	if err != nil {
		var dialErr *net.OpError
		if res == nil && !mayHaveSent.Load() &&
			(connecting.Load() || errors.As(err, &dialErr) && dialErr.Op == "dial") {
			event.Outcome = "connection_unavailable"
			if ctx.Err() != nil {
				event.Outcome = "dispatch_deadline"
			}
			return nil, errGatewayRouteUnavailable
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return internalError(ctx), nil
	}
	defer res.Body.Close()
	event.Status = res.StatusCode
	w := &capture{sent: res.Header, status: res.StatusCode, limit: s.cfg.Limits.MaxOutputBytes, wroteHeader: true}
	n, err := io.Copy(&w.body, io.LimitReader(res.Body, int64(w.limit)+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return internalError(ctx), nil
	}
	w.overflow = n > int64(w.limit)
	if remote.policy != nil {
		switch {
		case w.status >= 400 && w.status < 500:
			limit := w.limit
			if wireLimit, ok := ctx.Value(outputLimitKey{}).(int); ok {
				limit = min(limit, wireLimit)
			}
			return openAPIClientError(w, limit), nil
		case route.Method == http.MethodHead && w.status == route.Status:
			return s.acknowledge(w, out), nil
		}
	}
	return s.routeResult(ctx, op, route, w, out), nil
}
