// Package srv has the routes and a NewmanScope of its own.
package srv

import (
	"context"
	"net/http"
)

func NewmanScope(ctx context.Context, r *http.Request) {}

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
