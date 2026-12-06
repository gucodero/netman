package main

import (
	"testing"

	nm "github.com/gucodero/netman"
)

// TestRegister registers an application by the name with which the file
// imports the runtime: it is NT014, and would panic, since netman_gen.go
// registers the application first.
func TestRegister(t *testing.T) {
	nm.Register(nm.App{})
}

// TestLocal calls Register of a local nm, which is not the runtime.
func TestLocal(t *testing.T) {
	nm := struct{ Register func() }{func() {}}
	nm.Register()
}
