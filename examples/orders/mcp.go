package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
	netmanmcp "github.com/gucodero/netman/mcp"
)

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

func NetmanMCP(m *netmanmcp.Config) error {
	const create = "OrdersControllerCreate"
	m.Authenticate = authenticate
	m.Authorize = func(_ context.Context, p netmanmcp.Principal, op netmanmcp.Operation) bool {
		return p.Tenant == "shop" && (op.Kind != "route" || op.ID == create && p.Actor == "buyer")
	}
	if err := m.SetTenantSelectors(create, netmanmcp.TenantSelector{Group: "path", Keys: []string{"tenant"}}); err != nil {
		return err
	}
	return m.SetDestructiveHint(create, false)
}
