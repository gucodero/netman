// Package users is one of two packages with this name, each with a
// UsersController with a Get and a User.
package users

import "context"

type User struct {
	ID   int64  `json:"id"`
	From string `json:"from"`
}

type GetIn struct {
	ID int64 `path:"id"`
}

type UsersController struct{}

//netman:get /a/users/{id}
func (c *UsersController) Get(ctx context.Context, in GetIn) (User, error) {
	return User{ID: in.ID, From: "a"}, nil
}
