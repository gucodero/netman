// Package health has no type that netman_gen.go names.
package health

import "context"

type HealthController struct{}

//netman:get /health
func (c *HealthController) Get(ctx context.Context, in struct{}) (map[string]string, error) {
	return map[string]string{"status": "ok"}, nil
}

//netman:get /ready
func (c *HealthController) Ready(ctx context.Context, in struct{}) (bool, error) { return true, nil }
