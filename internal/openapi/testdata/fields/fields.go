// Package fields has a struct for each rule of encoding/json about the
// fields of a struct, with a value of each in Values. It imports nothing:
// the tests of openapi type-check this file alone, and compare the schema
// of each struct with what encoding/json writes for its value.
package fields

// Names has each form of the name of a field.
type Names struct {
	Plain   int
	Tagged  string `json:"tagged"`
	Options bool   `json:",omitempty"`
	Skipped int    `json:"-"`
	Dash    int    `json:"-,"`
	BadName int    `json:"bad\\name"` // not a name: the field keeps its own
	Punct   int    `json:"a.b-c d"`
	hidden  int
}

// Quoted has the string option, which only strings, booleans and numbers
// that do not encode themselves take.
type Quoted struct {
	ID    int64   `json:"id,string"`
	Ptr   *int    `json:"ptr,string"`
	Nil   *int    `json:"nil,string"`
	Flag  bool    `json:",string"`
	Ratio float64 `json:"ratio,omitempty,string"`
	Text  string  `json:"text,string"`
	Named Count   `json:"named,string"`
	List  []int   `json:"list,string"`
	Own   Encoded `json:"own,string"`
	Other int     `json:"other,strings"`
	Dash  int     `json:"-,omitempty"`
}

type Count int

type Encoded int

func (Encoded) MarshalJSON() ([]byte, error) { return []byte("7"), nil }

type Texted int

func (Texted) MarshalText() ([]byte, error) { return []byte("t"), nil }

// Misnamed has a method with the name of a marshaler and not its
// signature: encoding/json does not call it.
type Misnamed int

func (Misnamed) MarshalText() string { return "" }

// Encoders has types that encode themselves, and one that does not.
type Encoders struct {
	JSON     Encoded
	Text     Texted
	Misnamed Misnamed
	Quoted   Misnamed `json:",string"`
}

type Base struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Code string
}

// Shadow has a field that hides one of an embedded struct, declared before
// and after it.
type Shadow struct {
	Name bool `json:"name"`
	Base
	Code bool
}

type Left struct {
	X    int
	Y    int `json:"y"`
	V    int
	Only int
}

type Right struct {
	X int
	Y int `json:"y"`
	W int `json:"V"`
}

// Tie embeds two structs with the same names at the same depth: X and y
// hide each other, and V is the one with a tag.
type Tie struct {
	Left
	Right
}

type Leaf struct{ Z int }

type BranchA struct{ Leaf }

type BranchB struct{ Leaf }

// Twice embeds Leaf twice at the same depth: Z is not written.
type Twice struct {
	BranchA
	BranchB
	Own int
}

// Loop embeds itself.
type Loop struct {
	*Loop
	Name string
}

// Ping and Pong embed each other.
type Ping struct {
	*Pong
	A int
}

type Pong struct {
	*Ping
	B int
}

type inner struct {
	Exported int
	hidden   int
}

type innerPtr struct{ Deep int }

type Label string

type label string

type Box[T any] struct {
	Value T `json:"value"`
}

type BaseAlias = Base

// Embedded has each kind of embedded field.
type Embedded struct {
	inner                   // unexported struct: its exported fields
	*innerPtr               // also through a pointer
	Label                   // not a struct: a field
	label                   // unexported and not a struct: not written
	Box[int]                // an instance of a generic struct
	BaseAlias               // an alias
	Left      `json:"left"` // with a name: one field
	*Right    `json:"-"`
}

var one = 1

// Values has a value of each struct, with its pointers set.
var Values = []any{
	Names{Plain: 1, Tagged: "t", Options: true, Skipped: 1, Dash: 1, BadName: 1, Punct: 1, hidden: 1},
	Quoted{ID: 1, Ptr: &one, Flag: true, Ratio: 0.5, Text: "t", Named: 2, List: []int{1}, Own: 1, Other: 1, Dash: 1},
	Encoders{1, 2, 3, 4},
	Shadow{Name: true, Base: Base{ID: 1, Name: "n", Code: "c"}, Code: true},
	Tie{Left{1, 2, 3, 4}, Right{1, 2, 3}},
	Twice{BranchA{Leaf{1}}, BranchB{Leaf{2}}, 3},
	Loop{Loop: &Loop{Name: "in"}, Name: "out"},
	Ping{Pong: &Pong{Ping: &Ping{A: 3}, B: 2}, A: 1},
	Embedded{inner{1, 2}, &innerPtr{3}, "l", "h", Box[int]{4}, Base{5, "n", "c"}, Left{1, 2, 3, 4}, &Right{}},
}
