package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type In struct{}

type ItemsController struct{}

//netman:fetch /items
func (c *ItemsController) A(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /a
//netman:get /b
func (c *ItemsController) B(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get
func (c *ItemsController) C(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /d
//netman:status 302
func (c *ItemsController) D(ctx context.Context, in In) (string, error) { return "", nil }

//netman:delete /e
//netman:status 204
func (c *ItemsController) E(ctx context.Context, in In) (string, error) { return "", nil }

//netman:status 201
func (c *ItemsController) F(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /g
func Loose(ctx context.Context, in In) (string, error) { return "", nil }

// G has directives of a type and of the package of main.
//
//netman:get /g
//netman:prefix /x
//netman:title Items
func (c *ItemsController) G(ctx context.Context, in In) (string, error) { return "", nil }

// H has a //netman:use that names nothing.
//
//netman:get /h
//netman:use
func (c *ItemsController) H(ctx context.Context, in In) (string, error) { return "", nil }

// OtherController has a //netman:use that names nothing, and a directive of
// the package of main.
//
//netman:use
//netman:version 1.0.0
type OtherController struct{}

// loose is not a method, a type nor a package: no directive goes here.
//
//netman:use AuthGuard
//netman:prefix /x
//netman:openapi /x
//netman:nothing
var loose int

// A directive without a name, in a comment that documents nothing:

//netman:
