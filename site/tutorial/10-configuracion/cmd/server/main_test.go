package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestCreateUpdateDelete(t *testing.T) {
	c := newNetmanClient()
	c.Header.Set("Authorization", "Bearer ana-token") // va en cada petición de c
	created, err := c.TasksControllerCreate(api.CreateTaskIn{Body: api.CreateTaskBody{Title: "Probar netman"}})
	if err != nil || created.ID == 0 || created.Priority != "normal" {
		t.Fatalf("Create: %+v, %v", created, err)
	}
	done := true
	updated, err := c.TasksControllerUpdate(api.UpdateTaskIn{ID: created.ID, Body: api.UpdateTaskBody{Done: &done}})
	if err != nil || !updated.Done || updated.Title != "Probar netman" {
		t.Fatalf("Update: %+v, %v", updated, err)
	}
	if _, err := c.TasksControllerDelete(api.DeleteTaskIn{ID: created.ID}); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, err = c.TasksControllerDelete(api.DeleteTaskIn{ID: created.ID})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusNotFound {
		t.Errorf("Delete twice: want a 404, got %v", err)
	}
}

func TestValidation(t *testing.T) {
	c := newNetmanClient()
	c.Header.Set("Authorization", "Bearer ana-token") // va en cada petición de c
	_, err := c.TasksControllerCreate(api.CreateTaskIn{Body: api.CreateTaskBody{Priority: "urgent", Tags: []string{"casa", ""}}})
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
	_, err := c.TasksControllerCreate(api.CreateTaskIn{Body: api.CreateTaskBody{Title: "Comprar café"}})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusConflict {
		t.Errorf("duplicate title: want a 409, got %v", err)
	}
	_, err = c.TasksControllerDelete(api.DeleteTaskIn{ID: 3})
	if !errors.As(err, &p) || p.Type != "https://example.com/problems/task-not-done" {
		t.Errorf("pending task: want task-not-done, got %v", err)
	}
}

func TestGuard(t *testing.T) {
	body := api.CreateTaskBody{Title: "Sin permiso"}
	c := newNetmanClient()
	_, err := c.TasksControllerCreate(api.CreateTaskIn{Body: body})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusUnauthorized {
		t.Errorf("without a token: want a 401, got %v", err)
	}
	c.Header.Set("Authorization", "Bearer luis-token")
	_, err = c.TasksControllerCreate(api.CreateTaskIn{Body: body})
	if !errors.As(err, &p) || p.Status != http.StatusForbidden {
		t.Errorf("a reader: want a 403, got %v", err)
	}
}

// TestMiddlewares ejecuta el router en memoria para comprobar las cabeceras que ponen los middlewares.
func TestMiddlewares(t *testing.T) {
	handler := netman.Handler(netman.Config{}, netmanHandler())
	for _, path := range []string{"/tasks", "/tasks/1"} {
		resp := httptest.NewRecorder()
		handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, path, nil))
		if got := resp.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q", path, got)
		}
		if got := resp.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("%s: Access-Control-Allow-Origin %q", path, got)
		}
	}
	// El middleware del controller envuelve también a los guards, y el de
	// las rutas que leen no está en POST.
	req := httptest.NewRequest(http.MethodPost, "/tasks", strings.NewReader(`{"title":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, req)
	if resp.Code != http.StatusUnauthorized || resp.Header().Get("Cache-Control") != "no-store" ||
		resp.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("POST without a token: %d %v", resp.Code, resp.Header())
	}
}

// TestConfig revisa NetmanConfig: newNetmanClient usa la misma
// configuración, así que ve el límite del cuerpo y el middleware global.
func TestConfig(t *testing.T) {
	c := newNetmanClient()
	c.Header.Set("Authorization", "Bearer ana-token")
	big := api.CreateTaskBody{Title: strings.Repeat("x", 2<<10)}
	_, err := c.TasksControllerCreate(api.CreateTaskIn{Body: big})
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over 1 KiB: want a 413, got %v", err)
	}

	cfg, err := netmanConfig()
	if err != nil {
		t.Fatal(err)
	}
	handler := netman.Handler(cfg, netmanHandler())
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	if got := resp.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options %q", got)
	}
}
