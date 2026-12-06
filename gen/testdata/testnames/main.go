// Command testnames has tests whose helpers have the names of the packages
// that the generated code imports.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type In struct {
	ID   int64  `path:"id"`
	Rest string `path:"rest"`
	Page int    `query:"page"`
}

type ItemsController struct{}

//netman:get /items/{id}/{rest...}
func (c *ItemsController) Get(ctx context.Context, in In) (In, error) { return in, nil }
