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
//netman:use BrokenMiddleware
func (c *ItemsController) A(ctx context.Context, in struct{}) (string, error) { return "a", nil }

// BrokenMiddleware cannot be built.
type BrokenMiddleware struct{}

func (m *BrokenMiddleware) Init() error { return errors.New("no config") }

func (m *BrokenMiddleware) Wrap(next http.Handler) http.Handler { return next }
