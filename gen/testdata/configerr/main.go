package main

import (
	"context"
	"errors"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in struct{}) (string, error) { return "a", nil }

// NetmanConfig fails: netman.Run does not start.
func NetmanConfig() (netman.Config, error) {
	return netman.Config{}, errors.New("no port")
}
