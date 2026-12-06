// Command servecalled calls serve, which is deprecated: main calls
// netman.Run().
package main

import (
	"context"
	"net/http"
	"os"
)

func main() { os.Exit(serve()) }

func NewmanScope(ctx context.Context, r *http.Request) {}

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
