// Package tasks sirve las tareas: el recurso de la API.
package tasks

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"sync"

	"github.com/gucodero/netman"
)

// Task es una tarea de la lista.
type Task struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Done     bool     `json:"done"`
	Priority string   `json:"priority"`
	Tags     []string `json:"tags,omitempty"`
}

// TasksController atiende las rutas de las tareas. Por ahora las guarda él
// mismo, en memoria: newman lo crea una sola vez (es singleton), así que
// todas las peticiones ven el mismo mapa, y el mutex lo protege.
type TasksController struct {
	mu    sync.Mutex     `newman:"-"`
	tasks map[int64]Task `newman:"-"`
	next  int64          `newman:"-"`
}

// Init corre una vez, después de que newman crea el controller: deja unas
// tareas de ejemplo.
func (c *TasksController) Init() {
	c.tasks = map[int64]Task{}
	c.next = 1
	for _, t := range []Task{
		{Title: "Instalar netman", Done: true, Priority: "high", Tags: []string{"netman"}},
		{Title: "Escribir el primer controller", Priority: "normal", Tags: []string{"netman", "go"}},
		{Title: "Comprar café", Priority: "low", Tags: []string{"casa"}},
	} {
		t.ID = c.next
		c.next++
		c.tasks[t.ID] = t
	}
}

// ListTasksIn son los filtros de List: cada campo dice de dónde sale y, con
// validate, qué valores acepta.
type ListTasksIn struct {
	Done  bool     `query:"done"`                             // ?done=true: las completadas; sin él, las pendientes
	Tags  []string `query:"tag"`                              // ?tag=a&tag=b: las que tienen todas esas etiquetas
	Limit int      `header:"X-Limit" validate:"min=0,max=50"` // cuántas como máximo; 0 es todas
}

// List devuelve las tareas pendientes, o las completadas con ?done=true,
// ordenadas por id.
//
//netman:get /tasks
func (c *TasksController) List(ctx context.Context, in ListTasksIn) ([]Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Task{}
	for _, id := range slices.Sorted(maps.Keys(c.tasks)) {
		t := c.tasks[id]
		if t.Done != in.Done || !hasAll(t.Tags, in.Tags) {
			continue
		}
		if in.Limit > 0 && len(out) == in.Limit {
			break
		}
		out = append(out, t)
	}
	return out, nil
}

// hasAll dice si have tiene todas las etiquetas de want.
func hasAll(have, want []string) bool {
	for _, tag := range want {
		if !slices.Contains(have, tag) {
			return false
		}
	}
	return true
}

// GetTaskIn lee el id del path: el campo con path:"id" es el {id} de la ruta.
type GetTaskIn struct {
	ID int64 `path:"id" validate:"min=1"`
}

// Get devuelve una tarea.
//
//netman:get /tasks/{id}
func (c *TasksController) Get(ctx context.Context, in GetTaskIn) (Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.tasks[in.ID]
	if !ok {
		return Task{}, netman.NotFound("task %d does not exist", in.ID)
	}
	return t, nil
}

// CreateTaskIn es la petición de Create: el campo Body siempre es el JSON
// del cuerpo.
type CreateTaskIn struct {
	Body CreateTaskBody
}

// CreateTaskBody es la tarea nueva.
type CreateTaskBody struct {
	Title    string   `json:"title" validate:"required,max=100"`
	Priority string   `json:"priority" validate:"omitempty,oneof=low normal high"` // "normal" si no viene
	Tags     []string `json:"tags" validate:"max=5,dive,required,max=20"`          // dive: lo que sigue vale para cada etiqueta
}

// Create agrega una tarea y responde 201 con ella.
//
//netman:post /tasks
//netman:status 201
func (c *TasksController) Create(ctx context.Context, in CreateTaskIn) (Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := Task{ID: c.next, Title: in.Body.Title, Priority: in.Body.Priority, Tags: in.Body.Tags}
	if t.Priority == "" {
		t.Priority = "normal"
	}
	if err := c.save(t); err != nil {
		return Task{}, saveError(err, t.Title)
	}
	c.next++
	return t, nil
}

// UpdateTaskIn junta el id del path y el cuerpo.
type UpdateTaskIn struct {
	ID   int64 `path:"id" validate:"min=1"`
	Body UpdateTaskBody
}

// UpdateTaskBody tiene punteros: un campo que no viene en el JSON queda en
// nil, y la tarea lo conserva. Las reglas valen para lo que apuntan, cuando
// viene.
type UpdateTaskBody struct {
	Title    *string `json:"title" validate:"min=1,max=100"`
	Done     *bool   `json:"done"`
	Priority *string `json:"priority" validate:"oneof=low normal high"`
}

// Update cambia los campos que trae el cuerpo.
//
//netman:patch /tasks/{id}
func (c *TasksController) Update(ctx context.Context, in UpdateTaskIn) (Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.tasks[in.ID]
	if !ok {
		return Task{}, netman.NotFound("task %d does not exist", in.ID)
	}
	if in.Body.Title != nil {
		t.Title = *in.Body.Title
	}
	if in.Body.Done != nil {
		t.Done = *in.Body.Done
	}
	if in.Body.Priority != nil {
		t.Priority = *in.Body.Priority
	}
	if err := c.save(t); err != nil {
		return Task{}, saveError(err, t.Title)
	}
	return t, nil
}

// DeleteTaskIn es la petición de Delete: DELETE no lleva cuerpo.
type DeleteTaskIn struct {
	ID int64 `path:"id" validate:"min=1"`
}

// Delete borra una tarea completada. Con 204 la respuesta no tiene cuerpo: el handler
// devuelve struct{}.
//
//netman:delete /tasks/{id}
//netman:status 204
func (c *TasksController) Delete(ctx context.Context, in DeleteTaskIn) (struct{}, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.tasks[in.ID]
	if !ok {
		return struct{}{}, netman.NotFound("task %d does not exist", in.ID)
	}
	if !t.Done {
		return struct{}{}, taskNotDone(t.ID)
	}
	delete(c.tasks, in.ID)
	return struct{}{}, nil
}

// errTitleTaken es el error de save cuando otra tarea tiene el mismo título.
var errTitleTaken = errors.New("title taken")

// save guarda t si ninguna otra tarea tiene su título. Se llama con el
// mutex tomado.
func (c *TasksController) save(t Task) error {
	for _, other := range c.tasks {
		if other.ID != t.ID && other.Title == t.Title {
			return fmt.Errorf("task %d has title %q: %w", other.ID, t.Title, errTitleTaken)
		}
	}
	c.tasks[t.ID] = t
	return nil
}

// saveError convierte un error de save en el de la respuesta.
func saveError(err error, title string) error {
	if errors.Is(err, errTitleTaken) {
		// El cliente ve el 409; la causa, con el id de la otra tarea, queda
		// en la línea de log de la petición.
		return netman.Conflict("a task titled %q already exists", title).WithCause(err)
	}
	return err // cualquier otro error es un 500 sin detalles para el cliente
}

// taskNotDone es un *netman.Problem propio: con Type y Title, el cliente
// distingue este 409 de los demás sin leer el detalle.
func taskNotDone(id int64) *netman.Problem {
	return &netman.Problem{
		Status: http.StatusConflict,
		Type:   "https://example.com/problems/task-not-done",
		Title:  "Task not done",
		Detail: fmt.Sprintf("task %d is not done; complete it before deleting it", id),
	}
}
