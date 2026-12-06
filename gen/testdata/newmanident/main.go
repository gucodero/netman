// Command newmanident uses identifiers of newman_gen.go outside the tests,
// in a subcommand that needs the modules without the server. It compiles
// with go build once generated, but netman cannot generate it: tagman loads
// the application without the files of newman, and does not find them.
// This fixture pins that limit; it goes when tagman tolerates them.
package main

import (
	"context"
	"net/http"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := newmanStart(); err != nil {
			os.Exit(1)
		}
		os.Exit(newmanCloseAll())
	}
	os.Exit(serve())
}

func newmanCloseAll() int {
	if err := newmanClose(); err != nil {
		return 1
	}
	return 0
}

func NewmanScope(ctx context.Context, r *http.Request) {}

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
