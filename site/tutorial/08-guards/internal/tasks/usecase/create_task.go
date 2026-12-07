package usecase

import (
	"context"

	"example.com/tareas/internal/tasks/domain"
)

// CreateTaskInput contiene los datos de una tarea nueva.
type CreateTaskInput struct {
	Title    string
	Priority string
	Tags     []string
}

// CreateTaskUseCase crea una tarea.
type CreateTaskUseCase struct {
	tasks domain.TaskRepository
}

// Execute asigna la prioridad por defecto y guarda la tarea.
func (u *CreateTaskUseCase) Execute(ctx context.Context, in CreateTaskInput) (domain.Task, error) {
	task := domain.Task{Title: in.Title, Priority: in.Priority, Tags: in.Tags}
	if task.Priority == "" {
		task.Priority = "normal"
	}
	return u.tasks.Insert(ctx, task)
}
