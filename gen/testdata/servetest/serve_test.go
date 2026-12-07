package main

import "testing"

// TestServe uses the generated serve without calling it: it is NT011 too.
func TestServe(t *testing.T) {
	f := serve
	_ = f
}

// TestLocal declares a serve of its own, which is not the generated one.
func TestLocal(t *testing.T) {
	serve := func() int { return 0 }
	if serve() != 0 {
		t.Fail()
	}
}
