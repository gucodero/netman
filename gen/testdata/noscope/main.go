// Command noscope declares NewmanApplication, which gives newman its output
// package, and main does not call netman.Run: netman has no package to
// generate in.
package main

import "context"

func NewmanApplication() {}

func main() {}

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in struct{}) (string, error) { return "", nil }
