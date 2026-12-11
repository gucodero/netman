package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	emptySchema = `{"type":"object","additionalProperties":false}`
	ackSchema   = `{"type":"object","properties":{"status":{"const":204}},"required":["status"]}`
	dataSchema  = `{"type":"object","properties":{"data":{"type":"array","items":{"type":"string"}}},"required":["data"]}`
)

func config(routes ...netmanmcp.Route) *netmanmcp.Config {
	cfg := netmanmcp.NewConfig("/mcp", routes...)
	cfg.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
		switch r.Header.Get("Authorization") {
		case "Bearer alice":
			return netmanmcp.Principal{Actor: "alice", Tenant: "north"}, r.Header.Get("Authorization"), nil
		case "Bearer bob":
			return netmanmcp.Principal{Actor: "bob", Tenant: "south"}, r.Header.Get("Authorization"), nil
		}
		return netmanmcp.Principal{}, "", errors.New("invalid credential")
	}
	cfg.Authorize = func(context.Context, netmanmcp.Principal, netmanmcp.Operation) bool { return true }
	return cfg
}

func route(name, pattern string, status int, input, output string) netmanmcp.Route {
	return netmanmcp.Route{RouteID: name + "ID", Name: name, Method: http.MethodPost, Pattern: pattern, Status: status,
		InputSchema: json.RawMessage(input), OutputSchema: json.RawMessage(output)}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func connect(t *testing.T, cfg *netmanmcp.Config, api http.Handler, actor string) *sdk.ClientSession {
	t.Helper()
	clientTransport, serverTransport := sdk.NewInMemoryTransports()
	tenant := "north"
	if actor == "bob" {
		tenant = "south"
	}
	ss, err := cfg.Connect(t.Context(), api, serverTransport, netmanmcp.Principal{Actor: actor, Tenant: tenant})
	must(t, err)
	t.Cleanup(func() { ss.Close() })
	return connectClient(t, clientTransport)
}

func connectClient(t *testing.T, transport sdk.Transport) *sdk.ClientSession {
	t.Helper()
	client := sdk.NewClient(&sdk.Implementation{Name: "runtime-test", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), transport, nil)
	must(t, err)
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *sdk.ClientSession, name, args string) *sdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	must(t, err)
	return res
}

func denied(t *testing.T, cs *sdk.ClientSession, name, args string) string {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	var wire *jsonrpc.Error
	if res != nil || !errors.As(err, &wire) || wire.Code != jsonrpc.CodeInvalidParams {
		t.Fatalf("call %s = %+v, %v", name, res, err)
	}
	return wire.Message
}

func toolFailure(t *testing.T, res *sdk.CallToolResult, code string) netmanmcp.Failure {
	t.Helper()
	if !res.IsError || res.StructuredContent != nil || len(res.Content) != 1 {
		t.Fatalf("expected an unstructured tool error, got %+v", res)
	}
	text, ok := res.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("content = %T", res.Content[0])
	}
	var f netmanmcp.Failure
	must(t, json.Unmarshal([]byte(text.Text), &f))
	if f.Code != code {
		t.Fatalf("failure = %+v, want %s", f, code)
	}
	return f
}

