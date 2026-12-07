package data

import (
	"context"

	"example.com/tareas/internal/tasks/data/datasource"
	"example.com/tareas/internal/tasks/domain"
)

// TaskRepository implementa el repositorio de tareas con la fuente local.
//
//newman:bind domain.TaskRepository
type TaskRepository struct {
	local *datasource.TaskLocalDataSource
}

// List devuelve todas las tareas ordenadas por id.
func (r *TaskRepository) List(ctx context.Context) []domain.Task {
	return r.local.List(ctx)
}

// Find busca una tarea por su id.
func (r *TaskRepository) Find(ctx context.Context, id int64) (domain.Task, error) {
	return r.local.Find(ctx, id)
}

// Insert guarda una tarea nueva y le asigna su id.
func (r *TaskRepository) Insert(ctx context.Context, task domain.Task) (domain.Task, error) {
	return r.local.Insert(ctx, task)
}

// Update guarda los cambios de una tarea existente.
func (r *TaskRepository) Update(ctx context.Context, task domain.Task) (domain.Task, error) {
	return r.local.Update(ctx, task)
}

// Remove borra una tarea por su id.
func (r *TaskRepository) Remove(ctx context.Context, id int64) error {
	return r.local.Remove(ctx, id)
}
