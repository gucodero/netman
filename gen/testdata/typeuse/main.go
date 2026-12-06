package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type In struct{}

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in In) (string, error) { return "", nil }

// Lonely has no routes, so its //netman:use applies to nothing.
//
//netman:use Wrap
type Lonely struct{}

func Wrap(next http.Handler) http.Handler { return next }
