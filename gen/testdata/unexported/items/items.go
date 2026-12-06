package items

import "context"

type getIn struct{}

type Out struct{}

type ItemsController struct{}

//netman:get /items
func (c *ItemsController) Get(ctx context.Context, in getIn) (Out, error) { return Out{}, nil }

//netman:get /hidden
func (c *ItemsController) hidden(ctx context.Context, in struct{}) (Out, error) { return Out{}, nil }

// FieldIn has a field that only this package can set.
type FieldIn struct {
	name string `query:"name"`
}

//netman:get /field
func (c *ItemsController) Field(ctx context.Context, in FieldIn) (Out, error) {
	return Out{}, nil
}
