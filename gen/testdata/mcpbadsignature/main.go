//netman:mcp /mcp
package main

import (
	"context"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/mcp"
)

func main() { netman.Run() }

type OrdersController struct{}

//netman:get /orders
func (*OrdersController) Get(context.Context, struct{}) (string, error) { return "", nil }

func NetmanMCP(*mcp.Config) {}
