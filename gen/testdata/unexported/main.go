package main

import (
	"github.com/gucodero/netman"
	_ "github.com/gucodero/netman/gen/testdata/unexported/items"
)

func main() { netman.Run() }
