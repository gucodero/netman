package mcp_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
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

func TestStandalone(t *testing.T) {
	t.Run("in-process HTTP", func(t *testing.T) {
		testStandalone(t, "https://service.test", func(h http.Handler) http.RoundTripper {
			return roundTripFunc(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w.Result(), nil
			})
		})
	})
	t.Run("loopback", func(t *testing.T) {
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			t.Skipf("loopback listener denied: %v", err)
		}
		must(t, err)
		t.Cleanup(func() { ln.Close() })
		testStandalone(t, "http://"+ln.Addr().String(), func(h http.Handler) http.RoundTripper {
			server := &httptest.Server{Listener: ln, Config: &http.Server{Handler: h}}
			server.Start()
			t.Cleanup(server.Close)
			return server.Client().Transport
		})
	})
}

func testStandalone(t *testing.T, service string, start func(http.Handler) http.RoundTripper) {
	t.Helper()
	pinned := route("write", "/tenants/{tenant}/{target}", 204, `{
		"type":"object","required":["path"],"additionalProperties":false,
		"properties":{"path":{"type":"object","required":["tenant","target"],"properties":{
			"tenant":{"type":"string"},"target":{"type":"string"}}},
			"query":{"type":"object","properties":{"count":{"type":"integer"},"q":{"type":"string"}}}}
	}`, ackSchema)
	pinned.Bindings.Path = map[string]string{"tenant": "tenant", "target": "target"}
	pinned.Bindings.Query = map[string]string{"count": "count", "q": "q"}
	second := route("read", "/read", 204, emptySchema, ackSchema)
	var receivedMu sync.Mutex
	var received []string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /tenants/{tenant}/{target}", func(w http.ResponseWriter, r *http.Request) {
		credential := r.Header.Get("Authorization")
		if credential != "Bearer alice-api" && credential != "Bearer exchanged-alice" {
			t.Errorf("unexpected API credential %q", credential)
		}
		if r.PathValue("tenant") != "north" || r.PathValue("target") != "a/b? #" ||
			!strings.Contains(r.URL.EscapedPath(), "a%2Fb%3F%20%23") {
			t.Errorf("incorrect path binding: %s (%q)", r.URL, r.PathValue("target"))
		}
		if r.URL.Query().Get("q") != "a+b&c" {
			t.Errorf("incorrect query binding: %s", r.URL.RawQuery)
		}
		receivedMu.Lock()
		received = append(received, credential+" count="+r.URL.Query().Get("count"))
		receivedMu.Unlock()
		if r.URL.Query().Get("count") == "0" {
			w.Header().Set("Retry-After", "7")
			netman.WriteError(w, r, netman.Forbidden("guard denied"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	var wrongHandler atomic.Bool
	mux.HandleFunc("POST /tenants/{tenant}/specific", func(w http.ResponseWriter, _ *http.Request) {
		wrongHandler.Store(true)
		w.WriteHeader(http.StatusNoContent)
	})
	api := netman.Handler(netman.Config{}, mux)
	buildA := func(name string, remove bool, live netmanmcp.Route) http.Handler {
		a := config(live, second)
		a.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
			switch r.Header.Get("Authorization") {
			case "Bearer policy-alice":
				return netmanmcp.Principal{Actor: "alice", Tenant: "north"}, "", nil
			case "Bearer policy-bob":
				return netmanmcp.Principal{Actor: "bob", Tenant: "south"}, "", nil
			}
			return netmanmcp.Principal{}, "", errors.New("invalid policy credential")
		}
		a.Authorize = func(_ context.Context, p netmanmcp.Principal, op netmanmcp.Operation) bool {
			return op.ID == second.RouteID || p.Actor == "alice" && p.Tenant == "north"
		}
		must(t, a.SetTenantSelectors(pinned.RouteID, netmanmcp.TenantSelector{Group: "path", Keys: []string{"tenant"}}))
		must(t, a.Rename(pinned.RouteID, name))
		must(t, a.Describe(pinned.RouteID, "current description"))
		must(t, a.SetDestructiveHint(pinned.RouteID, false))
		if remove {
			must(t, a.Remove(pinned.RouteID))
		}
		h, err := a.Compose(api)
		must(t, err)
		return h
	}
	var current atomic.Pointer[http.Handler]
	var unreachable, refuseAPI, removeBeforeDispatch atomic.Bool
	var requests, accepted, delegated atomic.Int64
	setA := func(h http.Handler) { current.Store(&h) }
	setA(buildA("write", false, pinned))
	transport := start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		(*current.Load()).ServeHTTP(w, r)
	}))
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if unreachable.Load() && r.URL.Path == "/mcp" {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		if r.URL.Path != "/mcp" && refuseAPI.Load() {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
		}
		if r.URL.Path != "/mcp" && removeBeforeDispatch.Swap(false) {
			setA(buildA("write_current", true, pinned))
		}
		return transport.RoundTrip(r)
	})}
	remote := &netmanmcp.RemoteConfig{
		APIBaseURL: service, PolicyURL: service + "/mcp", Client: client, PolicyTimeout: 250 * time.Millisecond,
		AcceptAudience: func(_ context.Context, _ netmanmcp.Principal, dest netmanmcp.Destination, incoming string) bool {
			accepted.Add(1)
			return dest.Kind == "api" && (incoming == "Bearer alice-api" || incoming == "Bearer valid")
		},
		Delegate: func(_ context.Context, p netmanmcp.Principal, dest netmanmcp.Destination, incoming string) (string, error) {
			delegated.Add(1)
			if dest.Kind == "policy" {
				return "Bearer policy-" + p.Actor, nil
			}
			if incoming == "Bearer mcp-only" {
				return incoming, nil
			}
			return "Bearer exchanged-alice", nil
		},
	}
	b := config(pinned, second)
	auth := b.Authenticate
	b.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
		switch r.Header.Get("Authorization") {
		case "Bearer alice-api", "Bearer mcp-only", "Bearer mixed-only":
			return netmanmcp.Principal{Actor: "alice", Tenant: "north"}, "", nil
		case "Bearer alice-south":
			return netmanmcp.Principal{Actor: "alice", Tenant: "south"}, "", nil
		}
		return auth(r)
	}
	b.Remote, b.Limits.PageSize = remote, 1
	h, err := b.Compose(nil)
	must(t, err)
	alice, bob := connectHTTP(t, h, "alice-api"), connectHTTP(t, h, "bob")
	list := func(cs *sdk.ClientSession) []string {
		t.Helper()
		var names []string
		for item, err := range cs.Tools(t.Context(), nil) {
			must(t, err)
			names = append(names, item.Name)
			if item.Name != "read" && (item.Description != "current description" ||
				item.Annotations.DestructiveHint == nil || *item.Annotations.DestructiveHint) {
				t.Errorf("effective metadata missing: %+v", item)
			}
		}
		return names
	}
	wantList := func(cs *sdk.ClientSession, want ...string) {
		t.Helper()
		if got := list(cs); !slices.Equal(got, want) {
			t.Fatalf("tools = %v, want %v", got, want)
		}
	}
	wantList(alice, "read", "write")
	wantList(bob, "read")
	wantList(connectHTTP(t, h, "alice-south"))
	page, err := alice.ListTools(t.Context(), nil)
	must(t, err)
	if page.NextCursor == "" {
		t.Fatal("expected a cursor")
	}
	args := `{"path":{"tenant":"north","target":"a/b? #"},"query":{"q":"a+b&c"}}`
	denied(t, bob, "write", args)
	denied(t, alice, "write", strings.Replace(args, "north", "south", 1))
	setA(buildA("write_current", false, pinned))
	denied(t, alice, "write", args)
	if _, err := alice.ListTools(t.Context(), &sdk.ListToolsParams{Cursor: page.NextCursor}); err == nil {
		t.Fatal("old cursor survived renaming")
	}
	wantList(alice, "read", "write_current")
	if res := call(t, alice, "write_current", args); res.IsError {
		t.Fatalf("passthrough call failed: %+v", res)
	}
	zero := strings.Replace(args, `"q":`, `"count":0,"q":`, 1)
	failure := toolFailure(t, call(t, alice, "write_current", zero), "http_403")
	if failure.Message != "guard denied" || failure.Recovery == nil || failure.Recovery.RetryAfter != float64(7) {
		t.Fatalf("incorrect API Problem translation: %+v", failure)
	}
	denial := denied(t, bob, "write_current", args)
	missingCredential := denied(t, connectHTTP(t, h, "mcp-only"), "write_current", args)
	refuseAPI.Store(true)
	refused := denied(t, alice, "write_current", args)
	refuseAPI.Store(false)
	if missingCredential != denial || refused != denial {
		t.Fatalf("direct denial = %q, missing credential = %q, dial failure = %q", denial, missingCredential, refused)
	}
	oauth := oauthConfig(t, pinned, second)
	oauth.Remote = remote
	hOAuth, err := oauth.Compose(nil)
	must(t, err)
	if res := call(t, connectHTTP(t, hOAuth, "valid"), "write_current", args); res.IsError {
		t.Fatalf("delegated call failed: %+v", res)
	}
	receivedMu.Lock()
	if want := []string{"Bearer alice-api count=", "Bearer alice-api count=0", "Bearer exchanged-alice count="}; !slices.Equal(received, want) {
		t.Errorf("API requests = %v, want %v", received, want)
	}
	receivedMu.Unlock()
	toolFailure(t, call(t, alice, "write_current", strings.Replace(args, "a/b? #", "specific", 1)), "internal_error")
	if wrongHandler.Load() {
		t.Fatal("remote dispatch reached a different handler")
	}
	for _, change := range []struct {
		name string
		edit func(*netmanmcp.Route)
	}{
		{"pattern", func(r *netmanmcp.Route) { r.Pattern = "/changed/{tenant}/{target}" }},
		{"input schema", func(r *netmanmcp.Route) {
			r.InputSchema = []byte(strings.Replace(string(r.InputSchema), `"type":"integer"`, `"type":"integer","minimum":1`, 1))
		}},
		{"output schema", func(r *netmanmcp.Route) {
			r.OutputSchema = []byte(`{"type":"object","properties":{"status":{"type":"integer","const":204}}}`)
		}},
		{"success status", func(r *netmanmcp.Route) { r.Status = http.StatusAccepted }},
	} {
		t.Run(change.name, func(t *testing.T) {
			changed := pinned
			change.edit(&changed)
			setA(buildA("write_current", false, changed))
			denied(t, alice, "write_current", args)
			wantList(alice, "read")
		})
	}
	setA(buildA("write_current", false, pinned))
	removeBeforeDispatch.Store(true)
	toolFailure(t, call(t, alice, "write_current", args), "internal_error")
	receivedMu.Lock()
	if len(received) != 3 {
		t.Errorf("unexpected dispatch after policy check: %v", received)
	}
	receivedMu.Unlock()
	denied(t, alice, "write_current", args)
	wantList(alice, "read")
	unreachable.Store(true)
	wantList(alice)
	denied(t, alice, "read", "{}")

	// The mixed command uses live names for HTTP routes and authorizes its
	// own struct tools. A collision suppresses both sides of the name.
	unreachable.Store(false)
	setA(buildA("write_current", false, pinned))
	var localCalls atomic.Int64
	must(t, netmanmcp.RegisterStruct(b, netmanmcp.StructOperation{
		Kind: "tool", ID: "local_probe", Name: "local_probe",
		InputSchema: []byte(emptySchema), OutputSchema: []byte(`{"type":"object","properties":{"data":{"type":"boolean"}},"required":["data"]}`),
	}, nil, nil, func(_ context.Context, _ struct{}, encode func(any) error) error {
		localCalls.Add(1)
		return encode(true)
	}))
	b.Authorize = func(_ context.Context, p netmanmcp.Principal, op netmanmcp.Operation) bool {
		return op.ID != "local_probe" || p.Actor == "alice"
	}
	mixed, err := b.ComposeStandalone()
	must(t, err)
	mixedClient := connectHTTP(t, mixed, "mixed-only")
	mixedBob := connectHTTP(t, mixed, "bob")
	counts := func() [3]int64 { return [3]int64{requests.Load(), accepted.Load(), delegated.Load()} }
	before := counts()
	if res := call(t, mixedClient, "local_probe", "{}"); res.IsError {
		t.Fatalf("direct local call failed: %+v", res)
	}
	denied(t, mixedBob, "local_probe", "{}")
	if got := counts(); got != before || localCalls.Load() != 1 {
		t.Fatalf("direct local calls changed request or credential counts: %v -> %v, local runs = %d", before, got, localCalls.Load())
	}
	checkMixed := func(want ...string) {
		t.Helper()
		var got []string
		for item, err := range mixedClient.Tools(t.Context(), nil) {
			must(t, err)
			got = append(got, item.Name)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("mixed tools = %v, want %v", got, want)
		}
	}
	checkMixed("local_probe", "read", "write_current")
	if res := call(t, mixedClient, "write_current", args); res.IsError {
		t.Fatalf("mixed route call failed: %+v", res)
	}
	receivedMu.Lock()
	if len(received) != 4 || received[3] != "Bearer exchanged-alice count=" {
		t.Errorf("mixed route did not use the exchanged API credential: %v", received)
	}
	receivedMu.Unlock()

	setA(buildA("local_probe", false, pinned))
	checkMixed("read")
	before = counts()
	denied(t, mixedClient, "local_probe", "{}")
	if got := counts(); got != before || localCalls.Load() != 1 {
		t.Fatalf("colliding call changed request or credential counts: %v -> %v, local runs = %d", before, got, localCalls.Load())
	}
	unreachable.Store(true)
	checkMixed()
	denied(t, mixedClient, "local_probe", "{}")
	if res := call(t, connectHTTP(t, mixed, "alice-south"), "local_probe", "{}"); res.IsError || localCalls.Load() != 2 {
		t.Fatalf("uncollided local operation failed after API loss: %+v, calls = %d", res, localCalls.Load())
	}
}