func TestActorCatalogAndRevocation(t *testing.T) {
	var reached atomic.Int32
	var revoked atomic.Bool
	a := route("alpha", "/a", 204, emptySchema, ackSchema)
	b := route("beta", "/b", 204, emptySchema, ackSchema)
	c := route("charlie", "/c", 204, emptySchema, ackSchema)
	d := route("discard", "/d", 204, emptySchema, ackSchema)
	cfg := config(a, b, c, d)
	cfg.Limits.PageSize = 1
	cfg.Authorize = func(_ context.Context, p netmanmcp.Principal, op netmanmcp.Operation) bool {
		switch op.ID {
		case a.RouteID:
			return p.Actor != "bob" && !revoked.Load()
		case b.RouteID, "help", "more", "test://private", "test://second", "test://templates/{id}", "test://more/{id}":
			return p.Actor != "bob"
		default:
			return true
		}
	}
	must(t, cfg.Rename(b.RouteID, "bravo"))
	must(t, cfg.Describe(b.RouteID, "Public description"))
	must(t, cfg.SetDestructiveHint(b.RouteID, false))
	must(t, cfg.Rename(d.RouteID, "renamed"))
	if err := cfg.Remove("renamed"); err == nil {
		t.Fatal("Remove accepted a public name without a matching ID")
	}
	must(t, cfg.Remove("dis*"))
	if err := cfg.Remove(d.RouteID); err == nil {
		t.Fatal("Remove accepted an already removed route")
	}
	must(t, cfg.AddTool(netmanmcp.Tool{
		Name: "review", InputSchema: json.RawMessage(emptySchema), OutputSchema: json.RawMessage(ackSchema),
		Authorize: func(_ context.Context, p netmanmcp.Principal, _ netmanmcp.Operation) bool { return p.Actor != "bob" },
		Handler: func(context.Context, netmanmcp.Principal, json.RawMessage) (any, error) {
			reached.Add(1)
			return map[string]int{"status": 204}, nil
		},
	}))
	must(t, cfg.AddPrompt(sdk.Prompt{Name: "help", Arguments: []*sdk.PromptArgument{{Name: "required", Required: true}}},
		func(context.Context, *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
			reached.Add(1)
			return &sdk.GetPromptResult{}, nil
		}))
	read := func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		reached.Add(1)
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{Text: "private"}}}, nil
	}
	must(t, cfg.AddPrompt(sdk.Prompt{Name: "more"},
		func(context.Context, *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
			reached.Add(1)
			return &sdk.GetPromptResult{}, nil
		}))
	must(t, cfg.AddResource(sdk.Resource{Name: "second", URI: "test://second"}, read))
	must(t, cfg.AddResourceTemplate(sdk.ResourceTemplate{Name: "more", URITemplate: "test://more/{id}"}, read))
	must(t, cfg.AddResource(sdk.Resource{Name: "private", URI: "test://private"}, read))
	must(t, cfg.AddResourceTemplate(sdk.ResourceTemplate{Name: "template", URITemplate: "test://templates/{id}"}, read))

	mux := http.NewServeMux()
	for _, r := range []netmanmcp.Route{a, b, c, d} {
		mux.HandleFunc(r.Method+" "+r.Pattern, func(w http.ResponseWriter, r *http.Request) {
			reached.Add(1)
			w.WriteHeader(http.StatusNoContent)
		})
	}
	baseAuth := cfg.Authenticate
	cfg.Authenticate = func(r *http.Request) (netmanmcp.Principal, string, error) {
		switch r.Header.Get("Authorization") {
		case "Bearer same-view":
			return netmanmcp.Principal{Actor: "carol", Tenant: "north"}, "", nil
		case "Bearer other-tenant":
			return netmanmcp.Principal{Actor: "alice", Tenant: "west"}, "", nil
		default:
			return baseAuth(r)
		}
	}
	h, err := cfg.Compose(netman.Handler(netman.Config{}, mux))
	must(t, err)
	alice := connectHTTP(t, h, "alice")
	bob := connectHTTP(t, h, "bob")

	var names []string
	for item, err := range alice.Tools(t.Context(), nil) {
		must(t, err)
		names = append(names, item.Name)
		if item.Name == "bravo" && (item.Description != "Public description" ||
			item.Annotations.DestructiveHint == nil || *item.Annotations.DestructiveHint) {
			t.Fatalf("overrides = %+v (%+v)", item, item.Annotations)
		}
	}
	if !slices.Equal(names, []string{"alpha", "bravo", "charlie", "review"}) {
		t.Fatalf("alice sees %v", names)
	}
	bobPage, err := bob.ListTools(t.Context(), nil)
	must(t, err)
	if len(bobPage.Tools) != 1 || bobPage.Tools[0].Name != "charlie" || bobPage.NextCursor != "" {
		t.Fatalf("bob page = %+v", bobPage)
	}
	first, err := alice.ListTools(t.Context(), nil)
	must(t, err)
	if first.NextCursor == "" || first.CacheScope != "private" {
		t.Fatalf("first page = %+v", first)
	}
	params := &sdk.ListToolsParams{Cursor: first.NextCursor}
	continuation, err := alice.ListTools(t.Context(), params)
	must(t, err)
	if len(continuation.Tools) != 1 || continuation.Tools[0].Name != "bravo" {
		t.Fatalf("continuation = %+v", continuation)
	}
	for _, credential := range []string{"same-view", "other-tenant"} {
		other := connectHTTP(t, h, credential)
		page, err := other.ListTools(t.Context(), nil)
		must(t, err)
		if len(page.Tools) != 1 || page.Tools[0].Name != first.Tools[0].Name || page.NextCursor == "" {
			t.Fatalf("expected matching first page for %s, got %+v", credential, page)
		}
		var otherNames []string
		for tool, err := range other.Tools(t.Context(), nil) {
			must(t, err)
			otherNames = append(otherNames, tool.Name)
		}
		if !slices.Equal(otherNames, names) {
			t.Fatalf("expected matching view for %s, got %v", credential, otherNames)
		}
		if _, err := other.ListTools(t.Context(), params); err == nil {
			t.Fatalf("cursor was accepted for %s", credential)
		}
	}

	unknown := denied(t, bob, "unknown", "{}")
	for _, name := range []string{"alpha", "bravo", "review", "beta", "discard"} {
		if got := denied(t, bob, name, `{"bad":1}`); got != unknown {
			t.Fatalf("hidden tool %s differs from unknown: %s", name, got)
		}
	}
	revoked.Store(true)
	if _, err := alice.ListTools(t.Context(), &sdk.ListToolsParams{Cursor: first.NextCursor}); err == nil {
		t.Fatal("cursor from a stale authorized view was accepted")
	}
	if got := denied(t, alice, "alpha", "{}"); got != unknown {
		t.Fatal("revoked tool differs from unknown")
	}
	prompts, err := bob.ListPrompts(t.Context(), nil)
	must(t, err)
	resources, err := bob.ListResources(t.Context(), nil)
	must(t, err)
	templates, err := bob.ListResourceTemplates(t.Context(), nil)
	must(t, err)
	if len(prompts.Prompts)+len(resources.Resources)+len(templates.ResourceTemplates) != 0 {
		t.Fatal("extension catalog revealed hidden entries")
	}
	for _, uri := range []string{"test://private", "test://templates/1"} {
		if _, err := bob.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: uri}); err == nil {
			t.Fatalf("read %s succeeded", uri)
		}
	}
	if _, err := bob.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "help"}); err == nil {
		t.Fatal("hidden prompt succeeded")
	}
	if n := reached.Load(); n != 0 {
		t.Fatalf("denied operations reached %d handlers", n)
	}
	promptPage, err := alice.ListPrompts(t.Context(), nil)
	must(t, err)
	if len(promptPage.Prompts) != 1 || promptPage.Prompts[0].Name != "help" || promptPage.NextCursor == "" {
		t.Fatalf("prompts = %+v", promptPage)
	}
	promptPage, err = alice.ListPrompts(t.Context(), &sdk.ListPromptsParams{Cursor: promptPage.NextCursor})
	must(t, err)
	if len(promptPage.Prompts) != 1 || promptPage.Prompts[0].Name != "more" || promptPage.NextCursor != "" {
		t.Fatalf("prompt continuation = %+v", promptPage)
	}
	resourcePage, err := alice.ListResources(t.Context(), nil)
	must(t, err)
	if len(resourcePage.Resources) != 1 || resourcePage.Resources[0].URI != "test://private" || resourcePage.NextCursor == "" {
		t.Fatalf("resources = %+v", resourcePage)
	}
	resourcePage, err = alice.ListResources(t.Context(), &sdk.ListResourcesParams{Cursor: resourcePage.NextCursor})
	must(t, err)
	if len(resourcePage.Resources) != 1 || resourcePage.Resources[0].URI != "test://second" || resourcePage.NextCursor != "" {
		t.Fatalf("resource continuation = %+v", resourcePage)
	}
	templatePage, err := alice.ListResourceTemplates(t.Context(), nil)
	must(t, err)
	if len(templatePage.ResourceTemplates) != 1 || templatePage.ResourceTemplates[0].Name != "more" || templatePage.NextCursor == "" {
		t.Fatalf("templates = %+v", templatePage)
	}
	templatePage, err = alice.ListResourceTemplates(t.Context(), &sdk.ListResourceTemplatesParams{Cursor: templatePage.NextCursor})
	must(t, err)
	if len(templatePage.ResourceTemplates) != 1 || templatePage.ResourceTemplates[0].Name != "template" || templatePage.NextCursor != "" {
		t.Fatalf("template continuation = %+v", templatePage)
	}
	_, err = alice.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "help", Arguments: map[string]string{"required": "yes"}})
	must(t, err)
	for _, uri := range []string{"test://second", "test://templates/1"} {
		result, err := alice.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: uri})
		must(t, err)
		if len(result.Contents) != 1 || result.Contents[0].Text != "private" {
			t.Fatalf("read %s = %+v", uri, result)
		}
	}
	if n := reached.Load(); n != 3 {
		t.Fatalf("allowed extensions reached %d handlers", n)
	}
	if res := call(t, alice, "review", "{}"); res.IsError {
		t.Fatalf("composed result = %+v", res)
	}
}

