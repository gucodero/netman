package domain

// Task representa una tarea y contiene su regla de borrado.
type Task struct {
	ID       int64
	Title    string
	Done     bool
	Priority string
	Tags     []string
}

// CheckDeletion permite borrar solo las tareas completadas.
func (t Task) CheckDeletion() error {
	if !t.Done {
		return &TaskNotDoneError{ID: t.ID}
	}
	return nil
}