func TestRemoteOrigins(t *testing.T) {
	for _, tc := range []struct {
		name, api, policy string
		ok                bool
	}{
		{"https", "https://service.test/v1", "https://SERVICE.test:443/mcp", true},
		{"localhost", "http://localhost", "http://localhost:80/mcp", true},
		{"ipv4 loopback", "http://127.23.4.5:8080", "http://127.23.4.5:8080/mcp", true},
		{"ipv6 loopback", "http://[::1]", "http://[::1]/mcp", true},
		{"lookalike localhost", "http://localhoſt", "http://localhoſt/mcp", false},
		{"cleartext API", "http://service.test", "https://service.test/mcp", false},
		{"cleartext policy", "https://service.test", "http://service.test/mcp", false},
		{"different hosts", "https://api.test", "https://policy.test/mcp", false},
		{"different ports", "https://service.test:8443", "https://service.test/mcp", false},
		{"different schemes", "http://localhost", "https://localhost:80/mcp", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config()
			cfg.Remote = &netmanmcp.RemoteConfig{
				APIBaseURL: tc.api, PolicyURL: tc.policy,
				AcceptAudience: func(context.Context, netmanmcp.Principal, netmanmcp.Destination, string) bool {
					return true
				},
			}
			_, err := cfg.Compose(nil)
			if (err == nil) != tc.ok {
				t.Fatalf("Compose error = %v, want success = %t", err, tc.ok)
			}
		})
	}
}
