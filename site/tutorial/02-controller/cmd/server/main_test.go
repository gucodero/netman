package main

import "testing"

// TestList llama a la ruta en memoria con netmanClient, de
// netman_gen_test.go.
func TestList(t *testing.T) {
	c := newNetmanClient()
	got, err := c.TasksControllerList(struct{}{})
	if err != nil || len(got) != 3 || got[0].Title != "Instalar netman" {
		t.Fatalf("got %+v, %v", got, err)
	}
}
