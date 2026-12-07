package main

import (
	"context"

	"github.com/gucodero/netman"
	"github.com/gucodero/tagman"
)

func main() { netman.Run() }

// ItemsController manages inventory.
//
//netman:prefix /inventory
type ItemsController struct{}

//netman:get /list
func (c *ItemsController) List(ctx context.Context, in struct{}) (Inventory, error) {
	return Inventory{}, nil
}

// The public catalog declarations share this block.
type (
	// Items serves the public catalog.
	Items struct{}

	Inventory struct {
		Entry   Entry          `json:"entry"`
		Segment tagman.Segment `json:"segment"`
	}

	// Entry identifies an item.
	Entry struct {
		ID string `json:"id"`
	}
)

//netman:get /catalog
func (c *Items) List(ctx context.Context, in struct{}) (string, error) {
	return "", nil
}

//netman:get /catalog/featured
func (c *Items) Featured(ctx context.Context, in struct{}) (string, error) {
	return "", nil
}
