package netman

import (
	"context"
	"net/http"
)

// Guard decides whether a request may reach a handler. A handler uses it
// with the directive //netman:use; netman builds it as a module of newman,
// so it can depend on services. Allow returns nil to let the request
// through, or the error to answer with, usually Unauthorized or Forbidden.
type Guard interface {
	Allow(ctx context.Context, r *http.Request) error
}
