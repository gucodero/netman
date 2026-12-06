package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gucodero/netman"

	"example.com/tareas/tasks"
)

// TestList llama a la ruta en memoria con netmanClient, de
// netman_gen_test.go: los campos de In van como parámetros de la petición.
func TestList(t *testing.T) {
	c := newNetmanClient()
	got, err := c.TasksControllerList(tasks.ListTasksIn{Tags: []string{"netman"}})
	if err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("pending: got %+v, %v", got, err)
	}
	got, err = c.TasksControllerList(tasks.ListTasksIn{Done: true})
	if err != nil || len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("done: got %+v, %v", got, err)
	}
}

func TestGet(t *testing.T) {
	c := newNetmanClient()
	got, err := c.TasksControllerGet(tasks.GetTaskIn{ID: 3})
	if err != nil || got.Title != "Comprar café" {
		t.Fatalf("got %+v, %v", got, err)
	}
	_, err = c.TasksControllerGet(tasks.GetTaskIn{ID: 42})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusNotFound {
		t.Errorf("want a 404, got %v", err)
	}
}

func TestCreateUpdateDelete(t *testing.T) {
	c := newNetmanClient()
	c.Header.Set("Authorization", "Bearer ana-token") // va en cada petición de c
	created, err := c.TasksControllerCreate(tasks.CreateTaskIn{Body: tasks.CreateTaskBody{Title: "Probar netman"}})
	if err != nil || created.ID == 0 || created.Priority != "normal" {
		t.Fatalf("Create: %+v, %v", created, err)
	}
	done := true
	updated, err := c.TasksControllerUpdate(tasks.UpdateTaskIn{ID: created.ID, Body: tasks.UpdateTaskBody{Done: &done}})
	if err != nil || !updated.Done || updated.Title != "Probar netman" {
		t.Fatalf("Update: %+v, %v", updated, err)
	}
	if _, err := c.TasksControllerDelete(tasks.DeleteTaskIn{ID: created.ID}); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err = c.TasksControllerDelete(tasks.DeleteTaskIn{ID: created.ID})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusNotFound {
		t.Errorf("Delete twice: want a 404, got %v", err)
	}
}

func TestValidation(t *testing.T) {
	c := newNetmanClient()
	c.Header.Set("Authorization", "Bearer ana-token") // va en cada petición de c
	_, err := c.TasksControllerCreate(tasks.CreateTaskIn{Body: tasks.CreateTaskBody{Priority: "urgent", Tags: []string{"casa", ""}}})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusUnprocessableEntity || len(p.Errors) != 3 {
		t.Fatalf("want a 422 with 3 errors, got %v", err)
	}
	if e := p.Errors[2]; e.Pointer != "#/tags/1" || e.Rule != "required" {
		t.Errorf("third error: %+v", e)
	}
}

func TestConflicts(t *testing.T) {
	c := newNetmanClient()
	c.Header.Set("Authorization", "Bearer ana-token") // va en cada petición de c
	_, err := c.TasksControllerCreate(tasks.CreateTaskIn{Body: tasks.CreateTaskBody{Title: "Comprar café"}})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusConflict {
		t.Errorf("duplicate title: want a 409, got %v", err)
	}
	_, err = c.TasksControllerDelete(tasks.DeleteTaskIn{ID: 3})
	if !errors.As(err, &p) || p.Type != "https://example.com/problems/task-not-done" {
		t.Errorf("pending task: want task-not-done, got %v", err)
	}
}

func TestGuard(t *testing.T) {
	body := tasks.CreateTaskBody{Title: "Sin permiso"}
	c := newNetmanClient()
	_, err := c.TasksControllerCreate(tasks.CreateTaskIn{Body: body})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusUnauthorized {
		t.Errorf("without a token: want a 401, got %v", err)
	}
	c.Header.Set("Authorization", "Bearer luis-token")
	_, err = c.TasksControllerCreate(tasks.CreateTaskIn{Body: body})
	if !errors.As(err, &p) || p.Status != http.StatusForbidden {
		t.Errorf("a reader: want a 403, got %v", err)
	}
}

// TestMiddlewares sirve el router en un servidor de prueba, como
// netman.Run, para ver las cabeceras que ponen los middlewares.
func TestMiddlewares(t *testing.T) {
	srv := httptest.NewServer(netman.Handler(netman.Config{}, netmanHandler()))
	defer srv.Close()
	for _, path := range []string{"/tasks", "/tasks/1"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q", path, got)
		}
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("%s: Access-Control-Allow-Origin %q", path, got)
		}
	}
	// El middleware del controller envuelve también a los guards, y el de
	// las rutas que leen no está en POST.
	resp, err := http.Post(srv.URL+"/tasks", "application/json", strings.NewReader(`{"title":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("Cache-Control") != "no-store" ||
		resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("POST without a token: %d %v", resp.StatusCode, resp.Header)
	}
}

// TestConfig revisa NetmanConfig: newNetmanClient usa la misma
// configuración, así que ve el límite del cuerpo y el middleware global.
func TestConfig(t *testing.T) {
	c := newNetmanClient()
	c.Header.Set("Authorization", "Bearer ana-token")
	big := tasks.CreateTaskBody{Title: strings.Repeat("x", 2<<10)}
	_, err := c.TasksControllerCreate(tasks.CreateTaskIn{Body: big})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over 1 KiB: want a 413, got %v", err)
	}

	cfg, err := netmanConfig()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(netman.Handler(cfg, netmanHandler()))
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/tasks")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options %q", got)
	}
}
