package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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
	if string(data) != `{"available":true,"total":25}` {
		t.Fatalf("review result = %s", data)
	}
	resources, err := reviewer.ListResources(t.Context(), nil)
	if err != nil || len(resources.Resources) != 1 || resources.Resources[0].URI != "orders://guide" {
		t.Fatalf("list resources: %+v, %v", resources, err)
	}
	templates, err := reviewer.ListResourceTemplates(t.Context(), nil)
	if err != nil || len(templates.ResourceTemplates) != 1 || templates.ResourceTemplates[0].URITemplate != "orders://items/{sku}" {
		t.Fatalf("list resource templates: %+v, %v", templates, err)
	}
	for uri, want := range map[string]string{
		"orders://guide":     "Review stock and total before creating an order.",
		"orders://items/A42": "A42 is in stock.",
	} {
		resource, err := reviewer.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: uri})
		if err != nil || len(resource.Contents) != 1 || resource.Contents[0].URI != uri || resource.Contents[0].Text != want {
			t.Fatalf("read %s: %+v, %v", uri, resource, err)
		}
	}
	if _, err := reviewer.ReadResource(t.Context(), &sdk.ReadResourceParams{URI: "orders://items/B99"}); err == nil {
		t.Fatal("read succeeded for an unauthorized item")
	}
	prompts, err := reviewer.ListPrompts(t.Context(), nil)
	if err != nil || len(prompts.Prompts) != 1 || prompts.Prompts[0].Name != "orders_review" {
		t.Fatalf("list prompts: %+v, %v", prompts, err)
	}
	prompt, err := reviewer.GetPrompt(t.Context(), &sdk.GetPromptParams{
		Name: "orders_review", Arguments: map[string]string{"sku": "A42"},
	})
	if err != nil || len(prompt.Messages) != 1 {
		t.Fatalf("get prompt: %+v, %v", prompt, err)
	}
	message, ok := prompt.Messages[0].Content.(*sdk.TextContent)
	if !ok || prompt.Messages[0].Role != "user" || message.Text != "Use orders_review to check stock and total for SKU A42 before creating an order." {
		t.Fatalf("prompt message: %+v", prompt.Messages[0])
	}
}
