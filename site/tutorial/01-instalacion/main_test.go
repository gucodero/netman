package main

import (
	"errors"
	"net/http"
	"testing"

	"github.com/gucodero/netman"

	"example.com/tareas/hello"
)

// TestGreet calls the route in memory with netmanClient, from
// netman_gen_test.go.
func TestGreet(t *testing.T) {
	c := newNetmanClient()
	got, err := c.HelloControllerGreet(hello.GreetIn{Name: "Ada", Shout: true})
	if err != nil || got.Message != "HELLO, ADA!" {
		t.Fatalf("got %+v, %v", got, err)
	}

	_, err = c.HelloControllerGreet(hello.GreetIn{Name: "nobody"})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusNotFound {
		t.Errorf("want a 404, got %v", err)
	}
}
