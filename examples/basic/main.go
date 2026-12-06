// Command basic is a small API with netman: users in memory, a guard, a
// value per request, middlewares and the configuration of the server.
//
//netman:title Users API
//netman:version 1.0.0
//netman:openapi /openapi.json
//go:generate go run github.com/gucodero/netman/cmd/netman ./...
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"

	"github.com/gucodero/netman"
)

// NewmanScope declares what each request brings: netman begins a scope of
// newman per request with these values.
func NewmanScope(ctx context.Context, r *http.Request) {}

func main() { netman.Run() }

// Settings are the settings of the application, from the environment.
type Settings struct {
	MaxBodyBytes int64
}

// NewSettingsSingleton reads the settings; newman builds them once.
func NewSettingsSingleton() (*Settings, error) {
	s := &Settings{MaxBodyBytes: 64 << 10}
	if v := os.Getenv("BASIC_MAX_BODY"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("BASIC_MAX_BODY: %w", err)
		}
		s.MaxBodyBytes = n
	}
	return s, nil
}

// NetmanConfig configures the server. Its parameters are modules of
// newman; netman.Run calls it once, before the first request.
func NetmanConfig(s *Settings) netman.Config {
	return netman.Config{
		MaxBodyBytes: s.MaxBodyBytes,
		Middlewares:  []netman.Middleware{noSniff},
	}
}

// noSniff goes on every route, through NetmanConfig.
func noSniff(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
