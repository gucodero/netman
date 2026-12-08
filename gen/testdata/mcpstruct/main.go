// Fixture with declared operations and a scope per call.
//
//netman:mcp /mcp
package main

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/mcp"
)

func main() { netman.Run() }

var revoked atomic.Bool

func NetmanMCP(cfg *mcp.Config) error {
	cfg.Authenticate = func(*http.Request) (mcp.Principal, string, error) {
		return mcp.Principal{}, "", netman.Unauthorized("test transport required")
	}
	cfg.Authorize = func(_ context.Context, p mcp.Principal, op mcp.Operation) bool {
		if op.Name == "orders_secret" || op.Action == "list" &&
			(op.ID == "orders://store/report-large" || op.ID == "orders://store/tenant/{tenant}" || op.ID == "orders_summary") {
			return p.Tenant == "east" && !revoked.Load()
		}
		if p.Actor == "alice" && op.Target == "orders://orders/a%20b" {
			return false
		}
		if op.ID == "orders://store/tenant/{tenant}" && op.Action == "call" {
			return op.Target == "orders://store/tenant/"+p.Tenant
		}
		return true
	}
	cfg.Limits.MaxOutputBytes = 1800
	cfg.Limits.PageSize = 1
	return nil
}
