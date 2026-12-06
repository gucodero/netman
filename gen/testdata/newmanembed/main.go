// Command newmanembed embeds a type of newman_gen.go in a struct and uses,
// outside its tests, what the struct gets from it. tagman runs before
// newman declares the type: it leaves the name to newman, but not what the
// compiler derives from it, the method that the struct does not have yet.
// This fixture pins that limit; work, which names its field, has none, as
// in the fixture newmanident.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type unit struct{ *newmanScope }

func (u unit) finish(err error) error { return u.End(err) }

type work struct{ scope *newmanScope }

func (w work) finish(err error) error { return w.scope.End(err) }

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
