package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gucodero/netman"
	netmanmcp "github.com/gucodero/netman/mcp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func connectHTTP(t *testing.T, h http.Handler, credential string) *sdk.ClientSession {
	t.Helper()
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.Header.Set("Authorization", "Bearer "+credential)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Result(), nil
	})}
	return connectClient(t, &sdk.StreamableClientTransport{
		Endpoint: "http://example.test/mcp", HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1,
	})
}

type guardFunc func(context.Context, *http.Request) error

func (g guardFunc) Allow(ctx context.Context, r *http.Request) error { return g(ctx, r) }

func TestHTTPDispatch(t *testing.T) {
	t.Run("embedded", func(t *testing.T) { testHTTPDispatch(t, false) })
	t.Run("in process", func(t *testing.T) { testHTTPDispatch(t, true) })
}

func testHTTPDispatch(t *testing.T, inProcess bool) {
	r := route("write", "/{target}", 204, `{"type":"object","properties":{"path":{"type":"object","properties":{"target":{"type":"string"}},"required":["target"]},"body":{"type":"object"}},"required":["path","body"]}`, ackSchema)
	r.Bindings.Body = "json"
	r.Bindings.Path = map[string]string{"target": "target"}
	cfg := config(r)
	cfg.Instructions = "Use the write tool for API changes."
	var authentications, globals, routeMiddleware, guards, writes atomic.Int32
	var omitCredential atomic.Bool
	cfg.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
		authentications.Add(1)
		cookie, err := r.Cookie("session")
		if err != nil || cookie.Value != "alice-session" {
			return netmanmcp.Principal{}, "", errors.New("invalid session")
		}
		p := netmanmcp.Principal{Actor: "alice", Tenant: "north"}
		if omitCredential.Load() {
			return p, "", nil
		}
		return p, "Bearer verified-alice", nil
	}
	var eventsMu sync.Mutex
	var events []netmanmcp.Event
	cfg.Telemetry = func(event netmanmcp.Event) {
		eventsMu.Lock()
		defer eventsMu.Unlock()
		events = append(events, event)
	}
	var requestID atomic.Value
	mux := http.NewServeMux()
	var guard netman.Guard = guardFunc(func(ctx context.Context, r *http.Request) error {
		guards.Add(1)
		p, ok := netmanmcp.PrincipalFromContext(ctx)
		if !ok || p.Actor != "alice" || p.Tenant != "north" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected forwarded identity or cookie")
		}
		if omitCredential.Load() {
			if r.Header.Get("Authorization") != "" {
				t.Error("unverified bearer reached the guard")
			}
			return netman.Forbidden("guard denied")
		}
		if r.Header.Get("Authorization") != "Bearer verified-alice" {
			t.Error("the guard did not receive the credential returned by authentication")
			return netman.Forbidden("guard denied")
		}
		return nil
	})
	controller := func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := netman.DecodeJSON(r, &body); err != nil {
			netman.WriteError(w, r, err)
			return
		}
		if id := netman.RequestID(r.Context()); id == "" || id != r.Header.Get("X-Request-ID") {
			t.Error("missing synthetic request correlation")
		} else {
			requestID.Store(id)
		}
		writes.Add(1)
		w.WriteHeader(204)
	}
	wrapRoute := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			routeMiddleware.Add(1)
			next.ServeHTTP(w, r)
		})
	}
	mux.Handle("POST /{target}", wrapRoute(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := guard.Allow(r.Context(), r); err != nil {
			netman.WriteError(w, r, err)
			return
		}
		controller(w, r)
	})))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := netmanmcp.PrincipalFromContext(r.Context()); ok {
			t.Error("ordinary HTTP entered the MCP policy")
		}
		w.WriteHeader(204)
	})
	// This would be reached if the outer mount were applied inside the API.
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		t.Error("MCP request entered the inner mux")
	})
	count := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			globals.Add(1)
			next.ServeHTTP(w, r)
		})
	}
	api := netman.Handler(netman.Config{Middlewares: []netman.Middleware{count}, MaxBodyBytes: 32}, mux)
	compose := cfg.Compose
	if inProcess {
		compose = cfg.ComposeInProcess
	}
	h, err := compose(api)
	must(t, err)

	var newest atomic.Bool
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.Header.Set("Authorization", "Bearer bob")
		r.Header.Set("Cookie", "session=alice-session")
		if r.Header.Get("MCP-Protocol-Version") == "2026-07-28" {
			newest.Store(true)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		resp := w.Result()
		if resp.Header.Get("Cache-Control") != "private, no-store" || resp.Header.Get("Mcp-Session-Id") != "" {
			t.Errorf("transport response headers = %v", resp.Header)
		}
		return resp, nil
	})}
	cs := connectClient(t, &sdk.StreamableClientTransport{
		Endpoint: "http://example.test/mcp", HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1,
	})
	if init := cs.InitializeResult(); init == nil || init.Instructions != cfg.Instructions {
		t.Fatalf("initialize = %+v", init)
	}
	if globals.Load() != 0 || guards.Load() != 0 {
		t.Fatal("initialize entered API middleware")
	}
	if res := call(t, cs, "write", `{"path":{"target":"write"},"body":{}}`); res.IsError {
		t.Fatalf("write = %+v %s", res, res.Content[0].(*sdk.TextContent).Text)
	}
	omitCredential.Store(true)
	toolFailure(t, call(t, cs, "write", `{"path":{"target":"write"},"body":{}}`), "http_403")
	omitCredential.Store(false)
	toolFailure(t, call(t, cs, "write", `{"path":{"target":"write"},"body":{"value":"`+strings.Repeat("x", 40)+`"}}`), "http_413")
	denied(t, cs, "private-tool-name", "{}")
	before := authentications.Load()
	denied(t, cs, "write", `{"path":{"target":"mcp"},"body":{}}`)
	if !newest.Load() || authentications.Load() != before+1 {
		t.Fatalf("protocol=%v authentication calls before=%d after=%d", newest.Load(), before, authentications.Load())
	}
	if globals.Load() != 3 || routeMiddleware.Load() != 3 || guards.Load() != 3 || writes.Load() != 1 {
		t.Fatalf("globals=%d route middleware=%d guards=%d writes=%d",
			globals.Load(), routeMiddleware.Load(), guards.Load(), writes.Load())
	}
	health := httptest.NewRecorder()
	authCount := authentications.Load()
	h.ServeHTTP(health, httptest.NewRequest("GET", "/health", nil))
	wantStatus, wantGlobals := 204, int32(4)
	if inProcess {
		wantStatus, wantGlobals = 404, 3
	}
	if health.Code != wantStatus || globals.Load() != wantGlobals || authentications.Load() != authCount {
		t.Fatalf("external HTTP: status %d, middleware calls %d", health.Code, globals.Load())
	}

	eventsMu.Lock()
	defer eventsMu.Unlock()
	correlated := map[string]bool{}
	for _, event := range events {
		if event.RequestID == requestID.Load() {
			correlated[event.Stage] = true
		}
	}
	data, err := json.Marshal(events)
	must(t, err)
	for _, private := range []string{"alice", "bob", "north", "private-tool-name", "alice-session", "verified-alice"} {
		if strings.Contains(string(data), private) {
			t.Errorf("telemetry exposed %q", private)
		}
	}
	if len(correlated) != 3 {
		t.Fatalf("correlated stages = %v, events = %s", correlated, data)
	}
}

func TestHTTPDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name string
		own  bool
	}{{"request context", false}, {"own MCP request context", true}} {
		t.Run(tc.name, func(t *testing.T) {
			testHTTPDisconnect(t, tc.own, func(h http.Handler) (string, http.RoundTripper) {
				return "http://example.test", roundTripFunc(func(r *http.Request) (*http.Response, error) {
					w := httptest.NewRecorder()
					h.ServeHTTP(w, r)
					if err := r.Context().Err(); err != nil {
						return nil, err
					}
					return w.Result(), nil
				})
			})
		})
	}
	t.Run("loopback", func(t *testing.T) {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			t.Skipf("loopback listener denied: %v", err)
		}
		must(t, err)
		t.Cleanup(func() { ln.Close() })
		testHTTPDisconnect(t, false, func(h http.Handler) (string, http.RoundTripper) {
			server := &httptest.Server{Listener: ln, Config: &http.Server{Handler: h}}
			server.Start()
			t.Cleanup(server.Close)
			return server.URL, server.Client().Transport
		})
	})
}

func testHTTPDisconnect(t *testing.T, own bool, serve func(http.Handler) (string, http.RoundTripper)) {
	t.Helper()
	cfg := config(route("wait", "/wait", 204, emptySchema, ackSchema))
	cfg.Limits.Timeout = 10 * time.Second
	started := make(chan struct{})
	finished := make(chan error, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /wait", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		finished <- r.Context().Err()
	})
	api := netman.Handler(netman.Config{}, mux)
	compose := cfg.Compose
	if own {
		compose = cfg.ComposeInProcess
	}
	h, err := compose(api)
	must(t, err)
	endpoint, transport := serve(h)
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.Header.Set("Authorization", "Bearer alice")
		return transport.RoundTrip(r)
	})}
	cs := connectClient(t, &sdk.StreamableClientTransport{
		Endpoint: endpoint + "/mcp", HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1,
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	clientDone := make(chan error, 1)
	go func() {
		_, err := cs.CallTool(ctx, &sdk.CallToolParams{Name: "wait"})
		clientDone <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not start")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("handler cancellation = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("disconnect did not cancel the synthetic request")
	}
	select {
	case err := <-clientDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("client cancellation = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("canceled SDK call remained open")
	}
}

func TestHandshakeOutputLimit(t *testing.T) {
	cfg := config()
	cfg.Limits.MaxOutputBytes = 512
	cfg.Instructions = strings.Repeat("instruction ", 100)
	h, err := cfg.Compose(nil)
	must(t, err)
	for _, test := range []struct{ version, method string }{
		{"2025-11-25", "initialize"},
		{"2026-07-28", "server/discover"},
	} {
		t.Run(test.method, func(t *testing.T) {
			var seen atomic.Bool
			client := sdk.NewClient(&sdk.Implementation{Name: "runtime-test", Version: "1"}, nil)
			transport := &sdk.StreamableClientTransport{
				Endpoint: "http://example.test/mcp", DisableStandaloneSSE: true, MaxRetries: -1,
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					r.Header.Set("Authorization", "Bearer alice")
					w := httptest.NewRecorder()
					h.ServeHTTP(w, r)
					if strings.Contains(w.Body.String(), "instruction ") {
						t.Error("oversized instructions were sent")
					}
					if strings.Contains(w.Body.String(), "output limit exceeded") {
						seen.Store(true)
					}
					return w.Result(), nil
				})},
			}
			cs, err := client.Connect(t.Context(), transport, &sdk.ClientSessionOptions{ProtocolVersion: test.version})
			if cs != nil {
				cs.Close()
			}
			if err == nil || !seen.Load() {
				t.Fatalf("handshake did not return an output limit error: %v", err)
			}
		})
	}
}

