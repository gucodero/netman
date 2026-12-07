// Tareas es una API para llevar una lista de tareas: las lista, las crea, las
// cambia y las borra. Para escribir hace falta el token de un editor en la
// cabecera Authorization.
//
//netman:title Tareas API
//netman:version 1.0.0
//netman:openapi /openapi.json
//go:generate go run github.com/gucodero/netman/cmd/netman ../../...
package main

import "github.com/gucodero/netman"

func main() { netman.Run() }
