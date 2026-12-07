package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/internal/dispatch"
	netmanmcp "github.com/gucodero/netman/mcp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGateway(t *testing.T) {
	for _, loopback := range []bool{false, true} {
		name := "in-process HTTP"
		if loopback {
			name = "loopback"
		}
		t.Run(name, func(t *testing.T) { testGateway(t, loopback) })
	}
}

func gatewayListener(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("loopback listener denied: %v", err)
	}
	must(t, err)
	server := &httptest.Server{Listener: ln, Config: &http.Server{Handler: h}}
	server.Start()
	t.Cleanup(server.Close)
	return server
}

func testGateway(t *testing.T, loopback bool) {
	const incoming = "Bearer orders-alice-north"
	principals := map[string]netmanmcp.Principal{
		incoming:                 {Actor: "alice", Tenant: "north"},
		"Bearer gateway-bob":     {Actor: "bob", Tenant: "south"},
		"Bearer gateway-alice-s": {Actor: "alice", Tenant: "south"},
	}
	type service struct {
		name           string
		route          netmanmcp.Route
		current        atomic.Pointer[http.Handler]
		down           atomic.Bool
		listener       *httptest.Server
		requests       atomic.Int32
		policyRequests atomic.Int32
	}
	orders := &service{name: "orders", route: route("get", "/order", 204, emptySchema, ackSchema)}
	stock := &service{name: "stock", route: route("count", "/stock", 204, emptySchema, ackSchema)}
	stock.route.RouteID = orders.route.RouteID
	gateway := netmanmcp.NewGateway("/mcp")
	gateway.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
		p, ok := principals[r.Header.Get("Authorization")]
		if !ok {
			return p, "", errors.New("invalid gateway credential")
		}
		return p, "", nil
	}
	gateway.Authorize = func(context.Context, netmanmcp.Principal, netmanmcp.Operation) bool { return true }

	var denyStockCall, denyStockCredential, refuseStockAPI, delayStockCredential, delayStockResponse atomic.Bool
	update := func(s *service, name string, remove bool) {
		live := s.route
		if name == "changed" {
			live.OutputSchema = json.RawMessage(emptySchema)
		}
		a := config(live)
		a.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
			raw := r.Header.Get("Authorization")
			for _, p := range principals {
				if raw == "Bearer "+s.name+"-policy-"+p.Actor+"-"+p.Tenant {
					return p, "", nil
				}
			}
			t.Errorf("%s: unexpected policy credential %q", s.name, raw)
			return netmanmcp.Principal{}, "", errors.New("invalid policy credential")
		}
		a.Authorize = func(_ context.Context, p netmanmcp.Principal, op netmanmcp.Operation) bool {
			if s == stock {
				return p.Actor == "alice" && p.Tenant == "north" && (op.Action != "call" || !denyStockCall.Load())
			}
			return true
		}
		must(t, a.Rename(s.route.RouteID, name))
		if remove {
			must(t, a.Remove(s.route.RouteID))
		}
		mux := http.NewServeMux()
		mux.HandleFunc("POST "+s.route.Pattern, func(w http.ResponseWriter, r *http.Request) {
			raw := r.Header.Get("Authorization")
			if (s == orders && raw != incoming) || (s == stock && raw != "Bearer stock-api-alice-north") {
				t.Errorf("%s: unexpected dispatch headers %v", s.name, r.Header)
			}
			s.requests.Add(1)
			w.WriteHeader(http.StatusNoContent)
		})
		h, err := a.Compose(netman.Handler(netman.Config{}, mux))
		must(t, err)
		s.current.Store(&h)
	}
	for _, s := range []*service{orders, stock} {
		update(s, s.route.Name, false)
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/mcp" {
				s.policyRequests.Add(1)
			}
			if s.down.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			if r.URL.Path != "/mcp" && r.Header.Get(dispatch.RouteHeader) != s.route.RouteID {
				t.Errorf("%s: missing confirmed route ID", s.name)
			}
			(*s.current.Load()).ServeHTTP(w, r)
		})
		url := "https://" + s.name + ".test"
		client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w.Result(), nil
		})}
		if loopback {
			server := gatewayListener(t, handler)
			s.listener = server
			url, client = server.URL, server.Client()
		}
		transport := client.Transport
		refusingTransport := &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return nil, syscall.ECONNREFUSED
			},
		}
		client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if s == stock && r.URL.Path != "/mcp" && refuseStockAPI.Load() {
				return refusingTransport.RoundTrip(r)
			}
			res, err := transport.RoundTrip(r)
			if s == stock && r.URL.Path != "/mcp" && delayStockResponse.Load() && err == nil {
				res.Body.Close()
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			return res, err
		})
		must(t, gateway.AddService(netmanmcp.GatewayService{
			Name: s.name, Prefix: s.name, Routes: []netmanmcp.Route{s.route},
			Remote: netmanmcp.RemoteConfig{
				APIBaseURL: url, PolicyURL: url + "/mcp", Client: client,
				AcceptAudience: func(_ context.Context, _ netmanmcp.Principal, d netmanmcp.Destination, value string) bool {
					if d.Service != s.name {
						t.Errorf("unexpected destination: %+v", d)
					}
					return d.Service == "orders" && d.Kind == "api" && value == incoming
				},
				Delegate: func(ctx context.Context, p netmanmcp.Principal, d netmanmcp.Destination, _ string) (string, error) {
					if d.Service != s.name || !strings.HasPrefix(d.URL, url) {
						t.Errorf("unexpected destination: %+v", d)
					}
					if s == stock && d.Kind == "api" {
						if delayStockCredential.Load() {
							<-ctx.Done()
							return "", ctx.Err()
						}
						if denyStockCredential.Load() {
							return "", errors.New("credential unavailable")
						}
					}
					return "Bearer " + d.Service + "-" + d.Kind + "-" + p.Actor + "-" + p.Tenant, nil
				},
			},
		}))
	}
	must(t, gateway.AddTool(netmanmcp.Tool{
		Name: "cancelled", InputSchema: json.RawMessage(emptySchema), OutputSchema: json.RawMessage(ackSchema),
		Authorize: func(_ context.Context, p netmanmcp.Principal, _ netmanmcp.Operation) bool {
			return p.Actor == "alice" && p.Tenant == "north"
		},
		Handler: func(ctx context.Context, _ netmanmcp.Principal, args json.RawMessage) (any, error) {
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			if _, err := netmanmcp.CallGatewayRoute(ctx, orders.name, orders.route.RouteID, args, time.Second); !errors.Is(err, context.Canceled) {
				t.Errorf("canceled hop returned %v", err)
			}
			return map[string]int{"status": 204}, nil
		},
	}))
	must(t, gateway.AddTool(netmanmcp.Tool{
		Name: "summary", InputSchema: json.RawMessage(emptySchema), OutputSchema: json.RawMessage(ackSchema),
		Authorize: func(_ context.Context, p netmanmcp.Principal, _ netmanmcp.Operation) bool {
			return p.Actor == "alice" && p.Tenant == "north"
		},
		Handler: func(ctx context.Context, _ netmanmcp.Principal, args json.RawMessage) (any, error) {
			for _, s := range []*service{orders, stock} {
				res, err := netmanmcp.CallGatewayRoute(ctx, s.name, s.route.RouteID, args, time.Second)
				if err != nil {
					return nil, err
				}
				if res.IsError {
					return nil, errors.New("gateway hop failed")
				}
			}
			return map[string]int{"status": 204}, nil
		},
	}))
	h, err := gateway.Compose(nil)
	must(t, err)
	connectGateway := func(token string) *sdk.ClientSession { return connectHTTP(t, h, token) }
	if loopback {
		server := gatewayListener(t, h)
		connectGateway = func(token string) *sdk.ClientSession {
			client := server.Client()
			base := client.Transport
			client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				r = r.Clone(r.Context())
				r.Header.Set("Authorization", "Bearer "+token)
				return base.RoundTrip(r)
			})}
			return connectClient(t, &sdk.StreamableClientTransport{
				Endpoint: server.URL + "/mcp", HTTPClient: client, DisableStandaloneSSE: true, MaxRetries: -1,
			})
		}
	}
	alice := connectGateway("orders-alice-north")
	bob := connectGateway("gateway-bob")
	aliceSouth := connectGateway("gateway-alice-s")
	wantList := func(cs *sdk.ClientSession, want ...string) {
		t.Helper()
		var names []string
		for item, err := range cs.Tools(t.Context(), nil) {
			must(t, err)
			names = append(names, item.Name)
		}
		if !slices.Equal(names, want) {
			t.Fatalf("tools = %v, want %v", names, want)
		}
	}
	wantList(alice, "cancelled", "orders.get", "stock.count", "summary")
	wantList(bob, "orders.get")
	wantList(aliceSouth, "orders.get")
	denied(t, bob, "stock.count", "{}")
	denied(t, aliceSouth, "stock.count", "{}")
	denied(t, bob, "summary", "{}")

	beforePolicy := orders.policyRequests.Load()
	if _, err := netmanmcp.CallGatewayRoute(t.Context(), orders.name, orders.route.RouteID, json.RawMessage(`{}`), time.Second); err == nil {
		t.Fatal("hop accepted an unrelated context")
	}
	if result := call(t, alice, "cancelled", "{}"); result.IsError {
		t.Fatalf("cancellation probe failed: %+v", result)
	}
	if orders.policyRequests.Load() != beforePolicy || orders.requests.Load() != 0 || stock.requests.Load() != 0 {
		t.Fatal("an unrelated or canceled context reached a service")
	}

	if result := call(t, alice, "summary", "{}"); result.IsError {
		t.Fatalf("cross-service call failed: %+v", result)
	}
	denyStockCall.Store(true)
	directDenial := denied(t, alice, "stock.count", "{}")
	denial := toolFailure(t, call(t, alice, "summary", "{}"), "route_unavailable")
	if orders.requests.Load() != 2 || stock.requests.Load() != 1 {
		t.Fatalf("dispatch counts after denied hop: orders %d, stock %d", orders.requests.Load(), stock.requests.Load())
	}
	denyStockCall.Store(false)

	update(stock, "changed", false)
	wantList(alice, "cancelled", "orders.get", "summary")
	denied(t, alice, "stock.changed", "{}")
	if result := call(t, alice, "orders.get", "{}"); result.IsError {
		t.Fatalf("hash drift affected a healthy service: %+v", result)
	}
	update(stock, "current", true)
	denied(t, alice, "stock.current", "{}")
	absent := toolFailure(t, call(t, alice, "summary", "{}"), "route_unavailable")
	update(stock, "current", false)
	denyStockCredential.Store(true)
	noCredential := toolFailure(t, call(t, alice, "summary", "{}"), "route_unavailable")
	denyStockCredential.Store(false)
	if absent != denial || noCredential != denial || stock.requests.Load() != 1 {
		t.Fatalf("denial = %+v, missing route = %+v, missing credential = %+v, stock dispatches = %d",
			denial, absent, noCredential, stock.requests.Load())
	}
	wantList(alice, "cancelled", "orders.get", "stock.current", "summary")

	refuseStockAPI.Store(true)
	if got := denied(t, alice, "stock.current", "{}"); got != directDenial {
		t.Fatalf("direct dial failure = %q, want %q", got, directDenial)
	}
	refused := toolFailure(t, call(t, alice, "summary", "{}"), "route_unavailable")
	refuseStockAPI.Store(false)
	delayStockCredential.Store(true)
	expired := toolFailure(t, call(t, alice, "summary", "{}"), "route_unavailable")
	delayStockCredential.Store(false)
	if refused != denial || expired != denial || stock.requests.Load() != 1 {
		t.Fatalf("denial = %+v, dial failure = %+v, pre-dispatch deadline = %+v, stock dispatches = %d",
			denial, refused, expired, stock.requests.Load())
	}
	delayStockResponse.Store(true)
	afterDispatch := toolFailure(t, call(t, alice, "summary", "{}"), "internal_error")
	delayStockResponse.Store(false)
	if afterDispatch.RequestID == "" || stock.requests.Load() != 2 {
		t.Fatalf("post-dispatch failure = %+v, stock dispatches = %d", afterDispatch, stock.requests.Load())
	}

	stock.down.Store(true)
	if loopback {
		stock.listener.Close()
	}
	outage := toolFailure(t, call(t, alice, "summary", "{}"), "route_unavailable")
	if outage != denial || outage.Message != "The route is unavailable." {
		t.Fatalf("denial = %+v, outage = %+v", denial, outage)
	}
	wantList(alice, "cancelled", "orders.get", "summary")

	update(orders, "stock.current", false)
	wantList(alice, "cancelled", "summary")
	beforeOrders := orders.requests.Load()
	beforePolicy = orders.policyRequests.Load()
	denied(t, alice, "stock.current", "{}")
	if orders.requests.Load() != beforeOrders || orders.policyRequests.Load() != beforePolicy || stock.requests.Load() != 2 {
		t.Fatal("a call to the unavailable stock namespace reached the orders service")
	}
	update(orders, "current", false)
	denied(t, alice, "stock.current", "{}")
	if orders.requests.Load() != beforeOrders || orders.policyRequests.Load() != beforePolicy {
		t.Fatal("a matching live name in orders received a call to stock")
	}
	if result := call(t, alice, "orders.current", "{}"); result.IsError {
		t.Fatalf("healthy service call failed: %+v", result)
	}
}

