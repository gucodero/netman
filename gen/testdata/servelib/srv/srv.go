// Package srv has the application: its NewmanScope, its routes and Serve,
// which serves them.
package srv

import (
	"context"
	"net/http"
)

func NewmanScope(ctx context.Context, r *http.Request) {}

// Serve runs the application and returns its exit status.
func Serve() int { return serve() }

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
