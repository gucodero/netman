// Package users is the other package with this name.
package users

import "context"

type User struct {
	ID    int64  `json:"id"`
	Where string `json:"where"`
}

type GetIn struct {
	ID int64 `path:"id"`
}

type UsersController struct{}

//netman:get /b/users/{id}
func (c *UsersController) Get(ctx context.Context, in GetIn) (User, error) {
	return User{ID: in.ID, Where: "b"}, nil
}
