package main

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gucodero/netman"
	netmanmcp "github.com/gucodero/netman/mcp"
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
	m.Authorize = func(_ context.Context, p netmanmcp.Principal, op netmanmcp.Operation) bool {
		return p.Tenant == "shop" && (op.Name == "orders_review" || (op.Name == "orders_create" && p.Actor == "buyer"))
	}
	if err := m.SetTenantSelectors(create, netmanmcp.TenantSelector{Group: "path", Keys: []string{"tenant"}}); err != nil {
		return err
	}
	if err := m.SetDestructiveHint(create, false); err != nil {
		return err
	}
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
