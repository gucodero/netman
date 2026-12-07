package main

import (
	"context"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

type OrdersController struct{}

type In struct {
	Authorization string `header:"Authorization"`
}

// Get reads an order.
//
//netman:get /orders
//netman:mcp
func (*OrdersController) Get(context.Context, In) (string, error) { return "", nil }
