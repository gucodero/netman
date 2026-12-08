package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/internal/dispatch"
	netmanmcp "github.com/gucodero/netman/mcp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGatewayOpenAPI(t *testing.T) {
	t.Run("in-process HTTP", func(t *testing.T) { testGatewayOpenAPI(t, false) })
	t.Run("loopback", func(t *testing.T) { testGatewayOpenAPI(t, true) })
}

func testGatewayOpenAPI(t *testing.T, loopback bool) {
	const input = `{"type":"object","properties":{"path":{"type":"object","properties":{"id":{"type":"string"}}},"query":{"type":"object","properties":{"counts":{"type":"array","items":{"type":"integer"}}}},"headers":{"type":"object","properties":{"X-Flag":{"type":"boolean"}}},"body":{"type":"object","properties":{"n":{"type":"integer"}}}},"required":["path","query","headers","body"]}`
	const output = `{"type":"object","properties":{"data":{"type":"number"}},"required":["data"]}`
	const args = `{"path":{"id":"a/b ?"},"query":{"counts":[0,2]},"headers":{"X-Flag":false},"body":{"n":0}}`
	r := route("find", "/items/{id}", 200, input, output)
	r.RouteID = "item.lookup"
	r.Bindings = netmanmcp.Bindings{
		Path: map[string]string{"id": "id"}, Query: map[string]string{"counts": "counts"},
		Headers: map[string]string{"X-Flag": "X-Flag"}, Body: "json",
	}

	type upstreamError struct {
		media, body, message string
	}
	const outputLimit = 2048
	failures := []upstreamError{
		{"application/json", `{"message":"private upstream body"}`, "Not Found"},
		{"application/problem+json; charset=utf-8", `{"status":404,"type":"https://external.test/missing","detail":"Missing item","title":"Ignored title","errors":[{"name":"private"}]}`, "Missing item"},
		{"application/problem+json", `{"title":"Missing shipment"}`, "Missing shipment"},
		{"application/problem+json", `{"detail":"First\r\n\t\u001b part\u0085\u007f"}`, "First part"},
		{"application/problem+json", `{"detail":"\u0000","title":"Missing\n shipment"}`, "Missing shipment"},
		{"application/problem+json", `{"detail":"` + strings.Repeat("€", 171) + `"}`, strings.Repeat("€", 170)},
		// JSON escaping the text result can exceed the limit even when
		// both the HTTP body and the unescaped message fit.
		{"application/problem+json", `{"detail":"` + strings.Repeat("<", 380) + `"}`, "Not Found"},
		{"application/problem+json", `{"status":403,"detail":"private mismatched problem"}`, "Not Found"},
		{"application/problem+json", `{"status":404,"detail":"private malformed problem"`, "Not Found"},
		{"application/problem+json", `{"status":404,"detail":"private first detail","detail":"private second detail"}`, "Not Found"},
	}
	var failure, calls atomic.Int32
	var failPolicy, denyCall, rename atomic.Bool
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" {
			t.Error("OpenAPI service received a remote policy request")
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		if got := r.Header.Get(dispatch.RouteHeader); got != "" {
			t.Errorf("OpenAPI service received route header %q", got)
		}
		if r.URL.EscapedPath() != "/base/items/a%2Fb%20%3F" || r.URL.RawQuery != "counts=0&counts=2" ||
			r.Header.Get("X-Flag") != "false" || r.Header.Get("Authorization") != "Bearer external-alice-north" ||
			r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Accept") != "application/json" {
			t.Errorf("unexpected request: %s %v", r.URL, r.Header)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != `{"n":0}` {
			t.Errorf("body: %q, %v", data, err)
		}
		if n := failure.Load(); n != 0 {
			reply := failures[n-1]
			w.Header().Set("Content-Type", reply.media)
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, reply.body)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "0")
	})
	url := "https://external.test"
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Result(), nil
	})}
	if loopback {
		server := gatewayListener(t, handler)
		url, client = server.URL, server.Client()
	}
	external := netmanmcp.GatewayService{
		Name: "external", Prefix: "ext", OpenAPI: true, Routes: []netmanmcp.Route{r},
		Remote: netmanmcp.RemoteConfig{
			APIBaseURL: url + "/base", Client: client,
			Delegate: func(_ context.Context, p netmanmcp.Principal, d netmanmcp.Destination, _ string) (string, error) {
				if d.Kind != "api" || d.Service != "external" || d.URL != url+"/base" {
					t.Errorf("unexpected delegation: %+v", d)
				}
				return "Bearer external-" + p.Actor + "-" + p.Tenant, nil
			},
		},
	}

	cfg := netmanmcp.NewGateway("/mcp")
	cfg.Limits.MaxOutputBytes = outputLimit
	cfg.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
		actor, tenant, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), "-")
		return netmanmcp.Principal{Actor: actor, Tenant: tenant}, "", nil
	}
	cfg.Authorize = func(context.Context, netmanmcp.Principal, netmanmcp.Operation) bool { return true }
	missing := netmanmcp.NewGateway("/mcp")
	missing.Authenticate, missing.Authorize = cfg.Authenticate, cfg.Authorize
	must(t, missing.AddService(external))
	if _, err := missing.Compose(nil); err == nil || !strings.Contains(err.Error(), "OpenAPI requires a policy hook") {
		t.Fatalf("missing hook: %v", err)
	}
	external.Policy = func(_ context.Context, p netmanmcp.Principal, op netmanmcp.Operation) (netmanmcp.Decision, error) {
		if op.Service != "external" || op.ID != r.RouteID || (op.Action == "call" && string(op.Arguments) != args) {
			t.Errorf("unexpected policy operation: %+v", op)
		}
		if op.Action == "call" {
			copy(op.Arguments, strings.Replace(args, `"n":0`, `"n":9`, 1))
		}
		if failPolicy.Load() {
			return netmanmcp.Decision{}, errors.New("policy unavailable")
		}
		d := netmanmcp.Decision{Exposed: true, Allowed: p.Actor == "alice" && p.Tenant == "north" &&
			(op.Action != "call" || !denyCall.Load())}
		if rename.Load() {
			name, description := "current", "live description"
			d.Name, d.Description = &name, &description
			d.Annotations = &netmanmcp.Annotations{ReadOnlyHint: true}
		}
		return d, nil
	}
	must(t, cfg.AddService(external))

	native := route("count", "/native", 204, emptySchema, ackSchema)
	nativeCfg := config(native)
	nativeCfg.Authenticate = cfg.Authenticate
	nativeCfg.Authorize = cfg.Authorize
	mux := http.NewServeMux()
	mux.HandleFunc("POST /native", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	api, err := nativeCfg.Compose(netman.Handler(netman.Config{}, mux))
	must(t, err)
	must(t, cfg.AddService(netmanmcp.GatewayService{
		Name: "native", Prefix: "native", Routes: []netmanmcp.Route{native},
		Remote: netmanmcp.RemoteConfig{
			APIBaseURL: "https://native.test", PolicyURL: "https://native.test/mcp",
			AcceptAudience: func(context.Context, netmanmcp.Principal, netmanmcp.Destination, string) bool { return true },
			Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				api.ServeHTTP(w, r)
				return w.Result(), nil
			})},
		},
	}))
	must(t, cfg.AddTool(netmanmcp.Tool{
		Name: "combined", InputSchema: json.RawMessage(input), OutputSchema: json.RawMessage(output),
		Authorize: cfg.Authorize,
		Handler: func(ctx context.Context, _ netmanmcp.Principal, args json.RawMessage) (any, error) {
			result, err := netmanmcp.CallGatewayRoute(ctx, "native", native.RouteID, json.RawMessage(`{}`), time.Second)
			if err != nil {
				return nil, err
			}
			if result.IsError {
				return nil, errors.New("native hop failed")
			}
			result, err = netmanmcp.CallGatewayRoute(ctx, "external", r.RouteID, args, time.Second)
			if err != nil {
				return nil, err
			}
			return result.StructuredContent, nil
		},
	}))
	gateway, err := cfg.Compose(nil)
	must(t, err)
	alice := connectHTTP(t, gateway, "alice-north")
	bob := connectHTTP(t, gateway, "bob-north")
	south := connectHTTP(t, gateway, "alice-south")
	wantList := func(cs *sdk.ClientSession, want ...string) {
		t.Helper()
		var names []string
		for tool, err := range cs.Tools(t.Context(), nil) {
			must(t, err)
			names = append(names, tool.Name)
			if tool.Name == "ext.current" && (tool.Description != "live description" || !tool.Annotations.ReadOnlyHint) {
				t.Errorf("metadata: %+v", tool)
			}
		}
		if !slices.Equal(names, want) {
			t.Fatalf("tools = %v, want %v", names, want)
		}
	}
	wantList(alice, "combined", "ext.find", "native.count")
	for _, cs := range []*sdk.ClientSession{bob, south} {
		wantList(cs, "combined", "native.count")
		denied(t, cs, "ext.find", args)
		toolFailure(t, call(t, cs, "combined", args), "route_unavailable")
	}
	for _, name := range []string{"ext.find", "combined"} {
		res := call(t, alice, name, args)
		raw, err := json.Marshal(res.StructuredContent)
		must(t, err)
		if res.IsError || string(raw) != `{"data":0}` {
			t.Fatalf("%s: %s, error=%t", name, raw, res.IsError)
		}
	}
	for i, reply := range failures {
		failure.Store(int32(i + 1))
		res := call(t, alice, "ext.find", args)
		toolFailure(t, res, "http_404")
		raw, err := json.Marshal(res)
		must(t, err)
		if len(raw) > outputLimit {
			t.Errorf("404 case %d: result is %d bytes, limit is %d", i, len(raw), outputLimit)
		}
		want, err := json.Marshal(netmanmcp.Failure{Code: "http_404", Message: reply.message})
		must(t, err)
		if text := res.Content[0].(*sdk.TextContent).Text; text != string(want) || res.StructuredContent != nil {
			t.Errorf("404 case %d: got %s (structured %v), want %s", i, text, res.StructuredContent, want)
		}
	}
	failure.Store(0)
	denyCall.Store(true)
	wantList(alice, "combined", "ext.find", "native.count")
	denied(t, alice, "ext.find", args)
	denyCall.Store(false)
	failPolicy.Store(true)
	wantList(alice, "combined", "native.count")
	denied(t, alice, "ext.find", args)
	toolFailure(t, call(t, alice, "combined", args), "route_unavailable")
	failPolicy.Store(false)
	rename.Store(true)
	wantList(alice, "combined", "ext.current", "native.count")
	denied(t, alice, "ext.find", args)
	if got := calls.Load(); got != int32(2+len(failures)) {
		t.Fatalf("external dispatch count %d, want %d", got, 2+len(failures))
	}
}
