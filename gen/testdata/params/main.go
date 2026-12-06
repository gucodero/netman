package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/gucodero/netman"
)

func main() { os.Exit(serve()) }

func NewmanScope(ctx context.Context, r *http.Request) {}

type Level int8

// Color reads itself from text.
type Color struct{ Name string }

func (c *Color) UnmarshalText(b []byte) error {
	if len(b) == 0 || strings.ToLower(string(b)) != string(b) {
		return errors.New("bad color")
	}
	c.Name = string(b)
	return nil
}

// MarshalText lets the client of the tests write it.
func (c Color) MarshalText() ([]byte, error) { return []byte(c.Name), nil }

// Slug has an UnmarshalText that is not the one of a parameter, since it
// returns nothing: netman does not call it, and reads the string. So does
// it with Codes, a list whose UnmarshalText takes two arguments.
type Slug string

func (s *Slug) UnmarshalText(b []byte) { *s = "from UnmarshalText" }

type Codes []int

func (c *Codes) UnmarshalText(b []byte, strict bool) error { return errors.New("not called") }

type In struct {
	Verbose bool    `query:"verbose"`
	Count   uint16  `query:"count"`
	Ratio   float32 `query:"ratio"`
	Level   Level   `query:"level"`
	Color   Color   `query:"color"`
	Colors  []Color `query:"c"`
	IDs     []int64 `header:"X-Id"`
	Token   string  `header:"X-Token"`
	Session string  `cookie:"session"`
	Name    Name    `path:"name"`
	Rest    string  `path:"rest"`
	Slug    Slug    `query:"slug"`
	Codes   Codes   `header:"X-Code"`
}

type Name string

type ParamsController struct{}

//netman:get /p/{name}/{rest...}
//netman:use echoed
func (c *ParamsController) Echo(ctx context.Context, in In) (In, error) { return in, nil }

// echoed is a middleware that is a variable of the package of main.
var echoed netman.Middleware = func(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Echoed", "yes")
		next.ServeHTTP(w, r)
	})
}

// configured uses netmanConfig from the code of the application: tagman
// and newman load it with the stub of netman_gen.go, which declares it.
func configured() bool {
	_, err := netmanConfig()
	return err == nil
}
