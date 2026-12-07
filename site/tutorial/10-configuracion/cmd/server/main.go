// Command server is an HTTP API built with netman.
//
//go:generate go run github.com/gucodero/netman/cmd/netman ../../...
package main

import "github.com/gucodero/netman"

func main() { netman.Run() }
