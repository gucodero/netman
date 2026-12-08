package main

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gucodero/netman"
	netmanmcp "github.com/gucodero/netman/mcp"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

type OrdersMCP struct{}

func NewOrdersMCPSingleton() *OrdersMCP { return &OrdersMCP{} }

// authenticate uses fixed credentials for this example only.
func authenticate(r *http.Request) (netmanmcp.Principal, string, error) {
	value := r.Header.Get("Authorization")
	switch value {
	case "Bearer demo-buyer":
		return netmanmcp.Principal{Actor: "buyer", Tenant: "shop"}, value, nil
	case "Bearer demo-reviewer":
		return netmanmcp.Principal{Actor: "reviewer", Tenant: "shop"}, value, nil
	default:
		return netmanmcp.Principal{}, "", netman.Unauthorized("credentials required")
	}
}

func NetmanMCP(m *netmanmcp.Config, orders *OrdersMCP) error {
	const create = "OrdersControllerCreate"
	m.Authenticate = authenticate
	m.Authorize = authorizeOrders
	if err := m.SetTenantSelectors(create, netmanmcp.TenantSelector{Group: "path", Keys: []string{"tenant"}}); err != nil {
		return err
	}
	if err := m.SetDestructiveHint(create, false); err != nil {
		return err
	}
	if err := registerReviewTool(m, orders); err != nil {
		return err
	}
	if err := registerOrderGuide(m); err != nil {
		return err
	}
	if err := registerItemTemplate(m); err != nil {
		return err
	}
	return registerReviewPrompt(m)
}

func authorizeOrders(_ context.Context, p netmanmcp.Principal, op netmanmcp.Operation) bool {
	if p.Tenant != "shop" {
		return false
	}
	switch op.Kind {
	case "route":
		return op.ID == "OrdersControllerCreate" && p.Actor == "buyer"
	case "tool", "prompt":
		return op.ID == "orders_review"
	case "resource":
		return op.ID == "orders://guide"
	case "resource_template":
		return op.ID == "orders://items/{sku}" &&
			(op.Action == "list" || op.Target == "orders://items/A42")
	default:
		return false
	}
}

func registerReviewTool(m *netmanmcp.Config, orders *OrdersMCP) error {
	return m.AddTool(netmanmcp.Tool{
		Name:         "orders_review",
		Description:  "Check stock and preview an order.",
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"sku":{"type":"string"}},"required":["sku"],"additionalProperties":false}`),
		OutputSchema: json.RawMessage(`{"type":"object","properties":{"available":{"type":"boolean"},"total":{"type":"integer"}},"required":["available","total"]}`),
		Annotations:  netmanmcp.Annotations{ReadOnlyHint: true},
		Authorize: func(_ context.Context, p netmanmcp.Principal, _ netmanmcp.Operation) bool {
			return p.Actor == "buyer" || p.Actor == "reviewer"
		},
		Handler: orders.review,
	})
}

func (*OrdersMCP) review(_ context.Context, _ netmanmcp.Principal, args json.RawMessage) (any, error) {
	var in struct{ SKU string }
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, err
	}
	available, total := in.SKU == "A42", 0
	if available {
		total = 25
	}
	return map[string]any{"available": available, "total": total}, nil
}

func registerOrderGuide(m *netmanmcp.Config) error {
	return m.AddResource(sdk.Resource{
		Name: "orders_guide", URI: "orders://guide", MIMEType: "text/plain",
	}, func(_ context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{
			URI: req.Params.URI, MIMEType: "text/plain",
			Text: "Review stock and total before creating an order.",
		}}}, nil
	})
}

func registerItemTemplate(m *netmanmcp.Config) error {
	return m.AddResourceTemplate(sdk.ResourceTemplate{
		Name: "orders_item", URITemplate: "orders://items/{sku}", MIMEType: "text/plain",
	}, func(_ context.Context, req *sdk.ReadResourceRequest) (*sdk.ReadResourceResult, error) {
		return &sdk.ReadResourceResult{Contents: []*sdk.ResourceContents{{
			URI: req.Params.URI, MIMEType: "text/plain",
			Text: "A42 is in stock.",
		}}}, nil
	})
}

func registerReviewPrompt(m *netmanmcp.Config) error {
	return m.AddPrompt(sdk.Prompt{
		Name:      "orders_review",
		Arguments: []*sdk.PromptArgument{{Name: "sku", Required: true}},
	}, func(_ context.Context, req *sdk.GetPromptRequest) (*sdk.GetPromptResult, error) {
		return &sdk.GetPromptResult{Messages: []*sdk.PromptMessage{{
			Role: "user",
			Content: &sdk.TextContent{Text: "Use orders_review to check stock and total for SKU " +
				req.Params.Arguments["sku"] + " before creating an order."},
		}}}, nil
	})
}
