package tasks

import (
	"context"
	"net/http"
	"strings"

	"github.com/gucodero/netman"
)

// AuthGuard deja pasar solo a quien manda un token de editor en
// Authorization. Es un módulo de newman, como el controller: corre en el
// scope de la petición, antes de leer In.
//
// Los tokens son fijos para la demo; en una app real se verifican.
type AuthGuard struct{}

// roles son los tokens de la demo y su rol.
var roles = map[string]string{
	"ana-token":  "editor",
	"luis-token": "reader",
}

// Allow devuelve nil para dejar pasar la petición, o el error con el que
// netman responde.
func (g *AuthGuard) Allow(ctx context.Context, r *http.Request) error {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	role, known := roles[token]
	if !ok || !known {
		return netman.Unauthorized("send a valid token in the Authorization header")
	}
	if role != "editor" {
		return netman.Forbidden("a %s cannot change tasks", role)
	}
	return nil
}
