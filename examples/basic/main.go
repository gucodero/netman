// Command basic is a small API with netman: users in memory, a guard and a
// value per request.
//
//go:generate go run github.com/gucodero/netman/cmd/netman ./...
package main

import (
	"context"
	"net/http"
	"os"
)

// NewmanScope declares what each request brings: netman begins a scope of
// newman per request with these values.
func NewmanScope(ctx context.Context, r *http.Request) {}

func main() { os.Exit(serve()) }
