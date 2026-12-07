package main

import (
	_ "example.com/app/internal/orders/data"
	_ "example.com/app/internal/platform"
	"github.com/gucodero/netman"
)

func main() { netman.Run() }