func TestRouteResultsAndBindings(t *testing.T) {
	r := route("orders", "/orders/{tenant}", 200, `{
		"type":"object","properties":{
			"path":{"type":"object","properties":{"tenant":{"type":"string"}},"required":["tenant"]},
			"query":{"type":"object","properties":{"dryRun":{"type":"boolean"},"n":{"type":"integer"},"s":{"type":"string"},"tenant":{"type":"string"}}},
			"headers":{"type":"object","properties":{"marker":{"type":"array","items":{"type":"string"}}}},
			"body":{"type":"object","properties":{"tenant":{"type":"string"}},"required":["tenant"]}
		},"required":["path","query","body"]}`, dataSchema)
	r.Bindings = netmanmcp.Bindings{Path: map[string]string{"tenant": "tenant"},
		Query:   map[string]string{"dryRun": "dryRun", "n": "n", "s": "s", "tenant": "tenant"},
		Headers: map[string]string{"marker": "X-Item"}, Body: "json"}
	r.TenantSelectors = []netmanmcp.TenantSelector{
		{Group: "path", Keys: []string{"tenant"}}, {Group: "query", Keys: []string{"tenant"}}, {Group: "body", Keys: []string{"tenant"}},
	}
	cfg := config(r, route("ack", "/ack", 204, emptySchema, ackSchema),
		route("bad", "/bad", 200, emptySchema, dataSchema),
		route("limited", "/limited", 200, emptySchema, dataSchema),
		route("duplicated", "/duplicated", 200, emptySchema, dataSchema),
		route("problem", "/problem", 200, emptySchema, dataSchema))
	cfg.Limits.MaxOutputBytes = 1024
	cfg.MapProblem = func(_ context.Context, op netmanmcp.Operation, _ netman.Problem, f netmanmcp.Failure) netmanmcp.Failure {
		if op.Name == "problem" {
			f.Recovery.Suggestion = "Wait before retrying."
		}
		return f
	}
	mux := http.NewServeMux()
	var globals, handlers atomic.Int32
	mux.HandleFunc("POST /orders/{tenant}", func(w http.ResponseWriter, req *http.Request) {
		handlers.Add(1)
		p, ok := netmanmcp.PrincipalFromContext(req.Context())
		if !ok || p.Tenant != "north" || req.PathValue("tenant") != "north" {
			t.Error("verified tenant was not dispatched")
		}
		var b struct{ Tenant string }
		if err := netman.DecodeJSON(req, &b); err != nil || b.Tenant != p.Tenant {
			t.Errorf("body tenant = %q, %v", b.Tenant, err)
		}
		if req.URL.Query().Has("dryRun") {
			if req.URL.RawQuery != "dryRun=false&n=0&s=&tenant=north" ||
				!slices.Equal(req.Header.Values("X-Item"), []string{"a", "b"}) {
				t.Errorf("explicit values lost: %s, %v", req.URL.RawQuery, req.Header)
			}
		} else if req.URL.RawQuery != "tenant=north" || len(req.Header.Values("X-Item")) != 0 {
			t.Errorf("omitted values were synthesized: %s, %v", req.URL.RawQuery, req.Header)
		}
		netman.Respond(w, req, 200, []string{"one", "two"})
	})
	mux.HandleFunc("POST /orders/special", func(w http.ResponseWriter, r *http.Request) {
		t.Error("synthetic request entered a different registered route")
	})
	mux.HandleFunc("POST /ack", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("POST /bad", func(w http.ResponseWriter, r *http.Request) { netman.Respond(w, r, 200, []int{1}) })
	mux.HandleFunc("POST /limited", func(w http.ResponseWriter, r *http.Request) {
		netman.Respond(w, r, 200, []string{strings.Repeat("x", 1024)})
	})
	mux.HandleFunc("POST /duplicated", func(w http.ResponseWriter, r *http.Request) {
		netman.Respond(w, r, 200, []string{strings.Repeat("x", 700)})
	})
	var returnProblem atomic.Bool
	mux.HandleFunc("POST /problem", func(w http.ResponseWriter, r *http.Request) {
		if !returnProblem.Load() {
			netman.Respond(w, r, 200, []string{"ok"})
			return
		}
		w.Header().Set("Retry-After", "12")
		netman.WriteError(w, r, netman.TooManyRequests("try later").WithCause(errors.New("private cause")))
	})
	global := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			globals.Add(1)
			next.ServeHTTP(w, r)
		})
	}
	alice := connect(t, cfg, netman.Handler(netman.Config{Middlewares: []netman.Middleware{global}}, mux), "alice")
	explicit := `{"path":{"tenant":"north"},"query":{"dryRun":false,"n":0,"s":"","tenant":"north"},"headers":{"marker":["a","b"]},"body":{"tenant":"north"}}`
	absent := `{"path":{"tenant":"north"},"query":{"tenant":"north"},"body":{"tenant":"north"}}`
	for _, args := range []string{explicit, absent} {
		res := call(t, alice, "orders", args)
		if res.IsError || fmt.Sprint(res.StructuredContent) != "map[data:[one two]]" {
			t.Fatalf("array result = %+v %v", res, res.Content[0].(*sdk.TextContent).Text)
		}
	}
	otherTenant := []string{
		strings.Replace(absent, "north", "south", 1),
		strings.Replace(absent, `"query":{"tenant":"north"}`, `"query":{"tenant":"south"}`, 1),
		strings.Replace(absent, `"body":{"tenant":"north"}`, `"body":{"tenant":"south"}`, 1),
		strings.Replace(absent, `"body":{"tenant":"north"}`, `"body":{"tenant":"north","Tenant":"south"}`, 1),
	}
	for _, args := range otherTenant {
		denied(t, alice, "orders", args)
	}
	if globals.Load() != 2 || handlers.Load() != 2 {
		t.Fatalf("global=%d route=%d", globals.Load(), handlers.Load())
	}
	if res := call(t, alice, "ack", "{}"); res.IsError || fmt.Sprint(res.StructuredContent) != "map[status:204]" {
		t.Fatalf("ack = %+v", res)
	}
	toolFailure(t, call(t, alice, "bad", "{}"), "invalid_output")
	for _, name := range []string{"limited", "duplicated"} {
		toolFailure(t, call(t, alice, name, "{}"), "output_too_large")
	}
	// Consume results using the success schema advertised by the server.
	var check *jsonschema.Schema
	for tool, err := range alice.Tools(t.Context(), nil) {
		must(t, err)
		if tool.Name == "problem" {
			raw, err := json.Marshal(tool.OutputSchema)
			must(t, err)
			schema, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
			must(t, err)
			compiler := jsonschema.NewCompiler()
			must(t, compiler.AddResource("success.json", schema))
			check, err = compiler.Compile("success.json")
			must(t, err)
		}
	}
	if check == nil {
		t.Fatal("client did not list the problem tool")
	}
	consume := func() *sdk.CallToolResult {
		res := call(t, alice, "problem", "{}")
		if !res.IsError {
			must(t, check.Validate(res.StructuredContent))
		}
		return res
	}
	if res := consume(); res.IsError {
		t.Fatalf("expected a schema-valid success, got %+v", res)
	}
	returnProblem.Store(true)
	f := toolFailure(t, consume(), "http_429")
	if f.Message != "try later" || f.Recovery == nil || f.Recovery.RetryAfter != float64(12) ||
		f.Recovery.Suggestion != "Wait before retrying." {
		t.Fatalf("problem = %+v / %+v", f, f.Recovery)
	}
}

