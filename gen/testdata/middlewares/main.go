package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
	apphttp "github.com/gucodero/netman/gen/testdata/middlewares/http"
	_ "github.com/gucodero/netman/gen/testdata/middlewares/mw" // for //netman:use
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type In struct{}

// ItemsController has a middleware that cannot be: its error is reported
// once, not once per route.
//
//netman:use ScopedMiddleware
type ItemsController struct{}

// Lonely has no routes.
//
//netman:use mw.Exported
type Lonely struct{}

// Wrong has a directive that does not go above a type.
//
//netman:get /wrong
type Wrong struct{}

// ScopedMiddleware depends on the request, so it is scoped.
type ScopedMiddleware struct{ r *http.Request }

func (m *ScopedMiddleware) Wrap(next http.Handler) http.Handler { return next }

// BothMiddleware is a guard and a middleware.
type BothMiddleware struct{}

func (m *BothMiddleware) Wrap(next http.Handler) http.Handler              { return next }
func (m *BothMiddleware) Allow(ctx context.Context, r *http.Request) error { return nil }

func notMiddleware(h http.Handler) {}

var count int

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /b
//netman:use BothMiddleware notMiddleware count
func (c *ItemsController) B(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /c
//netman:use mw.Exported mw.Var mw.unexported
func (c *ItemsController) C(ctx context.Context, in In) (string, error) { return "", nil }

// generic takes a type argument, which //netman:use cannot give.
func generic[T any](next http.Handler) http.Handler { return next }

// limit has the name of nothing that //netman:use takes.
const limit = 3

//netman:get /d
//netman:use generic limit
func (c *ItemsController) D(ctx context.Context, in In) (string, error) { return "", nil }

// ownHandler has the shape of a middleware with the Handler of a package of
// the application that is also called http: the message writes that package
// by its path, not to say that the type it has is the one it needs.
func ownHandler(next apphttp.Handler) apphttp.Handler { return next }

//netman:get /e
//netman:use ownHandler
func (c *ItemsController) E(ctx context.Context, in In) (string, error) { return "", nil }
