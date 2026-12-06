// Package hello has the first controller of the application: rename it or
// replace it with yours.
package hello

import (
	"context"
	"strings"

	"github.com/gucodero/netman"
)

// HelloController greets. Its fields, if any, are modules of newman.
type HelloController struct{}

// GreetIn is the request of Greet.
type GreetIn struct {
	Name  string `path:"name" validate:"max=40"`
	Shout bool   `query:"shout"`
}

// Greeting is the response of Greet.
type Greeting struct {
	Message string `json:"message"`
}

// Greet returns a greeting for name.
//
//netman:get /hello/{name}
func (c *HelloController) Greet(ctx context.Context, in GreetIn) (Greeting, error) {
	if in.Name == "nobody" {
		return Greeting{}, netman.NotFound("nobody is not here")
	}
	msg := "Hello, " + in.Name + "!"
	if in.Shout {
		msg = strings.ToUpper(msg)
	}
	return Greeting{Message: msg}, nil
}
