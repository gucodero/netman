package domain

import "fmt"

// TaskNotFoundError indica que el id solicitado no existe.
type TaskNotFoundError struct{ ID int64 }

// Error devuelve el detalle del error.
func (e *TaskNotFoundError) Error() string {
	return fmt.Sprintf("task %d does not exist", e.ID)
}

// TaskNotDoneError indica que la tarea todavía está pendiente.
type TaskNotDoneError struct{ ID int64 }

// Error devuelve el detalle del error.
func (e *TaskNotDoneError) Error() string {
	return fmt.Sprintf("task %d is not done; complete it before deleting it", e.ID)
}

// TitleTakenError identifica la tarea que ya tiene el título solicitado.
type TitleTakenError struct {
	ID    int64
	Title string
}

// Error devuelve el detalle del error.
func (e *TitleTakenError) Error() string {
	return fmt.Sprintf("task %d has title %q: title taken", e.ID, e.Title)
}
