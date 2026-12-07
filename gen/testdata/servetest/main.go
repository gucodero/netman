// Command servetest has a test that refers to the old entry point.
package main

import (
	"context"
	"github.com/gucodero/netman"
)

func main() { netman.Run() }

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
