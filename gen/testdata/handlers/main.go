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
func (c ItemsController) A(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /b
func (c *ItemsController) B(in In) (string, error) { return "", nil }

//netman:get /c
func (c *ItemsController) C(ctx context.Context, in In) error { return nil }

//netman:get /d
func (c *ItemsController) D(ctx context.Context, in string) (string, error) { return "", nil }

type Plain struct{}

//netman:get /e
func (p *Plain) E(ctx context.Context, in In) (string, error) { return "", nil }

// Counter is not a struct.
type Counter int

//netman:get /f
func (c *Counter) F(ctx context.Context, in In) (string, error) { return "", nil }
