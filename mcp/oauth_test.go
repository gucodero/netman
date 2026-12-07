package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gucodero/netman"
	netmanmcp "github.com/gucodero/netman/mcp"
	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const (
	oauthResource = "https://mcp.example.test/public/mcp"
	oauthIssuer   = "https://issuer.example.test"
	metadataRoot  = "/.well-known/oauth-protected-resource"
	metadataPath  = metadataRoot + "/public/mcp"
)

func oauthConfig(t *testing.T, routes ...netmanmcp.Route) *netmanmcp.Config {
	t.Helper()
	cfg := config(routes...)
	cfg.Authenticate = nil
	cfg.OAuth = &netmanmcp.OAuthConfig{
		Resource: oauthResource, AuthorizationServers: []string{oauthIssuer}, Scopes: []string{"tools"},
		VerifyToken: func(_ context.Context, token, resource string) (netmanmcp.VerifiedToken, error) {
			if resource != oauthResource {
				t.Errorf("expected resource = %q", resource)
			}
			verified := netmanmcp.VerifiedToken{
				Principal: netmanmcp.Principal{Actor: "alice", Tenant: "north"},
				Audiences: []string{oauthResource}, Scopes: []string{"tools"},
				Expiration: time.Now().Add(time.Hour),
			}
			switch token {
			case "wrong-audience":
				verified.Audiences = []string{"https://mcp.example.test/api"}
			case "audience-prefix":
				verified.Audiences = []string{"https://mcp.example.test/public"}
			case "audience-trailing-slash":
				verified.Audiences = []string{oauthResource + "/"}
			case "audience-uppercase":
				verified.Audiences = []string{"https://MCP.example.test/public/mcp"}
			case "audience-port":
				verified.Audiences = []string{"https://mcp.example.test:443/public/mcp"}
			case "audience-scheme":
				verified.Audiences = []string{"http://mcp.example.test/public/mcp"}
			case "missing-audience":
				verified.Audiences = nil
			case "empty-audience-list":
				verified.Audiences = []string{}
			case "expired":
				verified.Expiration = time.Now().Add(-time.Hour)
			case "expired-under-scoped":
				verified.Expiration = time.Now().Add(-time.Hour)
				verified.Scopes = nil
			case "no-expiration":
				verified.Expiration = time.Time{}
			case "no-expiration-under-scoped":
				verified.Expiration = time.Time{}
				verified.Scopes = nil
			case "under-scoped":
				verified.Scopes = nil
			case "valid":
				verified.Audiences = []string{"https://mcp.example.test/api", oauthResource}
			default:
				return netmanmcp.VerifiedToken{}, errors.New("private verification detail")
			}
			return verified, nil
		},
	}
	return cfg
}

func TestOAuthMetadataAndChallenges(t *testing.T) {
	cfg := oauthConfig(t)
	h, err := cfg.Compose(nil)
	must(t, err)
	cfg.OAuth.Scopes[0] = "changed"
	cfg.OAuth.AuthorizationServers[0] = "https://other.example.test"

	for _, path := range []string{metadataRoot, metadataPath} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		var m oauthex.ProtectedResourceMetadata
		must(t, json.Unmarshal(w.Body.Bytes(), &m))
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" ||
			m.Resource != oauthResource || !slices.Equal(m.AuthorizationServers, []string{oauthIssuer}) ||
			!slices.Equal(m.ScopesSupported, []string{"tools"}) || !slices.Equal(m.BearerMethodsSupported, []string{"header"}) {
			t.Fatalf("metadata at %s = %d %v %+v", path, w.Code, w.Header(), m)
		}
	}

	for _, tc := range []struct {
		token      string
		code       int
		oauthError string
	}{
		{"", 401, ""},
		{"unknown", 401, "invalid_token"},
		{"wrong-audience", 401, "invalid_token"},
		{"audience-prefix", 401, "invalid_token"},
		{"audience-trailing-slash", 401, "invalid_token"},
		{"audience-uppercase", 401, "invalid_token"},
		{"audience-port", 401, "invalid_token"},
		{"audience-scheme", 401, "invalid_token"},
		{"missing-audience", 401, "invalid_token"},
		{"empty-audience-list", 401, "invalid_token"},
		{"expired", 401, "invalid_token"},
		{"expired-under-scoped", 401, "invalid_token"},
		{"no-expiration", 401, "invalid_token"},
		{"no-expiration-under-scoped", 401, "invalid_token"},
		{"under-scoped", 403, "insufficient_scope"},
	} {
		t.Run(tc.token, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "http://internal.test/mcp", nil)
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			challenges, err := oauthex.ParseWWWAuthenticate(w.Header().Values("WWW-Authenticate"))
			must(t, err)
			if w.Code != tc.code || len(challenges) != 1 || strings.Contains(w.Body.String(), "private verification detail") {
				t.Fatalf("response = %d %v %s", w.Code, w.Header(), w.Body)
			}
			challenge := challenges[0]
			if !strings.EqualFold(challenge.Scheme, "Bearer") || challenge.Params["scope"] != "tools" ||
				challenge.Params["error"] != tc.oauthError ||
				challenge.Params["resource_metadata"] != "https://mcp.example.test"+metadataPath {
				t.Fatalf("challenge = %+v", challenge)
			}
		})
	}
}

