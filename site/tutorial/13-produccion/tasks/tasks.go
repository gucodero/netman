// Package tasks sirve las tareas: el recurso de la API.
package tasks

import "context"

// Task es una tarea de la lista.
type Task struct {
	ID       int64    `json:"id"`
	Title    string   `json:"title"`
	Done     bool     `json:"done"`
	Priority string   `json:"priority"`
	Tags     []string `json:"tags,omitempty"`
}

// TasksController atiende las rutas de las tareas: lee la petición y deja
// el trabajo a TasksService. Su campo es una dependencia: newman le pasa el
// service al crearlo. Sus rutas van bajo /tasks, y ninguna de sus
// respuestas se guarda en caché.
//
//netman:prefix /tasks
//netman:use NoStoreMiddleware
type TasksController struct {
	tasks *TasksService
}

// ListTasksIn son los filtros de List: cada campo dice de dónde sale y, con
// validate, qué valores acepta.
type ListTasksIn struct {
	Done  bool     `query:"done"`                             // ?done=true: las completadas; sin él, las pendientes
	Tags  []string `query:"tag"`                              // ?tag=a&tag=b: las que tienen todas esas etiquetas
	Limit int      `header:"X-Limit" validate:"min=0,max=50"` // cuántas como máximo; 0 es todas
}

// List devuelve las tareas pendientes, ordenadas por id.
//
// Con ?done=true devuelve las completadas. Cada ?tag deja solo las que
// tienen esa etiqueta, y la cabecera X-Limit dice cuántas devolver, hasta 50.
//
//netman:get /
//netman:use AllowAnyOrigin
func (c *TasksController) List(ctx context.Context, in ListTasksIn) ([]Task, error) {
	return c.tasks.List(in.Done, in.Tags, in.Limit), nil
}

// GetTaskIn lee el id del path: el campo con path:"id" es el {id} de la ruta.
type GetTaskIn struct {
	ID int64 `path:"id" validate:"min=1"`
}

// Get devuelve una tarea por su id.
//
//netman:get /{id}
//netman:use AllowAnyOrigin
func (c *TasksController) Get(ctx context.Context, in GetTaskIn) (Task, error) {
	return c.tasks.Get(in.ID)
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

// Create agrega una tarea.
//
// Sin priority, la tarea es normal. Dos tareas no pueden tener el mismo
// título.
//
//netman:post /
//netman:status 201
//netman:use AuthGuard
func (c *TasksController) Create(ctx context.Context, in CreateTaskIn) (Task, error) {
	return c.tasks.Create(in.Body)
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

// Update cambia una tarea.
//
// Solo cambian los campos que trae el cuerpo.
//
//netman:patch /{id}
//netman:use AuthGuard
func (c *TasksController) Update(ctx context.Context, in UpdateTaskIn) (Task, error) {
	return c.tasks.Update(in.ID, in.Body)
}

// DeleteTaskIn es la petición de Delete: DELETE no lleva cuerpo.
type DeleteTaskIn struct {
	ID int64 `path:"id" validate:"min=1"`
}

// Delete borra una tarea completada.
//
// Una tarea pendiente no se borra: la respuesta es un 409 de tipo
// https://example.com/problems/task-not-done.
//
//netman:delete /{id}
//netman:status 204
//netman:use AuthGuard
func (c *TasksController) Delete(ctx context.Context, in DeleteTaskIn) (struct{}, error) {
	return struct{}{}, c.tasks.Delete(in.ID)
}
