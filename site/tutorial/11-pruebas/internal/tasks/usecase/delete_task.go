package usecase

import (
	"context"

	"example.com/tareas/internal/tasks/domain"
)

// DeleteTaskInput identifica la tarea que se quiere borrar.
type DeleteTaskInput struct {
	ID int64
}

// DeleteTaskUseCase borra una tarea completada.
type DeleteTaskUseCase struct {
	tasks domain.TaskRepository
}

// Execute carga la tarea y la borra si cumple la regla del dominio.
func (u *DeleteTaskUseCase) Execute(ctx context.Context, in DeleteTaskInput) error {
	task, err := u.tasks.Find(ctx, in.ID)
	if err != nil {
		return err
	}
	if err := task.CheckDeletion(); err != nil {
		return err
	}
	return u.tasks.Remove(ctx, task.ID)
}