func TestOAuthSDKDiscoveryAndDispatch(t *testing.T) {
	for _, credential := range []string{"", "Bearer delegated-api-token"} {
		t.Run(credential, func(t *testing.T) {
			cfg := oauthConfig(t, route("write", "/write", 204, emptySchema, ackSchema))
			if credential != "" {
				cfg.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
					if r.Header.Get("Authorization") != "Bearer valid" {
						t.Error("hook ran before OAuth verification")
					}
					p, ok := netmanmcp.PrincipalFromContext(r.Context())
					if !ok || p.Actor != "alice" || p.Tenant != "north" {
						t.Error("hook did not receive the verified OAuth principal")
					}
					return p, credential, nil
				}
			}
			mux := http.NewServeMux()
			mux.HandleFunc("POST /write", func(w http.ResponseWriter, r *http.Request) {
				p, ok := netmanmcp.PrincipalFromContext(r.Context())
				if !ok || p.Actor != "alice" || p.Tenant != "north" || r.Header.Get("Authorization") != credential {
					t.Error("wrong identity or forwarded credential")
				}
				w.WriteHeader(http.StatusNoContent)
			})
			api := netman.Handler(netman.Config{}, mux)
			h, err := cfg.Compose(api)
			must(t, err)
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				switch r.URL.String() {
				case oauthResource:
					r = r.Clone(r.Context())
					r.URL.Path = "/mcp"
					h.ServeHTTP(w, r)
				case "https://mcp.example.test" + metadataPath:
					h.ServeHTTP(w, r)
				case oauthIssuer + "/.well-known/oauth-authorization-server":
					w.Header().Set("Content-Type", "application/json")
					w.WriteString(`{"issuer":"https://issuer.example.test","authorization_endpoint":"https://issuer.example.test/authorize","token_endpoint":"https://issuer.example.test/token","code_challenge_methods_supported":["S256"],"token_endpoint_auth_methods_supported":["none"]}`)
				case oauthIssuer + "/token":
					if err := r.ParseForm(); err != nil {
						return nil, err
					}
					if r.Form.Get("resource") != oauthResource || r.Form.Get("code_verifier") == "" || r.Form.Get("code") != "test-code" {
						t.Errorf("token exchange omitted the resource, verifier or code")
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteString(`{"access_token":"valid","token_type":"Bearer","expires_in":3600}`)
				default:
					return nil, errors.New("unexpected SDK request: " + r.URL.String())
				}
				return w.Result(), nil
			})}
			oauth, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
				Client: client, RedirectURL: "https://client.example.test/callback",
				PreregisteredClient: &oauthex.ClientCredentials{ClientID: "test-client"},
				AuthorizationCodeFetcher: func(_ context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
					u, err := url.Parse(args.URL)
					if err != nil {
						return nil, err
					}
					q := u.Query()
					if q.Get("resource") != oauthResource || q.Get("scope") != "tools" || q.Get("code_challenge_method") != "S256" {
						t.Error("authorization request omitted the resource, scope or PKCE")
					}
					return &auth.AuthorizationResult{Code: "test-code", State: q.Get("state")}, nil
				},
			})
			must(t, err)
			cs := connectClient(t, &sdk.StreamableClientTransport{
				Endpoint: oauthResource, HTTPClient: client, OAuthHandler: oauth, DisableStandaloneSSE: true, MaxRetries: -1,
			})
			list, err := cs.ListTools(t.Context(), nil)
			must(t, err)
			if len(list.Tools) != 1 || list.Tools[0].Name != "write" {
				t.Fatalf("tools = %+v", list.Tools)
			}
			if result := call(t, cs, "write", "{}"); result.IsError {
				t.Fatalf("tool result = %+v", result)
			}
		})
	}
}

func TestOAuthRejectsTokenPassthrough(t *testing.T) {
	for _, credential := range []string{"Bearer valid", "bEaReR  valid"} {
		t.Run(credential, func(t *testing.T) {
			cfg := oauthConfig(t, route("write", "/write", 204, emptySchema, ackSchema))
			cfg.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
				p, _ := netmanmcp.PrincipalFromContext(r.Context())
				// The comparison uses the verified token even if the hook edits the request.
				r.Header.Del("Authorization")
				return p, credential, nil
			}
			h, err := cfg.Compose(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				t.Error("API handler received a request")
			}))
			must(t, err)
			r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write","arguments":{}}}`))
			r.Header.Set("Authorization", "Bearer valid")
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Accept", "application/json, text/event-stream")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusInternalServerError || w.Body.String() != "Internal Server Error\n" {
				t.Fatalf("response = %d %s", w.Code, w.Body)
			}
		})
	}
}

