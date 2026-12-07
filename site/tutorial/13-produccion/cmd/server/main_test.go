package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gucodero/netman"

	"example.com/tareas/internal/tasks/api"
	"example.com/tareas/internal/tasks/data"
	"example.com/tareas/internal/tasks/data/datasource"
	"example.com/tareas/internal/tasks/domain"
)

// newEditor devuelve un cliente con el token de un editor: c.Header va en
// cada petición del cliente.
func newEditor() *netmanClient {
	c := newNetmanClient()
	c.Header.Set("Authorization", "Bearer ana-token")
	return c
}

// problem devuelve el *netman.Problem de err, o falla la prueba si err no
// es uno con ese status.
func problem(t *testing.T, err error, status int) *netman.Problem {
	t.Helper()
	var p *netman.Problem
	if !errors.As(err, &p) || p.Status != status {
		t.Fatalf("want a %d, got %v", status, err)
	}
	return p
}

// newRepository devuelve un repositorio solo de la prueba, que reemplaza al
// de la app mientras dura: las rutas lo usan mediante la interfaz
// del dominio. Los cambios quedan aislados de las demás pruebas.
func newRepository(t *testing.T) *data.TaskRepository {
	source := datasource.NewTaskLocalDataSource()
	repo := data.NewTaskRepository(source)
	newmanReplace(t).TaskRepositoryAsTaskRepository(repo)
	return repo
}

func TestList(t *testing.T) {
	newRepository(t)
	c := newNetmanClient()

	pending, err := c.TasksControllerList(api.ListTasksIn{})
	if err != nil || len(pending) != 2 || pending[0].ID != 2 {
		t.Errorf("pending: %+v, %v", pending, err)
	}
	done, err := c.TasksControllerList(api.ListTasksIn{Done: true})
	if err != nil || len(done) != 1 || done[0].ID != 1 {
		t.Errorf("done: %+v, %v", done, err)
	}
	// Tags va en la query (?tag=netman&tag=go) y Limit en la cabecera X-Limit.
	got, err := c.TasksControllerList(api.ListTasksIn{Tags: []string{"netman", "go"}, Limit: 1})
	if err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Errorf("tags and limit: %+v, %v", got, err)
	}

	_, err = c.TasksControllerList(api.ListTasksIn{Limit: 500})
	p := problem(t, err, http.StatusUnprocessableEntity)
	if e := p.Errors[0]; e.In != "header" || e.Name != "X-Limit" || e.Rule != "max" {
		t.Errorf("limit: %+v", e)
	}
}

func TestGet(t *testing.T) {
	newRepository(t)
	c := newNetmanClient()

	got, err := c.TasksControllerGet(api.GetTaskIn{ID: 3})
	if err != nil || got.Title != "Comprar café" {
		t.Errorf("got %+v, %v", got, err)
	}
	_, err = c.TasksControllerGet(api.GetTaskIn{ID: 42})
	if p := problem(t, err, http.StatusNotFound); p.Detail != "task 42 does not exist" {
		t.Errorf("detail %q", p.Detail)
	}
}

func TestCreate(t *testing.T) {
	repo := newRepository(t)
	c := newEditor()

	created, err := c.TasksControllerCreate(api.CreateTaskIn{Body: api.CreateTaskBody{Title: "Probar netman", Tags: []string{"go"}}})
	if err != nil || created.ID != 4 || created.Priority != "normal" {
		t.Fatalf("Create: %+v, %v", created, err)
	}
	if _, err := repo.Find(context.Background(), created.ID); err != nil {
		t.Error("the task is not in the repository of the test")
	}

	_, err = c.TasksControllerCreate(api.CreateTaskIn{Body: api.CreateTaskBody{Title: "Probar netman"}})
	problem(t, err, http.StatusConflict)

	_, err = c.TasksControllerCreate(api.CreateTaskIn{Body: api.CreateTaskBody{Priority: "urgent", Tags: []string{"casa", ""}}})
	p := problem(t, err, http.StatusUnprocessableEntity)
	var pointers []string
	for _, e := range p.Errors {
		pointers = append(pointers, e.Pointer)
	}
	if got := strings.Join(pointers, " "); got != "#/title #/priority #/tags/1" {
		t.Errorf("pointers: %s", got)
	}
}

func TestUpdateDelete(t *testing.T) {
	repo := newRepository(t)
	c := newEditor()

	_, err := c.TasksControllerDelete(api.DeleteTaskIn{ID: 3})
	if p := problem(t, err, http.StatusConflict); p.Type != "https://example.com/problems/task-not-done" {
		t.Errorf("type %q", p.Type)
	}

	done := true
	updated, err := c.TasksControllerUpdate(api.UpdateTaskIn{ID: 3, Body: api.UpdateTaskBody{Done: &done}})
	if err != nil || !updated.Done || updated.Title != "Comprar café" {
		t.Fatalf("Update: %+v, %v", updated, err)
	}
	if _, err := c.TasksControllerDelete(api.DeleteTaskIn{ID: 3}); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	var missing *domain.TaskNotFoundError
	if _, err := repo.Find(context.Background(), 3); !errors.As(err, &missing) {
		t.Errorf("Find after Delete: want task not found, got %v", err)
	}
	_, err = c.TasksControllerDelete(api.DeleteTaskIn{ID: 3})
	problem(t, err, http.StatusNotFound)
}

func TestGuard(t *testing.T) {
	newRepository(t)
	in := api.CreateTaskIn{Body: api.CreateTaskBody{Title: "Sin permiso"}}

	c := newNetmanClient()
	_, err := c.TasksControllerCreate(in)
	problem(t, err, http.StatusUnauthorized)

	c.Header.Set("Authorization", "Bearer luis-token")
	_, err = c.TasksControllerCreate(in)
	problem(t, err, http.StatusForbidden)
}

// TestConfig revisa NetmanConfig: newNetmanClient usa la misma
// configuración, así que ve el límite del cuerpo.
func TestConfig(t *testing.T) {
	newRepository(t)
	big := api.CreateTaskBody{Title: strings.Repeat("x", 2<<10)}
	_, err := newEditor().TasksControllerCreate(api.CreateTaskIn{Body: big})
	problem(t, err, http.StatusRequestEntityTooLarge)
}

// TestHeaders ejecuta la app en memoria para comprobar las cabeceras de los middlewares, que el cliente no devuelve.
func TestHeaders(t *testing.T) {
	cfg, err := netmanConfig()
	if err != nil {
		t.Fatal(err)
	}
	handler := netman.Handler(cfg, netmanHandler())
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/tasks", nil))
	for name, want := range map[string]string{
		"X-Frame-Options":             "DENY",     // de NetmanConfig
		"Cache-Control":               "no-store", // del controller
		"Access-Control-Allow-Origin": "*",        // de la ruta
	} {
		if got := resp.Header().Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// TestOpenAPI revisa que //netman:openapi sirva openapi.json tal como está
// en el repositorio.
func TestOpenAPI(t *testing.T) {
	handler := netman.Handler(netman.Config{}, netmanHandler())
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	got := resp.Body.String()
	want, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Code != http.StatusOK || got != string(want) {
		t.Errorf("%d: %.80s", resp.Code, got)
	}
}

func TestHealth(t *testing.T) {
	got, err := newNetmanClient().HealthControllerCheck(struct{}{})
	if err != nil || got.Status != "ok" {
		t.Errorf("got %+v, %v", got, err)
	}
}
