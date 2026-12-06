// Command registertest registers an application by hand in its tests,
// which is what netman_gen.go does: the tests are not analyzed, and netman
// finds the uses by their import.
package main

import (
	"context"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
