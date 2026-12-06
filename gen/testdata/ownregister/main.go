// Command ownregister registers an application by hand, which is what
// netman_gen.go does.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() {
	netman.Register(netman.App{Router: router})
	netman.Run()
}

func router() (http.Handler, error) { return http.NewServeMux(), nil }

func NewmanScope(ctx context.Context, r *http.Request) {}

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
