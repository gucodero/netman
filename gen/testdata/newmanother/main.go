// Command newmanother uses names that look like those of the files of
// newman, and that newman does not declare: one with its prefix, the
// constructor of a type that no rule of newman.yaml matches, and one that
// newman takes from the code, not generates. tagman, which leaves the
// identifiers of newman to it, reports these as the compiler does.
package main

import (
	"context"
	"net/http"
	"os"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/gen/testdata/newmanother/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "check" {
		if err := newmanCheck(); err != nil {
			os.Exit(1)
		}
		return
	}
	netman.Run()
}

func NewmanScope(ctx context.Context, r *http.Request) {}

// The shared newman.yaml has one rule, *Controller.
var (
	_ = NewItemsControler()
	_ = store.NewItemsRepository()
	_ = store.NewClockSingleton()
)

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
