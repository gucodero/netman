// Command branches has what the other fixtures leave out of the generated
// code: a body that is validated alone, PATCH and PUT, statuses without a
// name in net/http, uint and float64 parameters, text parameters that the
// client writes without a MarshalText of the value, and two controllers
// with the same name in two packages with the same name.
//
//netman:openapi /openapi.json
package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gucodero/netman"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}

// Thing is the only type with rules: the In of its routes has no name, so
// tagman gives it no Validate, and netman validates the Body alone.
type Thing struct {
	Name string `json:"name" validate:"required,max=5"`
	Size uint   `json:"size"`
}

// Point reads itself from text, and writes itself only through a pointer.
type Point struct{ X, Y int }

func (p *Point) UnmarshalText(b []byte) error {
	x, y, ok := strings.Cut(string(b), ",")
	if !ok {
		return errors.New("want x,y")
	}
	var err error
	if p.X, err = strconv.Atoi(x); err != nil {
		return err
	}
	p.Y, err = strconv.Atoi(y)
	return err
}

func (p *Point) MarshalText() ([]byte, error) {
	return []byte(strconv.Itoa(p.X) + "," + strconv.Itoa(p.Y)), nil
}

// Code reads itself from text and has no MarshalText: the client writes it
// as fmt does.
type Code struct{ n int }

func (c *Code) UnmarshalText(b []byte) error {
	n, err := strconv.Atoi(strings.TrimPrefix(string(b), "c-"))
	c.n = n
	return err
}

func (c Code) String() string { return "c-" + strconv.Itoa(c.n) }

// Seen is what the routes of things answer: what they read.
type Seen struct {
	ID    uint    `json:"id"`
	Ratio float64 `json:"ratio"`
	Count uint    `json:"count"`
	Thing Thing   `json:"thing"`
	Point string  `json:"point"`
	Code  string  `json:"code"`
}

type ThingsController struct{}

// Patch has a status without a name in net/http.
//
//netman:patch /things/{id}
//netman:status 203
func (c *ThingsController) Patch(ctx context.Context, in struct {
	ID    uint    `path:"id"`
	Ratio float64 `query:"ratio"`
	Count uint    `query:"count"`
	Body  Thing
}) (Seen, error) {
	return Seen{ID: in.ID, Ratio: in.Ratio, Count: in.Count, Thing: in.Body}, nil
}

//netman:put /things/{id}
//netman:status 202
func (c *ThingsController) Put(ctx context.Context, in struct {
	ID   uint `path:"id"`
	Body Thing
}) (Seen, error) {
	return Seen{ID: in.ID, Thing: in.Body}, nil
}

type WhereIn struct {
	Point Point `path:"point"`
	Code  Code  `query:"code"`
}

//netman:get /where/{point}
func (c *ThingsController) Where(ctx context.Context, in WhereIn) (Seen, error) {
	point, err := in.Point.MarshalText()
	return Seen{Point: string(point), Code: in.Code.String()}, err
}
