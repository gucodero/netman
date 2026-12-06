package main

import (
	"context"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in struct{}) (string, error) { return "", nil }

// NetmanConfig returns a pointer.
func NetmanConfig() *netman.Config { return nil }
