// Command health has a controller in a package whose types the generated
// code does not name: its handler takes struct{} and returns a map.
//
//netman:openapi /openapi.json
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

// spec uses what //netman:openapi declares from the code of the
// application.
func spec() string { return netmanOpenAPISpec }
