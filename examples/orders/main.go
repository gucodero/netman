// Command orders exposes an order endpoint over HTTP and MCP.
//
//netman:mcp /mcp
//go:generate go run github.com/gucodero/netman/cmd/netman ./...
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

type OrdersController struct{}

type CreateOrderIn struct {
	Tenant string `path:"tenant"`
	DryRun bool   `query:"dryRun"`
	Body   CreateOrderBody
}

type CreateOrderBody struct {
	// SKU identifies the item whose stock is checked.
	SKU string `json:"sku" validate:"required"`
}

type OrderOut struct {
	ID string `json:"id"`
}

// Create records an order after checking stock for the item.
//
//netman:post /orders/{tenant}
//netman:status 201
//netman:use OrdersGuard
//netman:mcp
func (*OrdersController) Create(_ context.Context, in CreateOrderIn) (OrderOut, error) {
	if in.Body.SKU != "A42" {
		return OrderOut{}, netman.NotFound("item unavailable")
	}
	if in.DryRun {
		return OrderOut{ID: "preview"}, nil
	}
	return OrderOut{ID: "order-1"}, nil
}

type OrdersGuard struct{}

func (*OrdersGuard) Allow(_ context.Context, r *http.Request) error {
	p, _, err := authenticate(r)
	if err != nil {
		return err
	}
	if p.Actor != "buyer" || r.PathValue("tenant") != p.Tenant {
		return netman.Forbidden("order access denied")
	}
	return nil
}
