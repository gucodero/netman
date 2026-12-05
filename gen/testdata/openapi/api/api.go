// Package api has a route of each shape, for openapi.json.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

//tagman:rule even
func Even(v int) error {
	if v%2 != 0 {
		return errors.New("must be even")
	}
	return nil
}

type Base struct {
	ID      int64     `json:"id"`
	Created time.Time `json:"created"`
}

type Plan string

type Item struct {
	Base
	SKU     string            `json:"sku" validate:"required,len=8,alphanum,uppercase"`
	Plan    Plan              `json:"plan" validate:"oneof=free pro"`
	Price   float64           `json:"price" validate:"gt=0,lte=1000"`
	Qty     int               `json:"qty" validate:"even"`
	Note    string            `json:"note,omitempty" validate:"omitempty,min=3"`
	Tags    []string          `json:"tags" validate:"max=5,dive,required,lowercase"`
	Attrs   map[string]string `json:"attrs"`
	Parent  *Node             `json:"parent"`
	Raw     json.RawMessage   `json:"raw"`
	Data    []byte            `json:"data"`
	Hidden  string            `json:"-"`
	Address string            `json:"address" validate:"ip"`
	secret  string
}

// Node refers to itself.
type Node struct {
	Name     string  `json:"name" validate:"ne=root"`
	Children []*Node `json:"children"`
}

type Page[T any] struct {
	Items []T `json:"items"`
	Next  *string
}

type ListIn struct {
	Cursor string `query:"cursor" validate:"required"`
	Limit  int32  `query:"limit" validate:"min=1,max=50"`
	Trace  string `header:"X-Trace" validate:"uuid"`
}

type PutIn struct {
	ID   int64 `path:"id"`
	Body Item
}

type ItemsController struct{}

// List pages through the items. The cursor comes from the last page.
//
// Items are sorted by id.
//
//netman:get /items
func (c *ItemsController) List(ctx context.Context, in ListIn) (Page[Item], error) {
	return Page[Item]{}, nil
}

//netman:put /items/{id}
func (c *ItemsController) Put(ctx context.Context, in PutIn) (*Item, error) { return nil, nil }

//netman:get /files/{path...}
func (c *ItemsController) File(ctx context.Context, in struct {
	Path string `path:"path"`
}) (map[string]any, error) {
	return nil, nil
}

//netman:delete /items/{id}/{$}
//netman:status 204
func (c *ItemsController) Delete(ctx context.Context, in struct {
	ID int64 `path:"id"`
}) (struct{}, error) {
	return struct{}{}, nil
}
