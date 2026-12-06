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

type NoAllowGuard struct{}

type Helper struct{}

//netman:get /a
//netman:use MissingGuard
func (c *ItemsController) A(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /b
//netman:use NoAllowGuard
func (c *ItemsController) B(ctx context.Context, in In) (string, error) { return "", nil }

//netman:get /c
//netman:use Helper
func (c *ItemsController) C(ctx context.Context, in In) (string, error) { return "", nil }
