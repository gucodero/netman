package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gucodero/netman"
	netmanmcp "github.com/gucodero/netman/mcp"
)

func ExampleConfig_Compose() {
	// Application authentication verifies the bearer credential and returns
	// its actor, tenant and verified Authorization value. Application policy is evaluated on every use.
	configure := func(authenticate func(*http.Request) (netmanmcp.Principal, string, error),
		authorize netmanmcp.Authorizer) func(http.Handler) (http.Handler, error) {
		return func(api http.Handler) (http.Handler, error) {
			cfg := netmanmcp.NewConfig("/mcp", netmanmcp.Route{
				RouteID: "OrdersControllerCreate", Name: "orders_create",
				Description: "Record an order after checking stock.",
				Method:      http.MethodPost, Pattern: "/orders/{tenant}", Status: http.StatusCreated,
				Bindings: netmanmcp.Bindings{
					Path: map[string]string{"tenant": "tenant"}, Query: map[string]string{"dryRun": "dryRun"}, Body: "json",
				},
				TenantSelectors: []netmanmcp.TenantSelector{{Group: "path", Keys: []string{"tenant"}}},
				InputSchema: json.RawMessage(`{
					"type":"object","additionalProperties":false,
					"properties":{
						"path":{"type":"object","properties":{"tenant":{"type":"string"}},"required":["tenant"],"additionalProperties":false},
						"query":{"type":"object","properties":{"dryRun":{"type":"boolean"}},"additionalProperties":false},
						"body":{"type":"object","properties":{"sku":{"type":"string"}},"required":["sku"],"additionalProperties":false}
					},"required":["path","body"]
				}`),
				OutputSchema: json.RawMessage(`{"type":"object","properties":{"data":{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}},"required":["data"]}`),
			})
			cfg.Authenticate = authenticate
			cfg.Authorize = authorize
			if err := cfg.SetDestructiveHint("OrdersControllerCreate", false); err != nil {
				return nil, err
			}
			return cfg.Compose(api)
		}
	}
	// Generated startup can assign the returned function to App.Compose.
	// For manual mounting, wrap the mux with netman.Handler before composing.
	var app netman.App
	app.Compose = configure(func(r *http.Request) (netmanmcp.Principal, string, error) {
		// Replace this callback with the service authenticator.
		return netmanmcp.Principal{}, "", netman.Unauthorized("credentials required")
	}, func(_ context.Context, _ netmanmcp.Principal, _ netmanmcp.Operation) bool {
		// Replace this callback with the service policy.
		return false
	})
}