func TestGatewayOAuthDoesNotForwardBearer(t *testing.T) {
	cfg := netmanmcp.NewGateway("/mcp")
	auth := oauthConfig(t)
	cfg.OAuth, cfg.Authorize = auth.OAuth, auth.Authorize
	var exchanges atomic.Int32
	var exchangePolicy atomic.Bool
	pinned := route("get", "/order", 204, emptySchema, ackSchema)
	service, err := config(pinned).Compose(http.NotFoundHandler())
	must(t, err)
	must(t, cfg.AddService(netmanmcp.GatewayService{
		Name: "orders", Prefix: "orders", Routes: []netmanmcp.Route{pinned},
		Remote: netmanmcp.RemoteConfig{
			APIBaseURL: "https://orders.test", PolicyURL: "https://orders.test/mcp",
			Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path != "/mcp" || r.Header.Get("Authorization") != "Bearer alice" {
					t.Error("the gateway forwarded its OAuth token")
					return nil, errors.New("unexpected outbound request")
				}
				w := httptest.NewRecorder()
				service.ServeHTTP(w, r)
				return w.Result(), nil
			})},
			AcceptAudience: func(context.Context, netmanmcp.Principal, netmanmcp.Destination, string) bool {
				t.Error("OAuth bearer must not be eligible for passthrough")
				return true
			},
			Delegate: func(_ context.Context, _ netmanmcp.Principal, d netmanmcp.Destination, value string) (string, error) {
				exchanges.Add(1)
				if d.Kind == "policy" && exchangePolicy.Load() {
					return "Bearer alice", nil
				}
				return value, nil
			},
		},
	}))
	h, err := cfg.Compose(nil)
	must(t, err)
	cs := connectHTTP(t, h, "valid")
	page, err := cs.ListTools(t.Context(), nil)
	must(t, err)
	if len(page.Tools) != 0 || exchanges.Load() != 1 {
		t.Fatalf("tools = %v, exchange attempts = %d", page.Tools, exchanges.Load())
	}
	exchangePolicy.Store(true)
	denied(t, cs, "orders.get", "{}")
}

