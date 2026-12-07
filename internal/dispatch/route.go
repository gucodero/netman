// Package dispatch identifies the ServeMux route expected by a synthetic request.
package dispatch

import (
	"context"
	"net/http"
)

const RouteHeader = "Netman-Route"

type routeKey struct{}
type routeLookupKey struct{}

// WithRouteLookup supplies the receiver's current MCP exposure to the API.
func WithRouteLookup(r *http.Request, lookup func(string) string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), routeLookupKey{}, lookup))
}

// RemotePattern resolves a remote route ID against the receiver's exposure.
func RemotePattern(r *http.Request, id string) string {
	lookup, _ := r.Context().Value(routeLookupKey{}).(func(string) string)
	if lookup == nil {
		return ""
	}
	return lookup(id)
}

// ForRoute marks a request with its full ServeMux pattern.
func ForRoute(r *http.Request, pattern string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), routeKey{}, pattern))
}

// ExpectedRoute returns the pattern required for dispatch, if any.
func ExpectedRoute(r *http.Request) (string, bool) {
	pattern, ok := r.Context().Value(routeKey{}).(string)
	return pattern, ok
}
