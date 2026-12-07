package api

import (
	"errors"
	"net/http"

	"example.com/tareas/internal/tasks/domain"

	"github.com/gucodero/netman"
)

func problem(err error) error {
	var missing *domain.TaskNotFoundError
	var pending *domain.TaskNotDoneError
	var taken *domain.TitleTakenError
	switch {
	case errors.As(err, &missing):
		return netman.NotFound("%s", missing)
	case errors.As(err, &pending):
		return &netman.Problem{
			Status: http.StatusConflict,
			Type:   "https://example.com/problems/task-not-done",
			Title:  "Task not done",
			Detail: pending.Error(),
		}
	case errors.As(err, &taken):
		return netman.Conflict("a task titled %q already exists", taken.Title).WithCause(err)
	default:
		return err
	}
}
