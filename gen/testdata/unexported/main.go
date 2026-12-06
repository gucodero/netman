package main

import (
	"context"
	"net/http"

	"github.com/gucodero/netman"
	_ "github.com/gucodero/netman/gen/testdata/unexported/items"
)

func main() { netman.Run() }

func NewmanScope(ctx context.Context, r *http.Request) {}