func TestSyntheticRouteCannotSelectAnotherHandler(t *testing.T) {
	r := route("order", "/orders/{id}", 204, `{"type":"object","properties":{"path":{"type":"object","properties":{"id":{"type":"string"}}}}}`, ackSchema)
	r.Bindings.Path = map[string]string{"id": "id"}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders/{id}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mux.HandleFunc("POST /orders/admin", func(w http.ResponseWriter, r *http.Request) { t.Error("shadow route was invoked") })
	api := netman.Handler(netman.Config{}, mux)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/orders/admin", nil)
	api.ServeHTTP(w, dispatch.ForRoute(req, "POST /orders/{id}"))
	if w.Code != http.StatusInternalServerError || w.Body.String() != "Internal Server Error\n" {
		t.Fatalf("dispatch mismatch = %d %q", w.Code, w.Body.String())
	}
	cs := connect(t, config(r), api, "alice")
	toolFailure(t, call(t, cs, "order", `{"path":{"id":"admin"}}`), "internal_error")
	if res := call(t, cs, "order", `{"path":{"id":"ordinary"}}`); res.IsError {
		t.Fatalf("ordinary route = %+v", res)
	}
}

func TestConcurrencyAndDeadline(t *testing.T) {
	cfg := config()
	cfg.Limits = netmanmcp.Limits{MaxConcurrent: 1, Timeout: time.Second}
	started := make(chan struct{})
	ended := make(chan error, 1)
	must(t, cfg.AddTool(netmanmcp.Tool{
		Name: "wait", InputSchema: json.RawMessage(emptySchema), OutputSchema: json.RawMessage(ackSchema),
		Authorize: cfg.Authorize,
		Handler: func(ctx context.Context, _ netmanmcp.Principal, _ json.RawMessage) (any, error) {
			close(started)
			<-ctx.Done()
			ended <- ctx.Err()
			return nil, ctx.Err()
		},
	}))
	h, err := cfg.Compose(nil)
	must(t, err)
	alice, bob := connectHTTP(t, h, "alice"), connectHTTP(t, h, "bob")
	done := make(chan *sdk.CallToolResult, 1)
	go func() {
		res, _ := alice.CallTool(t.Context(), &sdk.CallToolParams{Name: "wait"})
		done <- res
	}()
	select {
	case <-started:
	case <-t.Context().Done():
		t.Fatal("call never started")
	}
	f := toolFailure(t, call(t, bob, "wait", "{}"), "busy")
	if f.Recovery == nil || f.Recovery.RetryAfter != float64(1) {
		t.Fatalf("busy recovery = %+v", f.Recovery)
	}
	res := <-done
	if res == nil {
		t.Fatal("call returned a protocol error")
	}
	toolFailure(t, res, "deadline_exceeded")
	if err := <-ended; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired context = %v", err)
	}
}

