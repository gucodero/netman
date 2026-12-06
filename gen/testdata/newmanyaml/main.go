// Command newmanyaml calls the constructor that newman generates for a
// struct module, with a newman.yaml that has an error. tagman runs first,
// and without the rules of that file the constructor is, for it, a name
// that nothing declares: netman reports the error of newman.yaml with it.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

// detached builds a controller outside the container.
func detached() *ItemsController { return NewItemsController() }

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
