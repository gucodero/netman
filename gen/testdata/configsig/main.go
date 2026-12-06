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

// NetmanConfig returns a pointer.
func NetmanConfig() *netman.Config { return nil }
