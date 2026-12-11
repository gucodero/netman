// Package dispatch identifies the ServeMux route expected by a synthetic request.
package dispatch

import (
	"context"
	"net/http"
)

type routeKey struct{}

// ForRoute marks a request with its full ServeMux pattern.
func ForRoute(r *http.Request, pattern string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), routeKey{}, pattern))
}

// ExpectedRoute returns the pattern required for dispatch, if any.
func ExpectedRoute(r *http.Request) (string, bool) {
	pattern, ok := r.Context().Value(routeKey{}).(string)
	return pattern, ok
}