func TestHTTPPolicyWithoutListener(t *testing.T) {
	cfg := config()
	cfg.Limits.MaxRequestBodyBytes = 128
	h, err := cfg.Compose(nil)
	must(t, err)
	for _, test := range []struct {
		name, token, origin, body string
		want                      int
	}{
		{"unauthenticated", "", "", "{}", 401},
		{"cross origin", "alice", "https://elsewhere.test", "{}", 403},
		{"batch", "alice", "", " \n[{\"jsonrpc\":\"2.0\",\"method\":\"ping\",\"id\":1}]", 400},
		{"body limit", "alice", "", strings.Repeat(" ", 129), 413},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://example.test/mcp", strings.NewReader(test.body))
			r.ContentLength = -1
			if test.token != "" {
				r.Header.Set("Authorization", "Bearer "+test.token)
			}
			if test.origin != "" {
				r.Header.Set("Origin", test.origin)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != test.want || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("HTTP = %d %v", w.Code, w.Header())
			}
			if test.want == 401 && w.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatal("missing authentication challenge")
			}
		})
	}
}

func TestHTTPProtocolVersionMismatch(t *testing.T) {
	h, err := config().Compose(nil)
	must(t, err)
	req := httptest.NewRequest("POST", "http://example.test/mcp", strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"ping","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2025-11-25"}}}`))
	req.Header.Set("Authorization", "Bearer alice")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "ping")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), "does not match") && !strings.Contains(w.Body.String(), "mismatch") {
		t.Fatalf("version mismatch = %d %s", w.Code, w.Body.String())
	}
}

func TestRegistrationRejectsAmbiguousBindings(t *testing.T) {
	r := route("orders", "/orders", 204, emptySchema, ackSchema)
	api := netman.Handler(netman.Config{}, http.NewServeMux())
	for _, name := range []string{"Authorization", "cOoKiE", "Host", "X-api-KEY", "X-tENANT"} {
		r.Bindings.Headers = map[string]string{"identity": name}
		cfg := config(r)
		cfg.ReservedHeaders = []string{"x-api-key", "X-Tenant"}
		if _, err := cfg.Compose(api); err == nil {
			t.Errorf("accepted %s as a functional header", name)
		}
	}
	r.Bindings.Headers = nil
	r.Bindings.Query = map[string]string{"tenant": "tenant", "alias": "tenant"}
	if _, err := config(r).Compose(api); err == nil {
		t.Error("accepted two arguments bound to the same tenant selector")
	}
	r.Bindings.Query = nil
	other := r
	other.RouteID = "other"
	if _, err := config(r, other).Compose(api); err == nil {
		t.Error("accepted duplicate tool names")
	}
	cfg := config(r)
	cfg.Authenticate = nil
	if _, err := cfg.Compose(api); err == nil {
		t.Error("accepted an installation without authentication")
	}
}

func TestLateAuthorizationDoesNotDispatch(t *testing.T) {
	for _, kind := range []string{"route", "composed", "prompt", "resource", "template"} {
		t.Run(kind, func(t *testing.T) {
			cfg := config()
			if kind == "route" {
				cfg = config(route("route", "/work", 204, emptySchema, ackSchema))
			}
			cfg.Limits.Timeout = 25 * time.Millisecond
			var policyCalls, invoked atomic.Int32
			late := func(ctx context.Context, _ netmanmcp.Principal, _ netmanmcp.Operation) bool {
				policyCalls.Add(1)
				<-ctx.Done()
				return true
			}
			cfg.Authorize = late
			mux := http.NewServeMux()
			switch kind {
			case "route":
				mux.HandleFunc("POST /work", func(w http.ResponseWriter, _ *http.Request) {
					invoked.Add(1)
					w.WriteHeader(204)
				})
			case "composed":
				cfg.Authorize = func(context.Context, netmanmcp.Principal, netmanmcp.Operation) bool { return true }
				must(t, cfg.AddTool(netmanmcp.Tool{
					Name: "composed", InputSchema: json.RawMessage(emptySchema), OutputSchema: json.RawMessage(ackSchema),
					Authorize: late,
					Handler: func(context.Context, netmanmcp.Principal, json.RawMessage) (any, error) {
						invoked.Add(1)
						return map[string]int{"status": 204}, nil
					},
				}))
			case "prompt":
				must(t, cfg.AddPrompt(sdk.Prompt{Name: "help"}, func(context.Context, *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
					invoked.Add(1)
					return &sdk.GetPromptResult{}, nil
				}))
			case "resource", "template":
				read := func(context.Context, *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
					invoked.Add(1)
					return &sdk.ReadResourceResult{}, nil
				}
				if kind == "resource" {
					must(t, cfg.AddResource(sdk.Resource{URI: "test://work/1"}, read))
				} else {
					must(t, cfg.AddResourceTemplate(sdk.ResourceTemplate{URITemplate: "test://work/{id}"}, read))
				}
			}
			cs := connect(t, cfg, netman.Handler(netman.Config{}, mux), "alice")
			var err error
			switch kind {
			case "route", "composed":
				toolFailure(t, call(t, cs, kind, "{}"), "deadline_exceeded")
			case "prompt":
				_, err = cs.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "help"})
			case "resource", "template":
				_, err = cs.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "test://work/1"})
			}
			if kind == "prompt" || kind == "resource" || kind == "template" {
				var wire *jsonrpc.Error
				if !errors.As(err, &wire) || wire.Message != "operation timed out" {
					t.Fatalf("expected timeout, got %v", err)
				}
			}
			if n := policyCalls.Load(); n != 1 {
				t.Fatalf("late policy ran %d times", n)
			}
			if n := invoked.Load(); n != 0 {
				t.Fatalf("expired operation reached its handler %d times", n)
			}
		})
	}
}

func TestExactNumericOutput(t *testing.T) {
	const outputSchema = `{"type":"object","properties":{"data":{"type":"integer","maximum":9007199254740993}},"required":["data"]}`
	r := route("number", "/number", 200, emptySchema, outputSchema)
	tests := []struct {
		number string
		valid  bool
	}{
		{"1.00000000000000000001", false},
		{"1.00000000000000000000", true},
		{"9007199254740993", true},
		{"9007199254740994", false},
	}
	for _, test := range tests {
		t.Run(test.number, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("POST /number", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, test.number)
			})
			cs := connect(t, config(r), netman.Handler(netman.Config{}, mux), "alice")
			res := call(t, cs, "number", "{}")
			if !test.valid {
				toolFailure(t, res, "invalid_output")
				return
			}
			if res.IsError || len(res.Content) != 1 || res.Content[0].(*sdk.TextContent).Text != `{"data":`+test.number+`}` {
				t.Fatalf("unexpected number result: %+v", res)
			}
		})
	}
}

func TestGlobalMiddlewareDeadlineDoesNotDispatch(t *testing.T) {
	cfg := config(route("work", "/work", 204, emptySchema, ackSchema))
	cfg.Limits.Timeout = time.Second
	var waited, invoked atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /work", func(w http.ResponseWriter, _ *http.Request) {
		invoked.Store(true)
		w.WriteHeader(204)
	})
	wait := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
			waited.Store(true)
			next.ServeHTTP(w, r)
		})
	}
	cs := connect(t, cfg, netman.Handler(netman.Config{Middlewares: []netman.Middleware{wait}}, mux), "alice")
	toolFailure(t, call(t, cs, "work", "{}"), "deadline_exceeded")
	if !waited.Load() || invoked.Load() {
		t.Fatalf("middleware waited = %t, route invoked = %t", waited.Load(), invoked.Load())
	}
}

func TestNumberBeyondFloat64(t *testing.T) {
	const schema = `{"type":"object","properties":{"value":{"type":"integer","maximum":1e309}},"required":["value"]}`
	cfg := config()
	must(t, cfg.AddTool(netmanmcp.Tool{
		Name: "number", InputSchema: json.RawMessage(schema), OutputSchema: json.RawMessage(schema),
		Authorize: cfg.Authorize,
		Handler: func(_ context.Context, _ netmanmcp.Principal, args json.RawMessage) (any, error) {
			return args, nil
		},
	}))
	cs := connect(t, cfg, nil, "alice")
	const args = `{"value":1e309}`
	res := call(t, cs, "number", args)
	if res.IsError || len(res.Content) != 1 || res.Content[0].(*sdk.TextContent).Text != args {
		t.Fatalf("unexpected number result: %+v", res)
	}
	toolFailure(t, call(t, cs, "number", `{"value":1.00000000000000000001e309}`), "invalid_arguments")
}

func TestComposedToolRequiredSchemas(t *testing.T) {
	for _, field := range []string{"input", "output"} {
		t.Run(field, func(t *testing.T) {
			c := config()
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
