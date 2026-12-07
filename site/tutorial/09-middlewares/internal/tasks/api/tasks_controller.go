package api

import (
	"context"

	"slices"

	"example.com/tareas/internal/tasks/domain"
	"example.com/tareas/internal/tasks/usecase"
)

// TasksController atiende las rutas de las tareas.
//
//netman:use NoStoreMiddleware
type TasksController struct {
	tasks  domain.TaskRepository
	create *usecase.CreateTaskUseCase
	update *usecase.UpdateTaskUseCase
	delete *usecase.DeleteTaskUseCase
}

// List devuelve las tareas pendientes, o las completadas con ?done=true,
// ordenadas por id.
//
//netman:get /tasks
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

// Get devuelve una tarea.
//
//netman:get /tasks/{id}
//netman:use AllowAnyOrigin
func (c *TasksController) Get(ctx context.Context, in GetTaskIn) (Task, error) {
	task, err := c.tasks.Find(ctx, in.ID)
	return toOut(task), problem(err)
}

// Create agrega una tarea y responde 201 con ella.
//
//netman:post /tasks
//netman:status 201
//netman:use AuthGuard
func (c *TasksController) Create(ctx context.Context, in CreateTaskIn) (Task, error) {
	task, err := c.create.Execute(ctx, in.toInput())
	return toOut(task), problem(err)
}

// Update cambia los campos que trae el cuerpo.
//
//netman:patch /tasks/{id}
//netman:use AuthGuard
func (c *TasksController) Update(ctx context.Context, in UpdateTaskIn) (Task, error) {
	task, err := c.update.Execute(ctx, in.toInput())
	return toOut(task), problem(err)
}

// Delete borra una tarea completada. Con 204 la respuesta no tiene cuerpo:
// el handler devuelve struct{}.
//
//netman:delete /tasks/{id}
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
