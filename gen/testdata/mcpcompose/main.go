//netman:mcp /mcp
package main

import (
	"context"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/mcp"
)

func main() { netman.Run() }

type Compose struct{}

//netman:get /compose
func (*Compose) MCP(context.Context, struct{}) (string, error) { return "", nil }

type OrdersController struct{}

//netman:get /orders
//netman:mcp
func (*OrdersController) Get(context.Context, struct{}) (string, error) { return "", nil }

func NetmanMCP(*mcp.Config) error { return nil }
