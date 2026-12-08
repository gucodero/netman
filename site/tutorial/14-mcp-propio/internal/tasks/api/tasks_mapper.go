package api

import (
	"example.com/tareas/internal/tasks/domain"
	"example.com/tareas/internal/tasks/usecase"
)

func toOut(t domain.Task) Task {
	return Task{ID: t.ID, Title: t.Title, Done: t.Done, Priority: t.Priority, Tags: t.Tags}
}

func (in CreateTaskIn) toInput() usecase.CreateTaskInput {
	return usecase.CreateTaskInput{Title: in.Body.Title, Priority: in.Body.Priority, Tags: in.Body.Tags}
}

func (in UpdateTaskIn) toInput() usecase.UpdateTaskInput {
	return usecase.UpdateTaskInput{ID: in.ID, Title: in.Body.Title, Done: in.Body.Done, Priority: in.Body.Priority}
}

func (in DeleteTaskIn) toInput() usecase.DeleteTaskInput {
	return usecase.DeleteTaskInput{ID: in.ID}
}
