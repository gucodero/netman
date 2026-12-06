package main_test

import (
	"testing"

	. "github.com/gucodero/netman"
)

// TestExternal registers an application from the external test package,
// which is linked with the package and its init: it is NT014 too.
func TestExternal(t *testing.T) {
	var app App
	Register(app)
}
