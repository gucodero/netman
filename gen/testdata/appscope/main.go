// Command appscope calls netman.Run and declares NewmanScope, as netman
// init wrote main.go before netman declared it: netman keeps it, with a
// warning.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

// NewmanScope declares what each request brings.
func NewmanScope(ctx context.Context, r *http.Request) {}

func main() { netman.Run() }

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