func TestInternalErrorFitsMinimumOutputLimit(t *testing.T) {
	const limit = 288
	r := route("mismatch", "/work", 204, emptySchema, ackSchema)
	cfg := config(r)
	cfg.Limits.MaxOutputBytes = limit
	must(t, cfg.AddTool(netmanmcp.Tool{
		Name: "panic", InputSchema: json.RawMessage(emptySchema), OutputSchema: json.RawMessage(ackSchema),
		Authorize: cfg.Authorize,
		Handler: func(context.Context, netmanmcp.Principal, json.RawMessage) (any, error) {
			panic("tool panic")
		},
	}))
	h, err := cfg.Compose(netman.Handler(netman.Config{}, http.NewServeMux()))
	must(t, err)

	for _, name := range []string{"panic", "mismatch"} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "http://example.test/mcp", strings.NewReader(
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":{},"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`))
			req.Header.Set("Authorization", "Bearer alice")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
			req.Header.Set("Mcp-Method", "tools/call")
			req.Header.Set("Mcp-Name", name)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			var response struct {
				Result json.RawMessage
			}
			must(t, json.Unmarshal(w.Body.Bytes(), &response))
			if len(response.Result) == 0 {
				t.Fatalf("missing result: %d %s", w.Code, w.Body.String())
			}
			if len(response.Result) > limit {
				t.Fatalf("result is %d bytes, limit is %d", len(response.Result), limit)
			}
			var res sdk.CallToolResult
			must(t, json.Unmarshal(response.Result, &res))
			f := toolFailure(t, &res, "internal_error")
			if f.RequestID == "" || f.RequestID != w.Header().Get("X-Request-ID") {
				t.Fatalf("failure request ID = %q, header = %q", f.RequestID, w.Header().Get("X-Request-ID"))
			}
		})
	}
	cfg.Limits.MaxOutputBytes = limit - 1
	if _, err := cfg.Compose(netman.Handler(netman.Config{}, http.NewServeMux())); err == nil {
		t.Fatal("accepted output limit below the documented minimum")
	}
}
