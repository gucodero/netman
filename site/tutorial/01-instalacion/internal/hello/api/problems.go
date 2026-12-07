package api

import (
	"errors"
	"net/http"

	"example.com/tareas/internal/hello/domain"
	"github.com/gucodero/netman"
)

func problem(err error) error {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return netman.NotFound("nobody is not here")
	case errors.Is(err, domain.ErrNotImplemented):
		return netman.NewProblem(http.StatusNotImplemented, "not implemented")
	default:
		return err
	}
}
