package main

import (
	"context"
	"net/http"
	"os"
)

func main() { os.Exit(serve()) }

func NewmanScope(ctx context.Context, r *http.Request) {}

type In struct{}

type ItemsController struct{}

//netman:fetch /items
func (c *ItemsController) A(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /a
//netman:get /b
func (c *ItemsController) B(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get
func (c *ItemsController) C(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /d
//netman:status 302
func (c *ItemsController) D(ctx context.Context, in In) (string, error) { return "", nil }

//netman:delete /e
//netman:status 204
func (c *ItemsController) E(ctx context.Context, in In) (string, error) { return "", nil }

//netman:status 201
func (c *ItemsController) F(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /g
func Loose(ctx context.Context, in In) (string, error) { return "", nil }
