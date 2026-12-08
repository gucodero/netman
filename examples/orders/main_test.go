package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gucodero/netman"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type ordersTransport struct {
	handler http.Handler
	actor   string
}

func (tr ordersTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer demo-"+tr.actor)
	w := httptest.NewRecorder()
	tr.handler.ServeHTTP(w, r)
	return w.Result(), nil
}

func TestEmbeddedOrders(t *testing.T) {
	if err := newmanStart(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := newmanClose(); err != nil {
			t.Error(err)
		}
	})
	router, err := netmanRouter()
	if err != nil {
		t.Fatal(err)
	}
	handler, err := composeNetmanMCP(netman.Handler(netman.Config{}, router))
	if err != nil {
		t.Fatal(err)
	}
	connect := func(actor string) *sdk.ClientSession {
		t.Helper()
		client := sdk.NewClient(&sdk.Implementation{Name: actor, Version: "1"}, nil)
		session, err := client.Connect(t.Context(), &sdk.StreamableClientTransport{
			Endpoint: "http://orders.example/mcp", DisableStandaloneSSE: true, MaxRetries: -1,
			HTTPClient: &http.Client{Transport: ordersTransport{handler, actor}},
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { session.Close() })
		return session
	}
	tools := func(ctx context.Context, session *sdk.ClientSession) []string {
		t.Helper()
		list, err := session.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, tool := range list.Tools {
			names = append(names, tool.Name)
		}
		slices.Sort(names)
		return names
	}
	buyer, reviewer := connect("buyer"), connect("reviewer")
	if got := tools(t.Context(), buyer); !slices.Equal(got, []string{"orders_create", "orders_review"}) {
		t.Fatalf("buyer tools = %v", got)
	}
	if got := tools(t.Context(), reviewer); !slices.Equal(got, []string{"orders_review"}) {
		t.Fatalf("reviewer tools = %v", got)
	}
	call := func(session *sdk.ClientSession, name, args string) (*sdk.CallToolResult, error) {
		return session.CallTool(t.Context(), &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	}
	const valid = `{"path":{"tenant":"shop"},"query":{"dryRun":false},"body":{"sku":"A42"}}`
	result, err := call(buyer, "orders_create", valid)
	if err != nil || result.IsError {
		t.Fatalf("create: %+v, %v", result, err)
	}
	data, _ := json.Marshal(result.StructuredContent)
	if string(data) != `{"data":{"id":"order-1"}}` {
		t.Fatalf("create result = %s", data)
	}
	for _, denied := range []struct {
		session *sdk.ClientSession
		args    string
	}{{reviewer, valid}, {buyer, `{"path":{"tenant":"other"},"body":{"sku":"A42"}}`}} {
		result, err := call(denied.session, "orders_create", denied.args)
		if err == nil && !result.IsError {
			t.Fatalf("unauthorized create succeeded: %+v", result)
		}
	}
	result, err = call(reviewer, "orders_review", `{"sku":"A42"}`)
	if err != nil || result.IsError {
		t.Fatalf("review: %+v, %v", result, err)
	}
	data, _ = json.Marshal(result.StructuredContent)
	if string(data) != `{"data":{"available":true,"total":25}}` {
		t.Fatalf("review result = %s", data)
	}
	resources, err := reviewer.ListResources(t.Context(), nil)
	if err != nil || len(resources.Resources) != 1 || resources.Resources[0].URI != "orders://shop/status" {
		t.Fatalf("list resources: %+v, %v", resources, err)
	}
	templates, err := reviewer.ListResourceTemplates(t.Context(), nil)
	if err != nil || len(templates.ResourceTemplates) != 1 ||
		templates.ResourceTemplates[0].URITemplate != "orders://shop/stock/{sku}" {
		t.Fatalf("list resource templates: %+v, %v", templates, err)
	}
	for _, resource := range []struct{ uri, mime, text string }{
		{"orders://shop/status", "application/json", `{"open":true}`},
		{"orders://shop/stock/a%252Fb", "text/plain", "Stock for a%2Fb"},
	} {
		got, err := reviewer.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: resource.uri})
		if err != nil || len(got.Contents) != 1 || got.Contents[0].Text != resource.text ||
			got.Contents[0].MIMEType != resource.mime || got.Contents[0].URI != resource.uri {
			t.Fatalf("read %s: %+v, %v", resource.uri, got, err)
		}
	}
	for _, uri := range []string{"orders://shop/stock/a%2Fb", "orders://shop/stock/%2E%2E"} {
		if _, err := reviewer.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: uri}); err == nil {
			t.Fatalf("read %s succeeded", uri)
		}
	}
	prompts, err := reviewer.ListPrompts(t.Context(), nil)
	if err != nil || len(prompts.Prompts) != 1 || prompts.Prompts[0].Name != "orders_summary" ||
		len(prompts.Prompts[0].Arguments) != 2 {
		t.Fatalf("list prompts: %+v, %v", prompts, err)
	}
	prompt, err := reviewer.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "orders_summary", Arguments: map[string]string{"sku": "A42", "tone": ""}})
	if err != nil || len(prompt.Messages) != 1 || prompt.Messages[0].Role != "user" ||
		prompt.Messages[0].Content.(*sdk.TextContent).Text != "Summarize A42 for reviewer at shop. Tone: " {
		t.Fatalf("get prompt: %+v, %v", prompt, err)
	}
	if _, err := reviewer.GetPrompt(t.Context(), &sdk.GetPromptParams{Name: "orders_summary"}); err == nil {
		t.Fatal("get prompt without sku succeeded")
	}
	for _, tc := range []struct{ args, pointer string }{
		{`{"sku":null}`, "#/sku"},
		{`{"sku":"A42","sku":"duplicate"}`, "#/sku"},
		{`{"sku":42}`, "#/sku"},
		{`{"skuu":"A42"}`, "#/skuu"},
	} {
		body := `{"jsonrpc":"2.0","id":22,"method":"prompts/get","params":{"name":"orders_summary","arguments":` + tc.args + `}}`
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer demo-reviewer")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("MCP-Protocol-Version", "2025-11-25")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if !strings.Contains(w.Body.String(), `"code":-32602`) || !strings.Contains(w.Body.String(), `"pointer":"`+tc.pointer+`"`) {
			t.Fatalf("prompt accepted invalid arguments %s: %d %s", tc.args, w.Code, w.Body)
		}
	}
	if result, err := call(reviewer, "orders_review", `{"sku":"A42","extra":false}`); err != nil || !result.IsError ||
		!strings.Contains(result.Content[0].(*sdk.TextContent).Text, `"pointer":"#/extra"`) {
		t.Fatalf("tool with an unknown argument: %+v, %v", result, err)
	}
}
