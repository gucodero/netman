package api

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/gucodero/netman"
	"github.com/gucodero/netman/mcp"
)

var (
	Opened  atomic.Int64
	Closed  = make(chan error, 32)
	Waiting = make(chan struct{}, 2)
	Release = make(chan struct{}, 2)
)

type CallScope struct {
	id        int64
	failClose bool
	blob      []byte
}

func NewCallScope(context.Context) *CallScope { return &CallScope{id: Opened.Add(1)} }

func (scope *CallScope) Close(err error) error {
	clear(scope.blob)
	copy(scope.blob, []byte{1, 2, 3})
	Closed <- err
	if scope.failClose {
		return errors.New("private close failure")
	}
	return nil
}

type OrdersMCP struct{ call *CallScope }

type Input struct {
	Mode  string `json:"mode" validate:"required,max=40"`
	Count *int   `json:"count"`
}

type Output struct {
	Mode   string `json:"mode"`
	Count  *int   `json:"count"`
	Actor  string `json:"actor"`
	Tenant string `json:"tenant"`
	Scope  int64  `json:"scope"`
}

// Echo reports the effective scope and principal.
//
//netman:tool readonly
func (o *OrdersMCP) Echo(ctx context.Context, in Input) (Output, error) {
	switch in.Mode {
	case "problem":
		return Output{}, netman.BadRequest("public detail")
	case "opaque":
		return Output{}, errors.New("private detail")
	case "panic":
		panic("private panic")
	case "close_error":
		o.call.failClose = true
	case "oversized":
		in.Mode = strings.Repeat("x", 4000)
	case "wait":
		Waiting <- struct{}{}
		select {
		case <-ctx.Done():
			return Output{}, ctx.Err()
		case <-Release:
		}
	}
	p, _ := mcp.PrincipalFromContext(ctx)
	return Output{in.Mode, in.Count, p.Actor, p.Tenant, o.call.id}, nil
}

type Empty struct{}

//netman:tool
func (*OrdersMCP) Secret(context.Context, Empty) (bool, error) { return true, nil }

//netman:resource orders://store/report mime=application/octet-stream
func (o *OrdersMCP) Report(context.Context) ([]byte, error) {
	o.call.blob = []byte{0, 128, 255}
	return o.call.blob, nil
}

//netman:resource orders://store/report-large mime=application/octet-stream
func (*OrdersMCP) ReportLarge(context.Context) ([]byte, error) { return make([]byte, 1500), nil }

type OrderIn struct {
	ID string `json:"id" validate:"max=5"`
}

//netman:resource orders://orders/{id} mime=text/plain
func (*OrdersMCP) Order(_ context.Context, in OrderIn) (string, error) { return in.ID, nil }

//netman:prompt
func (*OrdersMCP) Summary(context.Context, Empty) (string, error) { return "Summary", nil }

type TenantIn struct {
	Tenant string `json:"tenant"`
}

//netman:resource orders://store/tenant/{tenant}
func (*OrdersMCP) Tenant(_ context.Context, in TenantIn) (TenantIn, error) { return in, nil }

//netman:prompt
func (*OrdersMCP) Failed(_ context.Context, in InputPrompt) (string, error) {
	if in.Mode == "opaque" {
		return "", errors.New("private prompt detail")
	}
	return "", netman.BadRequest("public prompt detail")
}

type InputPrompt struct {
	Mode string `json:"mode" validate:"max=7"`
}
