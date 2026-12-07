package api

import "context"

// HealthController atiende /healthz.
type HealthController struct{}

// Check responde 200 mientras la app atiende peticiones.
//
//netman:get /healthz
func (c *HealthController) Check(ctx context.Context, in struct{}) (Health, error) {
	return Health{Status: "ok"}, nil
}
