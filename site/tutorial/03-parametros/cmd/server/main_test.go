package main

import (
	"errors"
	"net/http"
	"testing"

	"github.com/gucodero/netman"

	"example.com/tareas/internal/tasks/api"
)

// TestList llama a la ruta en memoria con netmanClient, de
// netman_gen_test.go: los campos de In van como parámetros de la petición.
func TestList(t *testing.T) {
	c := newNetmanClient()
	got, err := c.TasksControllerList(api.ListTasksIn{Tags: []string{"netman"}})
	if err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("pending: got %+v, %v", got, err)
	}
	got, err = c.TasksControllerList(api.ListTasksIn{Done: true})
	if err != nil || len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("done: got %+v, %v", got, err)
	}
}

func TestGet(t *testing.T) {
	c := newNetmanClient()
	got, err := c.TasksControllerGet(api.GetTaskIn{ID: 3})
	if err != nil || got.Title != "Comprar café" {
		t.Fatalf("got %+v, %v", got, err)
	}
	_, err = c.TasksControllerGet(api.GetTaskIn{ID: 42})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusNotFound {
		t.Errorf("want a 404, got %v", err)
	}
}
