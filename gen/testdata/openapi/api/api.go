// Package api has a route of each shape, for openapi.json.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/gucodero/netman/gen/testdata/openapi/other"
)

//tagman:rule even
func Even(v int) error {
	if v%2 != 0 {
		return errors.New("must be even")
	}
	return nil
}

//tagman:rule multiple
func Multiple(v, of int) error {
	if v%of != 0 {
		return errors.New("is not a multiple")
	}
	return nil
}

// Rules has the rules of tagman that Item does not have, the rules that
// give the same keyword, and required and omitempty on each kind of value.
type Rules struct {
	Ratio    float64           `json:"ratio" validate:"gte=0.5,lt=10"`
	Answer   int               `json:"answer" validate:"eq=42"`
	Site     string            `json:"site" validate:"url,startswith=https://,endswith=/"`
	Email    string            `json:"email" validate:"email,contains=@example."`
	Letters  string            `json:"letters" validate:"alpha"`
	Amount   string            `json:"amount" validate:"numeric"`
	Short    string            `json:"short" validate:"min=3,required"`
	Level    int               `json:"level" validate:"required,ne=5,multiple=5"`
	Accepted bool              `json:"accepted" validate:"required"`
	Sizes    []int             `json:"sizes" validate:"required,dive,oneof=1 2 3"`
	Labels   map[string]string `json:"labels" validate:"required,max=3"`
	Origin   Base              `json:"origin" validate:"required"`
	Nick     *string           `json:"nick" validate:"required,min=2"`
	Owner    *Node             `json:"owner" validate:"required"`
	Mode     *string           `json:"mode" validate:"oneof=on off"`
	Retries  int               `json:"retries" validate:"omitempty,min=2"`
	Exact    bool              `json:"exact" validate:"omitempty,eq=true"`
	Aliases  []string          `json:"aliases" validate:"omitempty,min=2"`
	Extra    map[string]int    `json:"extra" validate:"omitempty,min=2"`
	Alt      *string           `json:"alt" validate:"omitempty,min=3"`
}

type Base struct {
	// ID is assigned by the inventory.
	ID      int64     `json:"id"`
	Created time.Time `json:"created"`
}

type Plan string

// Item is an inventory entry.
type Item struct {
	Base
	// SKU identifies the item whose stock is checked.
	SKU    string            `json:"sku" validate:"required,len=8,alphanum,uppercase"`
	Plan   Plan              `json:"plan" validate:"oneof=free pro"`
	Price  float64           `json:"price" validate:"gt=0,lte=1000"`
	Qty    int               `json:"qty" validate:"even"`
	Note   string            `json:"note,omitempty" validate:"omitempty,min=3"`
	Tags   []string          `json:"tags" validate:"max=5,dive,required,lowercase"`
	Attrs  map[string]string `json:"attrs"`
	Parent *Node             `json:"parent"`
	Raw    json.RawMessage   `json:"raw"`
	Data   []byte            `json:"data"`
	// Hidden is excluded from JSON.
	Hidden  string `json:"-"`
	Address string `json:"address" validate:"ip"`
	secret  string
}

// Node refers to itself.
type Node struct {
	Name     string  `json:"name" validate:"ne=root"`
	Children []*Node `json:"children"`
}

// Tree refers to itself, and is not a struct.
type Tree map[string]Tree

// Forest refers to itself through a slice.
type Forest []Forest

// Chain embeds itself: its fields are written once.
type Chain struct {
	*Chain
	Name string `json:"name"`
}

type Recursive struct {
	Tree   Tree   `json:"tree"`
	Forest Forest `json:"forest"`
	Chain  Chain  `json:"chain"`
}

type Named struct {
	// Name is hidden by the enclosing order.
	Name string `json:"name" validate:"required,max=3"`
	Slug string `json:"slug" validate:"required"` // Used to build the public URL.
}

// Order has fields that encoding/json writes in its own way.
type Order struct {
	Name string `json:"name" validate:"required,min=3"` // hides the name of Named
	Named
	ID    int64  `json:"id,string" validate:"required,min=1"` // inside a string
	Count *int   `json:",string"`
	Dash  string `json:"-,"` // the key is "-"
	// Base contains the inventory metadata for this order.
	Base `json:"source"`
}

// Page holds one batch of results.
type Page[T any] struct {
	// Items are returned in order.
	Items []T `json:"items"`
	Next  *string
}

// Level reads itself from text, as "low" or "high": in a parameter it is
// a string. It has no MarshalText, which is a warning.
type Level int

func (l *Level) UnmarshalText(b []byte) error {
	switch string(b) {
	case "low":
		*l = 1
	case "high":
		*l = 2
	default:
		return errors.New("must be low or high")
	}
	return nil
}

// Stamp writes itself as text in JSON; a parameter is read as the integer
// that it is.
type Stamp int64

func (s Stamp) MarshalText() ([]byte, error) {
	return []byte("t" + strconv.FormatInt(int64(s), 10)), nil
}

type LevelsIn struct {
	Level  Level   `path:"level" validate:"oneof=1 2"`
	Levels []Level `query:"l" validate:"required"`
	Since  Stamp   `query:"since" validate:"min=1"`
	Slug   Slug    `query:"slug"`
	Codes  Codes   `header:"X-Code"`
}

type LevelsOut struct {
	Level Level `json:"level"`
	Since Stamp `json:"since"`
}

