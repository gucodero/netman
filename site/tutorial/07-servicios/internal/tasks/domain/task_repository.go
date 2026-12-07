package domain

import "context"

// TaskRepository define las operaciones de persistencia de las tareas.
type TaskRepository interface {
	// List devuelve todas las tareas ordenadas por id.
	List(ctx context.Context) []Task
	// Find busca una tarea por su id.
	Find(ctx context.Context, id int64) (Task, error)
	// Insert guarda una tarea nueva y le asigna su id.
	Insert(ctx context.Context, task Task) (Task, error)
	// Update guarda los cambios de una tarea existente.
	Update(ctx context.Context, task Task) (Task, error)
	// Remove borra una tarea por su id.
	Remove(ctx context.Context, id int64) error
}
