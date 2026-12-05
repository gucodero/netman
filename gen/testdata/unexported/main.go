package main

import (
	"context"
	"net/http"
	"os"

	_ "github.com/gucodero/netman/gen/testdata/unexported/items"
)

func main() { os.Exit(serve()) }

func NewmanScope(ctx context.Context, r *http.Request) {}
