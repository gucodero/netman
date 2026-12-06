package main

import (
	"context"
	"net/http"
	"os"

	"github.com/gucodero/netman"
)

func main() { os.Exit(serve()) }

func NewmanScope(ctx context.Context, r *http.Request) {}

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in struct{}) (string, error) { return "", nil }

type Settings struct{}

// PerRequest depends on the request, so it is scoped.
type PerRequest struct{}

func NewPerRequestScoped(r *http.Request) *PerRequest { return &PerRequest{} }

// NetmanConfig takes a type that is not a module, and a scoped one.
func NetmanConfig(s *Settings, p *PerRequest) (netman.Config, error) {
	return netman.Config{}, nil
}