type ListIn struct {
	// Cursor comes from the last page.
	Cursor string      `query:"cursor" validate:"required"`
	Limit  int32       `query:"limit" validate:"min=1,max=50"`
	Trace  string      `header:"X-Trace" validate:"uuid"` // Correlates the request with a trace.
	Locale string      `cookie:"locale"`                  // Selects the display language.
	Since  time.Time   `query:"since"`
	Days   []time.Time `query:"day"`
}

type PutIn struct {
	// ID identifies the entry to replace.
	ID   int64 `path:"id"`
	Body Item
}

// Menu and MenuItem refer to each other, and only MenuItem is a struct.
// The route of Menu is declared before any other use of MenuItem.
type Menu []MenuItem

type MenuItem struct {
	Label string `json:"label"`
	Sub   Menu   `json:"sub"`
}

// Index and Entry refer to each other through a map.
type Index map[string]Entry

type Entry struct {
	Kids Index `json:"kids"`
}

// Grade reads itself from text and, as Level, has no MarshalText.
type Grade string

func (g *Grade) UnmarshalText(b []byte) error {
	*g = Grade(b)
	return nil
}

// ByIn is generic: its field has a type in each instance, and each one that
// has no MarshalText is a warning.
type ByIn[T any] struct {
	// By selects the starting value.
	By T `query:"by"`
}

// ItemsController manages inventory entries.
//
// It also lists related documents.
type ItemsController struct{}

// List pages through the items. The cursor comes from the last page.
//
// Items are sorted by id.
//
//netman:get /items
func (c *ItemsController) List(ctx context.Context, in ListIn) (Page[Item], error) {
	return Page[Item]{}, nil
}

// The instances of a generic type are different components, also when
// their arguments end with the same name.
//
//netman:get /pages/lists
func (c *ItemsController) Lists(ctx context.Context, in struct{}) (Page[[]Item], error) {
	return Page[[]Item]{}, nil
}

//netman:get /pages/pointers
func (c *ItemsController) Pointers(ctx context.Context, in struct{}) (Page[*Item], error) {
	return Page[*Item]{}, nil
}

//netman:get /pages/others
func (c *ItemsController) Others(ctx context.Context, in struct{}) (Page[other.Item], error) {
	return Page[other.Item]{}, nil
}

//netman:get /pages/aliases
func (c *ItemsController) Aliases(ctx context.Context, in struct{}) (Page[ItemAlias], error) {
	return Page[ItemAlias]{}, nil
}

//netman:get /pages/maps
func (c *ItemsController) Maps(ctx context.Context, in struct{}) (Page[map[string]Page[Item]], error) {
	return Page[map[string]Page[Item]]{}, nil
}

//netman:get /recursive
func (c *ItemsController) Recursive(ctx context.Context, in struct{}) (Recursive, error) {
	return Recursive{}, nil
}

//netman:get /menu
func (c *ItemsController) Menu(ctx context.Context, in struct{}) (Menu, error) {
	return nil, nil
}

//netman:get /menu/item
func (c *ItemsController) MenuItem(ctx context.Context, in struct{}) (MenuItem, error) {
	return MenuItem{}, nil
}

//netman:get /index
func (c *ItemsController) Index(ctx context.Context, in struct{}) (Index, error) {
	return nil, nil
}

//netman:post /orders
func (c *ItemsController) Order(ctx context.Context, in struct{ Body Order }) (Order, error) {
	return in.Body, nil
}

//netman:post /rules
//netman:status 204
func (c *ItemsController) Rules(ctx context.Context, in struct{ Body Rules }) (struct{}, error) {
	return struct{}{}, nil
}

// Levels reads a level from its text.
// The first sentence ends with its line.
//
//netman:get /levels/{level}
func (c *ItemsController) Levels(ctx context.Context, in LevelsIn) (LevelsOut, error) {
	return LevelsOut{}, nil
}

// Next takes the request of Levels: netman warns about its fields once.
//
//netman:get /levels/{level}/next
func (c *ItemsController) Next(ctx context.Context, in LevelsIn) (LevelsOut, error) {
	return LevelsOut{}, nil
}

//netman:get /by/level
func (c *ItemsController) ByLevel(ctx context.Context, in ByIn[Level]) (LevelsOut, error) {
	return LevelsOut{}, nil
}

//netman:get /by/grade
func (c *ItemsController) ByGrade(ctx context.Context, in ByIn[Grade]) (LevelsOut, error) {
	return LevelsOut{}, nil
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

// OpenAPI has neither {name...} nor {$}: of two routes that are the same
// path and method there, openapi.json describes the last one.

//netman:get /docs/{name...}
func (c *ItemsController) DocTree(ctx context.Context, in struct {
	Name string `path:"name"`
}) (string, error) {
	return "", nil
}

//netman:get /docs/{name}
func (c *ItemsController) Doc(ctx context.Context, in struct {
	Name string `path:"name"`
}) (string, error) {
	return "", nil
}

//netman:get /tree/{$}
func (c *ItemsController) TreeRoot(ctx context.Context, in struct{}) (string, error) {
	return "", nil
}

//netman:get /tree/
func (c *ItemsController) Tree(ctx context.Context, in struct{}) (string, error) {
	return "", nil
}

// ItemAlias is Item: Page[ItemAlias] is the component of Page[Item].
type ItemAlias = Item

// Slug and Codes have an UnmarshalText that is not the one of a parameter:
// netman does not call it, which is a warning, and a parameter is the
// string or the list of integers that it is.
type Slug string

func (s *Slug) UnmarshalText(b []byte) {}

type Codes []int

func (c *Codes) UnmarshalText(b []byte, strict bool) error { return nil }
