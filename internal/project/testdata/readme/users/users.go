// Package users declares what the first example of the README names and
// does not declare. TestREADMEExample adds the example to this package.
package users

import (
	"context"
	"net/http"
)

type UsersService struct{}

type CreateUserBody struct {
	Name string `json:"name" validate:"required"`
}

type UserOut struct {
	ID int64 `json:"id"`
}

type AdminGuard struct{}

func (g *AdminGuard) Allow(ctx context.Context, r *http.Request) error { return nil }
