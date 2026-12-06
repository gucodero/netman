package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

type NoSource struct {
	Name string
}

type TwoSources struct {
	Name string `query:"name" header:"name"`
}

type Mismatch struct {
	ID string `path:"key"`
}

type BadType struct {
	M map[string]string `query:"m"`
	P []string          `path:"p"`
}

type GetBody struct {
	Body struct{ A int }
}

type ItemsController struct{}

//netman:get /a
func (c *ItemsController) A(ctx context.Context, in NoSource) (string, error) { return "", nil }

//netman:get /b
func (c *ItemsController) B(ctx context.Context, in TwoSources) (string, error) { return "", nil }

//netman:get /c/{id}
func (c *ItemsController) C(ctx context.Context, in Mismatch) (string, error) { return "", nil }

//netman:get /d/{p}
func (c *ItemsController) D(ctx context.Context, in BadType) (string, error) { return "", nil }

//netman:get /e
func (c *ItemsController) E(ctx context.Context, in GetBody) (string, error) { return "", nil }

type Page struct {
	Limit int `query:"limit"`
}

// Embedded has an embedded field, even with a source.
type Embedded struct {
	Page `query:"page"`
}

// TaggedBody says where its Body comes from.
type TaggedBody struct {
	Body struct{ A int } `query:"body"`
}

// NoKey has tags that do not name one parameter.
type NoKey struct {
	Empty string `query:""`
	Two   string `header:"X-A, X-B"`
}

//netman:get /f
func (c *ItemsController) F(ctx context.Context, in Embedded) (string, error) { return "", nil }

//netman:post /g
func (c *ItemsController) G(ctx context.Context, in TaggedBody) (string, error) { return "", nil }

//netman:get /h
func (c *ItemsController) H(ctx context.Context, in NoKey) (string, error) { return "", nil }

// WrongText has an UnmarshalText that is not the one of
// encoding.TextUnmarshaler: netman cannot call it, and does not read the
// string below it either.
type WrongText string

func (w *WrongText) UnmarshalText(s string) error { return nil }

// Variadic takes any number of bytes, not a []byte.
type Variadic struct{}

func (v *Variadic) UnmarshalText(b ...byte) error { return nil }

type TextIn struct {
	ID   WrongText   `path:"id"`
	Tags []WrongText `query:"tag"`
	V    Variadic    `header:"X-V"`
	N    NoError     `query:"n"`
}

//netman:get /i/{id}
func (c *ItemsController) I(ctx context.Context, in TextIn) (string, error) { return "", nil }

// NoError has an UnmarshalText that returns nothing, which netman does not
// look at: it is the struct below it that netman cannot read.
type NoError struct{}

func (n *NoError) UnmarshalText(b []byte) {}
