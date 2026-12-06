package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in struct{}) (string, error) { return "a", nil }

// NetmanConfig fails: netman.Run does not start.
func NetmanConfig() (netman.Config, error) {
	return netman.Config{}, errors.New("no port")
}
