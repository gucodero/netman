package tasks

import (
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/gucodero/netman"
)

// TasksService tiene las reglas de las tareas: la prioridad por defecto, que
// solo se borra una tarea completada y qué responder cuando el repositorio
// falla. No sabe de HTTP salvo por los errores, que son de netman.
type TasksService struct {
	repo *TasksRepository
}

// List devuelve las tareas con ese estado y todas esas etiquetas, hasta
// limit (0 es sin límite).
func (s *TasksService) List(done bool, tags []string, limit int) []Task {
	out := []Task{}
	for _, t := range s.repo.List() {
		if t.Done != done || !hasAll(t.Tags, tags) {
			continue
		}
		if limit > 0 && len(out) == limit {
			break
		}
		out = append(out, t)
	}
	return out
}

// hasAll dice si have tiene todas las etiquetas de want.
func hasAll(have, want []string) bool {
	for _, tag := range want {
		if !slices.Contains(have, tag) {
			return false
		}
	}
	return true
}

// Get devuelve la tarea id.
func (s *TasksService) Get(id int64) (Task, error) {
	t, ok := s.repo.Find(id)
	if !ok {
		return Task{}, netman.NotFound("task %d does not exist", id)
	}
	return t, nil
}

// Create agrega una tarea, con prioridad normal si no trae una.
func (s *TasksService) Create(b CreateTaskBody) (Task, error) {
	t := Task{Title: b.Title, Priority: b.Priority, Tags: b.Tags}
	if t.Priority == "" {
		t.Priority = "normal"
	}
	saved, err := s.repo.Insert(t)
	if err != nil {
		return Task{}, saveError(err, t.Title)
	}
	return saved, nil
}

// Update cambia los campos de b que no son nil.
func (s *TasksService) Update(id int64, b UpdateTaskBody) (Task, error) {
	t, err := s.Get(id)
	if err != nil {
		return Task{}, err
	}
	if b.Title != nil {
		t.Title = *b.Title
	}
	if b.Done != nil {
		t.Done = *b.Done
	}
	if b.Priority != nil {
		t.Priority = *b.Priority
	}
	if err := s.repo.Save(t); err != nil {
		return Task{}, saveError(err, t.Title)
	}
	return t, nil
}

// Delete borra la tarea id, si está completada.
func (s *TasksService) Delete(id int64) error {
	t, err := s.Get(id)
	if err != nil {
		return err
	}
	if !t.Done {
		return taskNotDone(t.ID)
	}
	s.repo.Remove(id)
	return nil
}

// saveError convierte un error del repositorio en el de la respuesta.
func saveError(err error, title string) error {
	if errors.Is(err, errTitleTaken) {
		// El cliente ve el 409; la causa, con el id de la otra tarea, queda
		// en la línea de log de la petición.
		return netman.Conflict("a task titled %q already exists", title).WithCause(err)
	}
	return err // cualquier otro error es un 500 sin detalles para el cliente
}

// taskNotDone es un *netman.Problem propio: con Type y Title, el cliente
// distingue este 409 de los demás sin leer el detalle.
func taskNotDone(id int64) *netman.Problem {
	return &netman.Problem{
		Status: http.StatusConflict,
		Type:   "https://example.com/problems/task-not-done",
		Title:  "Task not done",
		Detail: fmt.Sprintf("task %d is not done; complete it before deleting it", id),
	}
}
