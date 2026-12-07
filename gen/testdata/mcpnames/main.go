package main

import (
	"context"
	"github.com/gucodero/netman"
)

func main() { netman.Run() }

//netman:mcp
type OrdersController struct{}

// Get reads the order.
//
//netman:get /one
func (*OrdersController) Get(context.Context, struct{}) (string, error) { return "", nil }

//netman:mcp
type Orders struct{}

// Get reads the order.
//
//netman:get /two
func (*Orders) Get(context.Context, struct{}) (string, error) { return "", nil }

//netman:mcp
type ÉController struct{}

// Get reads the order.
//
//netman:get /three
func (*ÉController) Get(context.Context, struct{}) (string, error) { return "", nil }
