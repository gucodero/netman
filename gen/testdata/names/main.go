// Command names has three controllers called UsersController, each with a
// Get: the names of what netman generates for them cannot collide. Nor can
// those of Controller, CallController and ParamsController, where the
// netmanCall and the netmanParams of the first are the names that the
// handlers of the other two would have. A name changes only for that: the
// routes of FirstController and LastController do not validate, so they
// have no netmanParams, and the four of them keep their names.
package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

// Query has a Validate, so that its route has a netmanParams.
type Query struct {
	Q string `query:"q"`
}

func (q Query) Validate() error { return nil }

type Controller struct{}

//netman:get /plain
func (c *Controller) Get(ctx context.Context, in Query) (string, error) { return "plain", nil }

type CallController struct{}

//netman:get /call
func (c *CallController) Get(ctx context.Context, in Query) (string, error) { return "call", nil }

type ParamsController struct{}

//netman:get /params
func (c *ParamsController) Get(ctx context.Context, in Query) (string, error) { return "params", nil }

type ParamsFirstController struct{}

//netman:get /first/params
func (c *ParamsFirstController) Get(ctx context.Context, in struct{}) (string, error) {
	return "params first", nil
}

type FirstController struct{}

//netman:get /first
func (c *FirstController) Get(ctx context.Context, in struct{}) (string, error) { return "first", nil }

type LastController struct{}

//netman:get /last
func (c *LastController) Get(ctx context.Context, in struct{}) (string, error) { return "last", nil }

type ParamsLastController struct{}

//netman:get /last/params
func (c *ParamsLastController) Get(ctx context.Context, in struct{}) (string, error) {
	return "params last", nil
}
