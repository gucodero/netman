package api

import (
	"fmt"
	"net/http"

	"github.com/gucodero/netman"
)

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
