package api

import (
	"context"
	"net/http"

	"github.com/gucodero/newman"
)

type OrdersMCP struct {
	request *http.Request
}

type MissingMCP struct{}

type Empty struct{}

//netman:tool
func (*OrdersMCP) HTTP(context.Context, Empty) (string, error) { return "", nil }

//netman:prompt
func (*OrdersMCP) Wrong(context.Context, Empty) (int, error) { return 0, nil }

//netman:resource orders://items/prefix-{id}
func (*OrdersMCP) URI(context.Context) (string, error) { return "", nil }

//netman:tool
func (*MissingMCP) Call(context.Context, Empty) (int, error) { return 0, nil }

//netman:tool readonly=yes
func (*MissingMCP) Option(context.Context, Empty) (int, error) { return 0, nil }

type CleanMCP struct{}

type Lookup struct {
	ID string `json:"id"`
}

//netman:resource orders://shop/{id}
func (*CleanMCP) Lookup(context.Context, Lookup) (string, error) { return "", nil }

//netman:resource orders://Shop/fixed
func (*CleanMCP) Fixed(context.Context) (string, error) { return "", nil }

//netman:prompt shared
func (*CleanMCP) First(context.Context, Empty) (string, error) { return "", nil }

//netman:prompt shared
func (*CleanMCP) Second(context.Context, Empty) (string, error) { return "", nil }

type RequestData struct {
	request *http.Request
}

type IndirectMCP struct {
	get newman.Provider[newman.All[*RequestData]]
}

//netman:tool
func (*IndirectMCP) Indirect(context.Context, Empty) (string, error) { return "", nil }
