// Command newmanmissing uses names that newman may declare, and does not
// in this application: runApp, which is of a program with
// NewmanApplication, and the constructors of controllers that do not
// exist, of this package and of another. tagman leaves them to newman, by
// their names alone, and newman to the compiler: netman reports them when it
// loads the packages with the files of newman.
package main

import (
	"context"
	"net/http"
	"os"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/gen/testdata/newmanmissing/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "run" {
		os.Exit(runApp())
	}
	netman.Run()
}

func NewmanScope(ctx context.Context, r *http.Request) {}

var (
	_ = NewOrdersController()
	_ = store.NewStoreController()
)

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
