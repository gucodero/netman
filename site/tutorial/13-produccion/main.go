// Tareas es una API para llevar una lista de tareas: las lista, las crea, las
// cambia y las borra. Para escribir hace falta el token de un editor en la
// cabecera Authorization.
//
//netman:title Tareas API
//netman:version 1.0.0
//netman:openapi /openapi.json
//go:generate go run github.com/gucodero/netman/cmd/netman ./...
package main

import (
	"context"
	"net/http"
	"os"
)

// NewmanScope declares what each request brings: netman begins a scope of
// newman per request with these values.
func NewmanScope(ctx context.Context, r *http.Request) {}

func main() { os.Exit(serve()) }