func TestGatewayOAuthComposedDelegation(t *testing.T) {
	cfg := netmanmcp.NewGateway("/mcp")
	auth := oauthConfig(t)
	cfg.OAuth, cfg.Authorize = auth.OAuth, auth.Authorize
	services := []string{"orders", "stock"}
	pinned := route("get", "/item", 204, emptySchema, ackSchema)
	var dispatched []string
	for _, name := range services {
		base := "https://" + name + ".test"
		app := config(pinned)
		app.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
			if r.Header.Get("Authorization") != "Bearer "+name+"-policy" {
				t.Errorf("%s received an unexpected policy credential", name)
				return netmanmcp.Principal{}, "", errors.New("invalid credential")
			}
			return netmanmcp.Principal{Actor: "alice", Tenant: "north"}, "", nil
		}
		service, err := app.Compose(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+name+"-api" ||
				r.Header.Get(dispatch.RouteHeader) != pinned.RouteID {
				t.Errorf("%s received an unexpected dispatch credential or route", name)
			}
			dispatched = append(dispatched, name)
			w.WriteHeader(http.StatusNoContent)
		}))
		must(t, err)
		must(t, cfg.AddService(netmanmcp.GatewayService{
			Name: name, Prefix: name, Routes: []netmanmcp.Route{pinned},
			Remote: netmanmcp.RemoteConfig{
				APIBaseURL: base, PolicyURL: base + "/mcp",
				Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					w := httptest.NewRecorder()
					service.ServeHTTP(w, r)
					return w.Result(), nil
				})},
				AcceptAudience: func(context.Context, netmanmcp.Principal, netmanmcp.Destination, string) bool {
					t.Error("OAuth bearer must not be eligible for passthrough")
					return true
				},
				Delegate: func(_ context.Context, p netmanmcp.Principal, d netmanmcp.Destination, value string) (string, error) {
					if d.Service != name || p.Actor != "alice" || p.Tenant != "north" || value != "Bearer valid" {
						t.Errorf("unexpected delegation for %s: %+v, %+v", name, d, p)
					}
					return "Bearer " + name + "-" + d.Kind, nil
				},
			},
		}))
	}
	must(t, cfg.AddTool(netmanmcp.Tool{
		Name: "summary", InputSchema: json.RawMessage(emptySchema), OutputSchema: json.RawMessage(ackSchema),
		Authorize: cfg.Authorize,
		Handler: func(ctx context.Context, _ netmanmcp.Principal, args json.RawMessage) (any, error) {
			for _, name := range services {
				res, err := netmanmcp.CallGatewayRoute(ctx, name, pinned.RouteID, args, time.Second)
				if err != nil {
					return nil, err
				}
				if res.IsError {
					return nil, errors.New("gateway hop failed")
				}
			}
			return map[string]int{"status": 204}, nil
		},
	}))
	h, err := cfg.Compose(nil)
	must(t, err)
	result := call(t, connectHTTP(t, h, "valid"), "summary", "{}")
	if result.IsError || !slices.Equal(dispatched, services) {
		t.Fatalf("OAuth composed call = %+v, dispatched to %v", result, dispatched)
	}
}

