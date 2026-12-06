// Command openapiconflict serves openapi.json, and two of its routes
// conflict: the conflict is theirs, not of //netman:openapi.
//
//netman:openapi /openapi.json
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type ItemIn struct {
	ID string `path:"id"`
}

type NameIn struct {
	Name string `path:"name"`
}

type ItemsController struct{}

//netman:get /items/{id}
func (c *ItemsController) A(ctx context.Context, in ItemIn) (string, error) { return "", nil }

//netman:get /items/{name}
func (c *ItemsController) B(ctx context.Context, in NameIn) (string, error) { return "", nil }
