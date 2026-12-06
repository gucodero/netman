package main

import "context"

// NewmanApplication gives newman its output package; netman needs
// NewmanScope too.
func NewmanApplication() {}

func main() {}

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in struct{}) (string, error) { return "", nil }