func TestGatewayServicePrefixes(t *testing.T) {
	cfg := netmanmcp.NewGateway("/mcp")
	must(t, cfg.AddService(netmanmcp.GatewayService{Name: "one", Prefix: "valid_1-test"}))
	for _, prefix := range []string{"", "has.dot", "Uppercase", "with space", "valid_1-test"} {
		if err := cfg.AddService(netmanmcp.GatewayService{Name: "two", Prefix: prefix}); err == nil {
			t.Errorf("accepted prefix %q", prefix)
		}
	}
}

func TestComposedToolRequiredSchemas(t *testing.T) {
	for _, cfg := range []*netmanmcp.Config{config(), netmanmcp.NewGateway("/mcp")} {
		cfg.Authenticate, cfg.Authorize = config().Authenticate, config().Authorize
		for _, field := range []string{"input", "output"} {
			t.Run(field, func(t *testing.T) {
				c := *cfg
				tool := netmanmcp.Tool{
					Name: "summary", InputSchema: json.RawMessage(emptySchema), OutputSchema: json.RawMessage(ackSchema),
					Authorize: c.Authorize,
					Handler:   func(context.Context, netmanmcp.Principal, json.RawMessage) (any, error) { return nil, nil },
				}
				if field == "input" {
					tool.InputSchema = nil
				} else {
					tool.OutputSchema = nil
				}
				must(t, c.AddTool(tool))
				_, err := c.Compose(nil)
				if err == nil || !strings.Contains(err.Error(), `composed tool "summary" requires an `+field+" schema") {
					t.Fatalf("Compose returned %v", err)
				}
			})
		}
	}
}
