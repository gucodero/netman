package api

import (
	"context"

	"slices"

	"example.com/tareas/internal/tasks/domain"
	"example.com/tareas/internal/tasks/usecase"
)

// TasksController atiende las rutas de las tareas.
//
//netman:prefix /tasks
//netman:use NoStoreMiddleware
type TasksController struct {
	tasks  domain.TaskRepository
	create *usecase.CreateTaskUseCase
	update *usecase.UpdateTaskUseCase
	delete *usecase.DeleteTaskUseCase
}

// List devuelve las tareas pendientes, ordenadas por id.
//
// Con ?done=true devuelve las completadas. Cada ?tag deja solo las que
// tienen esa etiqueta, y la cabecera X-Limit dice cuántas devolver, hasta 50.
//
//netman:mcp
//netman:get /
//netman:use AllowAnyOrigin
func (c *TasksController) List(ctx context.Context, in ListTasksIn) ([]Task, error) {
	out := []Task{}
	for _, task := range c.tasks.List(ctx) {
		if task.Done != in.Done || !hasAll(task.Tags, in.Tags) {
			continue
		}
		if in.Limit > 0 && len(out) == in.Limit {
			break
		}
		out = append(out, toOut(task))
	}
	return out, nil
}

// Get devuelve una tarea por su id.
//
//netman:get /{id}
//netman:use AllowAnyOrigin
func (c *TasksController) Get(ctx context.Context, in GetTaskIn) (Task, error) {
	task, err := c.tasks.Find(ctx, in.ID)
	return toOut(task), problem(err)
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
	task, err := c.create.Execute(ctx, in.toInput())
	return toOut(task), problem(err)
}

// Update cambia una tarea.
//
// Solo cambian los campos que trae el cuerpo.
//
//netman:patch /{id}
//netman:use AuthGuard
func (c *TasksController) Update(ctx context.Context, in UpdateTaskIn) (Task, error) {
	task, err := c.update.Execute(ctx, in.toInput())
	return toOut(task), problem(err)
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
	return struct{}{}, problem(c.delete.Execute(ctx, in.toInput()))
}

func hasAll(have, want []string) bool {
	for _, tag := range want {
		if !slices.Contains(have, tag) {
			return false
		}
	}
	return true
}
