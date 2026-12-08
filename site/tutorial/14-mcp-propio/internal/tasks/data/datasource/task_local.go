package datasource

import (
	"context"
	"maps"
	"slices"
	"sync"

	"example.com/tareas/internal/tasks/domain"
)

// TaskLocalDataSource guarda las filas en memoria entre peticiones.
type TaskLocalDataSource struct {
	mu   sync.Mutex             `newman:"-"`
	rows map[int64]taskLocalRow `newman:"-"`
	next int64                  `newman:"-"`
}

// Init carga las tareas de ejemplo y prepara el siguiente id.
func (s *TaskLocalDataSource) Init() {
	s.rows = map[int64]taskLocalRow{
		1: {ID: 1, Title: "Instalar netman", Done: true, Priority: "high", Tags: []string{"netman"}},
		2: {ID: 2, Title: "Escribir el primer controller", Priority: "normal", Tags: []string{"netman", "go"}},
		3: {ID: 3, Title: "Comprar café", Priority: "low", Tags: []string{"casa"}},
	}
	s.next = 4
}

// List devuelve todas las tareas ordenadas por id.
func (s *TaskLocalDataSource) List(_ context.Context) []domain.Task {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]domain.Task, 0, len(s.rows))
	for _, id := range slices.Sorted(maps.Keys(s.rows)) {
		out = append(out, s.rows[id].toDomain())
	}
	return out
}

// Find busca una tarea por su id.
func (s *TaskLocalDataSource) Find(_ context.Context, id int64) (domain.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	row, ok := s.rows[id]
	if !ok {
		return domain.Task{}, &domain.TaskNotFoundError{ID: id}
	}
	return row.toDomain(), nil
}

// Insert guarda una tarea nueva y le asigna su id.
func (s *TaskLocalDataSource) Insert(_ context.Context, task domain.Task) (domain.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task.ID = s.next
	if err := s.save(task); err != nil {
		return domain.Task{}, err
	}
	s.next++
	return task, nil
}

// Update guarda los cambios de una tarea existente.
func (s *TaskLocalDataSource) Update(_ context.Context, task domain.Task) (domain.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.rows[task.ID]; !ok {
		return domain.Task{}, &domain.TaskNotFoundError{ID: task.ID}
	}
	if err := s.save(task); err != nil {
		return domain.Task{}, err
	}
	return task, nil
}

func (s *TaskLocalDataSource) save(task domain.Task) error {
	for _, row := range s.rows {
		if row.ID != task.ID && row.Title == task.Title {
			return &domain.TitleTakenError{ID: row.ID, Title: row.Title}
		}
	}
	s.rows[task.ID] = s.fromDomain(task)
	return nil
}

// Remove borra una tarea por su id.
func (s *TaskLocalDataSource) Remove(_ context.Context, id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.rows[id]; !ok {
		return &domain.TaskNotFoundError{ID: id}
	}
	delete(s.rows, id)
	return nil
}
