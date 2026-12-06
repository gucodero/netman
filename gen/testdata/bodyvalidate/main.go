package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type CreateBody struct {
	Name string `json:"name" validate:"required"`
}

// SearchIn has a rule in a field whose JSON name is not its Go name: the
// error of tagman names it term, and the response, q.
type SearchIn struct {
	Query string `query:"q" json:"term" validate:"required"`
}

type ItemsController struct{}

// Create takes a struct without a name, which tagman gives no Validate: only
// its Body is validated.
//
//netman:post /items
func (c *ItemsController) Create(ctx context.Context, in struct {
	Trace string `header:"X-Trace"`
	Body  CreateBody
}) (CreateBody, error) {
	return in.Body, nil
}

//netman:get /items
func (c *ItemsController) Search(ctx context.Context, in SearchIn) (string, error) {
	return in.Query, nil
}
