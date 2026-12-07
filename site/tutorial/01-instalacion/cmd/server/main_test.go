package main

import (
	"errors"
	"net/http"
	"testing"

	"github.com/gucodero/netman"

	"example.com/tareas/internal/hello/api"
)

// TestGreet calls the route in memory with netmanClient, from
// netman_gen_test.go.
func TestGreet(t *testing.T) {
	client := newNetmanClient()
	for _, c := range []struct {
		shout bool
		want  string
	}{
		{false, "Hello, Ada!"},
		{true, "HELLO, ADA!"},
	} {
		got, err := client.HelloControllerGreet(api.GreetIn{Name: "Ada", Shout: c.shout})
		if err != nil || got.Message != c.want {
			t.Errorf("shout=%t: got %+v, %v, want %q", c.shout, got, err, c.want)
		}
	}

	_, err := client.HelloControllerGreet(api.GreetIn{Name: "nobody"})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusNotFound || p.Detail != "nobody is not here" {
		t.Errorf("want a 404, got %v", err)
	}
}
