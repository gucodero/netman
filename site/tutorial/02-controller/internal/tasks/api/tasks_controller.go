package api

import (
	"context"
	"maps"
	"slices"
	"sync"
)

// TasksController atiende las rutas de las tareas. Por ahora las guarda él
// mismo, en memoria: newman lo crea una sola vez (es singleton), así que
// todas las peticiones ven el mismo mapa, y el mutex lo protege.
type TasksController struct {
	mu    sync.Mutex     `newman:"-"`
	tasks map[int64]Task `newman:"-"`
}

// Init corre una vez, después de que newman crea el controller: deja unas
// tareas de ejemplo.
func (c *TasksController) Init() {
	c.tasks = map[int64]Task{}
	for i, t := range []Task{
		{Title: "Instalar netman", Done: true, Priority: "high", Tags: []string{"netman"}},
		{Title: "Escribir el primer controller", Priority: "normal", Tags: []string{"netman", "go"}},
		{Title: "Comprar café", Priority: "low", Tags: []string{"casa"}},
	} {
		t.ID = int64(i + 1)
		c.tasks[t.ID] = t
	}
}

// List devuelve todas las tareas, ordenadas por id.
//
//netman:get /tasks
func (c *TasksController) List(ctx context.Context, in struct{}) ([]Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Task{}
	for _, id := range slices.Sorted(maps.Keys(c.tasks)) {
		out = append(out, c.tasks[id])
	}
	return out, nil
}
