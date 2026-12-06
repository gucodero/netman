// Command norun is an application of netman v0.4 without its NewmanScope:
// main calls serve, and no package calls netman.Run.
package main

import (
	"context"
	"os"
)

func main() { os.Exit(serve()) }

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
