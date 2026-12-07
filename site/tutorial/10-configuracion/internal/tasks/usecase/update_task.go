package usecase

import (
	"context"

	"example.com/tareas/internal/tasks/domain"
)

// UpdateTaskInput contiene el id y los cambios solicitados.
type UpdateTaskInput struct {
	ID       int64
	Title    *string
	Done     *bool
	Priority *string
}

// UpdateTaskUseCase modifica una tarea existente.
type UpdateTaskUseCase struct {
	tasks domain.TaskRepository
}

// Execute carga la tarea, aplica los cambios presentes y la guarda.
func (u *UpdateTaskUseCase) Execute(ctx context.Context, in UpdateTaskInput) (domain.Task, error) {
	task, err := u.tasks.Find(ctx, in.ID)
	if err != nil {
		return domain.Task{}, err
	}
	if in.Title != nil {
		task.Title = *in.Title
	}
	if in.Done != nil {
		task.Done = *in.Done
	}
	if in.Priority != nil {
		task.Priority = *in.Priority
	}
	return u.tasks.Update(ctx, task)
}
