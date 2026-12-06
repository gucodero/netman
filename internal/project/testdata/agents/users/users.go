// Package users declares what the examples of AGENTS.md name and do not
// declare. TestAgentsExamples adds the examples to this package.
package users

import (
	"context"
	"net/http"
)

type UsersController struct{}

type GetUserIn struct {
	ID int64 `path:"id" validate:"min=1"`
}

type UserOut struct {
	ID int64 `json:"id"`
}

type AdminGuard struct{}

func (g *AdminGuard) Allow(ctx context.Context, r *http.Request) error { return nil }
