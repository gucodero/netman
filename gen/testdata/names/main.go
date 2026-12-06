// Command names has three controllers called UsersController, each with a
// Get: the names of what netman generates for them cannot collide.
package main

import (
	"context"
	"net/http"
	"os"
)

func main() { os.Exit(serve()) }

func NewmanScope(ctx context.Context, r *http.Request) {}
