// Command servecalled still refers to serve after migrating its entry point.
package main

import (
	"context"
	"github.com/gucodero/netman"
)

func main() { netman.Run(); serve() }

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
