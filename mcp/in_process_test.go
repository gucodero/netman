package mcp_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	netmanmcp "github.com/gucodero/netman/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

func TestInProcessRequiresLocalPolicies(t *testing.T) {
	api := http.NotFoundHandler()
	for _, missing := range []string{"authenticate", "authorize", "remote", "gateway"} {
		t.Run(missing, func(t *testing.T) {
			cfg := oauthConfig(t)
			cfg.Authenticate = func(*http.Request) (netmanmcp.Principal, string, error) {
				return netmanmcp.Principal{Actor: "alice", Tenant: "north"}, "", nil
			}
			switch missing {
			case "authenticate":
				cfg.Authenticate = nil
			case "authorize":
				cfg.Authorize = nil
			case "remote":
				cfg.Remote = &netmanmcp.RemoteConfig{}
			case "gateway":
				auth, policy := cfg.Authenticate, cfg.Authorize
				cfg = netmanmcp.NewGateway("/mcp")
				cfg.Authenticate, cfg.Authorize = auth, policy
			}
			if _, err := cfg.ComposeInProcess(api); err == nil {
				t.Fatal("invalid config composed")
			}
		})
	}
}

func TestInProcessMount(t *testing.T) {
	t.Run("handler", func(t *testing.T) { testInProcessMount(t, false) })
	t.Run("loopback", func(t *testing.T) { testInProcessMount(t, true) })
}

func testInProcessMount(t *testing.T, loopback bool) {
	cfg := oauthConfig(t, route("write", "/api/write", 204, emptySchema, ackSchema))
	cfg.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
		p, _ := netmanmcp.PrincipalFromContext(r.Context())
		return p, "", nil
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("external request reached the API: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	})
	h, err := cfg.ComposeInProcess(api)
	must(t, err)
	send := func(r *http.Request) *http.Response {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Result()
	}
	if loopback {
		if testing.Short() {
			t.Skip("requires a loopback listener")
		}
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Skipf("loopback unavailable: %v", err)
		}
		server := &http.Server{Handler: h}
		go func() { _ = server.Serve(ln) }()
		t.Cleanup(func() { _ = server.Close() })
		send = func(r *http.Request) *http.Response {
			actual, err := http.NewRequestWithContext(t.Context(), r.Method, "http://"+ln.Addr().String()+r.URL.Path, r.Body)
			must(t, err)
			actual.Header = r.Header.Clone()
			resp, err := http.DefaultClient.Do(actual)
			must(t, err)
			return resp
		}
	}

	for _, r := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/api/write", nil),
		httptest.NewRequest(http.MethodGet, "/health", nil),
		httptest.NewRequest(http.MethodGet, "/openapi.json", nil),
		httptest.NewRequest(http.MethodGet, "/mcp/other", nil),
	} {
		resp := send(r)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: status %d", r.Method, r.URL.Path, resp.StatusCode)
		}
	}
	for _, path := range []string{metadataRoot, metadataPath} {
		resp := send(httptest.NewRequest(http.MethodGet, path, nil))
		var metadata oauthex.ProtectedResourceMetadata
		must(t, json.NewDecoder(resp.Body).Decode(&metadata))
		resp.Body.Close()
		if resp.StatusCode != 200 || metadata.Resource != oauthResource {
			t.Errorf("metadata %s: %d, %+v", path, resp.StatusCode, metadata)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer valid")
	r.Header.Set("Content-Type", "application/vnd.netman.mcp-policy+json")
	resp := send(r)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("policy endpoint returned %d", resp.StatusCode)
	}
	r = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	r.Header.Set("Authorization", "Bearer wrong-audience")
	resp = send(r)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong audience returned %d", resp.StatusCode)
	}
	r = httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	r.Header.Set("Authorization", "Bearer valid")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	resp = send(r)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("mcp tools/list returned %d", resp.StatusCode)
	}
}

func TestInProcessRevocation(t *testing.T) {
	cfg := config(route("write", "/api/write", 204, emptySchema, ackSchema))
	allowed := true
	cfg.Authorize = func(_ context.Context, _ netmanmcp.Principal, _ netmanmcp.Operation) bool { return allowed }
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("revoked call reached the API")
	})
	h, err := cfg.ComposeInProcess(api)
	must(t, err)
	cs := connectHTTP(t, h, "alice")
	list, err := cs.ListTools(t.Context(), nil)
	must(t, err)
	if len(list.Tools) != 1 || list.Tools[0].Name != "write" {
		t.Fatalf("visible tools = %v", list.Tools)
	}
	allowed = false
	denied(t, cs, "write", "{}")
	list, err = cs.ListTools(t.Context(), nil)
	must(t, err)
	if len(list.Tools) != 0 {
		t.Fatalf("visible tools after revocation = %v", list.Tools)
	}
}
