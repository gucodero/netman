package users

import "context"

type UsersController struct{}

//netman:get /v1/users
func (c *UsersController) Get(ctx context.Context, in struct{}) (string, error) { return "v1", nil }
