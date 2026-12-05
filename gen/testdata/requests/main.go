package main

import (
	"context"
	"net/http"
	"os"
)

func main() { os.Exit(serve()) }

func NewmanScope(ctx context.Context, r *http.Request) {}

type NoSource struct {
	Name string
}

type TwoSources struct {
	Name string `query:"name" header:"name"`
}

type Mismatch struct {
	ID string `path:"key"`
}

type BadType struct {
	M map[string]string `query:"m"`
	P []string          `path:"p"`
}

type GetBody struct {
	Body struct{ A int }
}

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in NoSource) (string, error) { return "", nil }

//netman:get /b
func (c *ItemsController) B(ctx context.Context, in TwoSources) (string, error) { return "", nil }

//netman:get /c/{id}
func (c *ItemsController) C(ctx context.Context, in Mismatch) (string, error) { return "", nil }

//netman:get /d/{p}
func (c *ItemsController) D(ctx context.Context, in BadType) (string, error) { return "", nil }

//netman:get /e
func (c *ItemsController) E(ctx context.Context, in GetBody) (string, error) { return "", nil }
