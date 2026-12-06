// Command foreignspec has an openapi.json that netman did not generate
// where netman writes its own.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type PingController struct{}

type Pong struct {
	OK bool `json:"ok"`
}

//netman:get /ping
func (c *PingController) Get(ctx context.Context, in struct{}) (Pong, error) {
	return Pong{OK: true}, nil
}
