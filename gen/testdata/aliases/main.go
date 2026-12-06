// Command aliases writes the types that netman knows by name through
// aliases: an alias is the type that it names, for netman as for the
// compiler.
package main

import (
	"context"
	"net/http"
	"os"

	"github.com/gucodero/netman"
)

type (
	Ctx     = context.Context
	Request = http.Request
	Handler = http.Handler
	Config  = netman.Config
)

func main() { os.Exit(serve()) }

func NewmanScope(ctx context.Context, r *http.Request) {}

// NetmanConfig returns netman.Config by its alias.
func NetmanConfig() Config { return Config{Addr: "127.0.0.1:0"} }

// TokenGuard is a guard whose Allow takes its parameters by their aliases.
type TokenGuard struct{}

func (g *TokenGuard) Allow(ctx Ctx, r *Request) error {
	if r.Header.Get("X-Token") == "" {
		return netman.Unauthorized("no token")
	}
	return nil
}

// Stamp is a middleware written with the alias of http.Handler.
func Stamp(next Handler) Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Stamp", "yes")
		next.ServeHTTP(w, r)
	})
}

type ItemsController struct{}

// Get takes its context by an alias.
//
//netman:get /items
//netman:use TokenGuard Stamp
func (c *ItemsController) Get(ctx Ctx, in struct{}) (string, error) { return "items", nil }