func TestOAuthMalformedAuthorization(t *testing.T) {
	cfg := oauthConfig(t)
	cfg.OAuth.VerifyToken = func(context.Context, string, string) (netmanmcp.VerifiedToken, error) {
		t.Error("verifier received malformed authorization")
		return netmanmcp.VerifiedToken{}, errors.New("invalid token")
	}
	h, err := cfg.Compose(nil)
	must(t, err)
	for _, values := range [][]string{
		{"Bearer"}, {"bearer "}, {"Bearer\tvalid"}, {"Bearer valid extra"}, {"Bearer ==valid"},
		{"Bearer valid, Bearer other"}, {"Bearer valid", "Bearer other"}, {"Basic Zm9v", "Bearer valid"},
	} {
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		for _, value := range values {
			r.Header.Add("Authorization", value)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		challenges, err := oauthex.ParseWWWAuthenticate(w.Header().Values("WWW-Authenticate"))
		must(t, err)
		if w.Code != http.StatusBadRequest || len(challenges) != 1 ||
			challenges[0].Params["error"] != "invalid_request" ||
			challenges[0].Params["resource_metadata"] != "https://mcp.example.test"+metadataPath {
			t.Errorf("%q: response = %d %v %s", values, w.Code, w.Header(), w.Body)
		}
	}
}

func TestAuthorizationWithoutOAuth(t *testing.T) {
	cfg := config()
	calls := 0
	cfg.Authenticate = func(*http.Request) (netmanmcp.Principal, string, error) {
		calls++
		return netmanmcp.Principal{}, "", errors.New("rejected by application")
	}
	h, err := cfg.Compose(nil)
	must(t, err)
	for _, tc := range []struct {
		values []string
		status int
	}{
		{[]string{"Bearer"}, http.StatusUnauthorized},
		{[]string{"Bearer", "Bearer valid"}, http.StatusBadRequest},
	} {
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		r.Header["Authorization"] = tc.values
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status || strings.Contains(w.Header().Get("WWW-Authenticate"), "invalid_request") || calls != 1 {
			t.Errorf("%q: response = %d %v, authenticate called %d times", tc.values, w.Code, w.Header(), calls)
		}
	}
}

func TestOAuthMetadataRouteConflicts(t *testing.T) {
	cfg := oauthConfig(t)
	for _, tc := range []struct{ pattern, conflict string }{
		{metadataRoot, metadataRoot},
		{metadataPath, metadataPath},
		{"/.well-known/", metadataRoot},
		{"/{first}/{second}", metadataRoot},
		{"/{rest...}", metadataRoot},
		{metadataRoot + "/{rest...}", metadataRoot},
		{metadataRoot + "/public/{name}", metadataPath},
		{"/health", ""},
		{"/.well-known/other", ""},
		{metadataPath + "/elsewhere", ""},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.Handle("PATCH "+tc.pattern, http.NotFoundHandler())
			_, err := cfg.ComposeWithRoutes(netman.Handler(netman.Config{}, mux), tc.pattern)
			if tc.conflict == "" {
				must(t, err)
			} else if err == nil || !strings.Contains(err.Error(), "oauth metadata path "+`"`+tc.conflict+`"`) ||
				!strings.Contains(err.Error(), tc.pattern) {
				t.Fatalf("compose error = %v", err)
			}
		})
	}
	api := http.NewServeMux()
	if _, err := oauthConfig(t, route("metadata", metadataPath, 204, emptySchema, ackSchema)).Compose(api); err == nil {
		t.Fatal("compose accepted a selected route on the metadata path")
	}
	_, err := config().ComposeWithRoutes(api, metadataPath)
	must(t, err)
}

func TestOAuthDoesNotFallBackToAuthenticate(t *testing.T) {
	cfg := oauthConfig(t)
	var calls int
	cfg.Authenticate = func(*http.Request) (netmanmcp.Principal, string, error) {
		calls++
		return netmanmcp.Principal{Actor: "alice", Tenant: "south"}, "", nil
	}
	h, err := cfg.Compose(nil)
	must(t, err)
	for _, tc := range []struct {
		token       string
		code, calls int
	}{{"wrong-audience", http.StatusUnauthorized, 0}, {"valid", http.StatusForbidden, 1}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		h.ServeHTTP(w, r)
		if w.Code != tc.code || calls != tc.calls {
			t.Fatalf("%s = %d, hook calls = %d", tc.token, w.Code, calls)
		}
	}
}
