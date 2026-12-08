package api

import (
	"context"

	"example.com/tareas/internal/hello/usecase"
)

// HelloController greets.
//
//netman:prefix /hello
//netman:mcp
type HelloController struct {
	greet *usecase.GreetUseCase
}

// Greet returns a greeting for name.
//
//netman:get /{name}
func (c *HelloController) Greet(ctx context.Context, in GreetIn) (GreetingOut, error) {
	greeting, err := c.greet.Execute(ctx, in.toInput())
	if err != nil {
		return GreetingOut{}, problem(err)
	}
	return c.toOut(greeting), nil
}
