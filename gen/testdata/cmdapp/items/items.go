// Package items has the routes of the application.
package items

import "context"

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) List(ctx context.Context, in struct{}) ([]string, error) { return nil, nil }
