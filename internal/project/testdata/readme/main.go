// Command readme is the application around the first example of the
// README: see TestREADMEExample, which replaces this file with the main.go
// that the README shows.
package main

import (
	"context"
	"net/http"
	"os"
)

func NewmanScope(ctx context.Context, r *http.Request) {}

func main() { os.Exit(serve()) }
