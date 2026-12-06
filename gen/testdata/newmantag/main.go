// Command newmantag has validate tags on fields whose types use a type of
// newman_gen.go, directly and inside another type. tagman runs before
// newman declares it, and cannot choose the rules of a type that it does
// not know. Deps itself, which has no tag, is fine.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type Deps struct {
	Modules *newmanModules
}

type Job struct {
	Scope *newmanScope `validate:"required"`
	Deps  *Deps        `validate:"required"`
	Name  string       `validate:"required"`
}

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
