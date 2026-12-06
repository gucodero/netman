package tasks

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// TasksRepository guarda las tareas en memoria. Es un singleton: todas las
// peticiones usan el mismo. Sus campos no son dependencias, y newman:"-"
// se lo dice a newman.
type TasksRepository struct {
	mu    sync.Mutex     `newman:"-"`
	tasks map[int64]Task `newman:"-"`
	next  int64          `newman:"-"`
}

// errTitleTaken es el error de Insert y Save cuando otra tarea tiene el
// mismo título, como el de un índice único de una base de datos.
var errTitleTaken = errors.New("title taken")

// Init corre una vez, después de que newman crea el repositorio: deja unas
// tareas de ejemplo.
func (r *TasksRepository) Init() {
	r.tasks = map[int64]Task{}
	r.next = 1
	for _, t := range []Task{
		{Title: "Instalar netman", Done: true, Priority: "high", Tags: []string{"netman"}},
		{Title: "Escribir el primer controller", Priority: "normal", Tags: []string{"netman", "go"}},
		{Title: "Comprar café", Priority: "low", Tags: []string{"casa"}},
	} {
		if _, err := r.Insert(t); err != nil {
			panic(err)
		}
	}
}

// List devuelve todas las tareas, ordenadas por id.
func (r *TasksRepository) List() []Task {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Task, 0, len(r.tasks))
	for _, id := range slices.Sorted(maps.Keys(r.tasks)) {
		out = append(out, r.tasks[id])
	}
	return out
}

// Find devuelve la tarea id.
func (r *TasksRepository) Find(id int64) (Task, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t, ok := r.tasks[id]
	return t, ok
}

// Insert guarda una tarea nueva y la devuelve con su id.
func (r *TasksRepository) Insert(t Task) (Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t.ID = r.next
	if err := r.save(t); err != nil {
		return Task{}, err
	}
	r.next++
	return t, nil
}

// Save reemplaza la tarea t.ID.
func (r *TasksRepository) Save(t Task) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.save(t)
}

func (r *TasksRepository) save(t Task) error {
	for _, other := range r.tasks {
		if other.ID != t.ID && other.Title == t.Title {
			return fmt.Errorf("task %d has title %q: %w", other.ID, t.Title, errTitleTaken)
		}
	}
	r.tasks[t.ID] = t
	return nil
}

// Remove borra la tarea id y dice si existía.
func (r *TasksRepository) Remove(id int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.tasks[id]
	delete(r.tasks, id)
	return ok
}
