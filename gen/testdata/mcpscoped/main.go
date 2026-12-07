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

type PerRequest struct{}

func NewPerRequestScoped() *PerRequest { return &PerRequest{} }

func NetmanMCP(_ *mcp.Config, request *PerRequest) error { return nil }
