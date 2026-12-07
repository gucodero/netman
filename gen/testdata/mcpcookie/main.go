package main

import (
	"context"
	"github.com/gucodero/netman"
)

func main() { netman.Run() }

type OrdersController struct{}
type In struct {
	Session string `cookie:"session"`
}

//netman:get /
//netman:mcp
func (*OrdersController) Get(context.Context, In) (string, error) { return "", nil }
