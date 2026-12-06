// Command apidoc has wrong directives in its doc comment.
//
//netman:title Items API
//netman:version 1 2
//netman:openapi /docs/{file}
//netman:get /x
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
	_ "github.com/gucodero/netman/gen/testdata/apidoc/sub"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in struct{}) (string, error) { return "", nil }
