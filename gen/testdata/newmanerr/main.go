// Command newmanerr has an error of newman and one of netman: only the
// first is reported, since netman does not run.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type In struct {
	Name string `query:"name" validate:"required"`
}

type Missing struct{}

type ItemsController struct {
	missing *Missing
}

//netman:get /items
//netman:nosuchdirective
func (c *ItemsController) List(ctx context.Context, in In) (In, error) { return in, nil }
