// Package health dice si la app está en pie, para el balanceador de carga o
// el orquestador que la corre.
package health

import "context"

// HealthController atiende /healthz.
type HealthController struct{}

// Health es la respuesta de Check.
type Health struct {
	Status string `json:"status"`
}

// Check responde 200 mientras la app atiende peticiones.
//
//netman:get /healthz
func (c *HealthController) Check(ctx context.Context, in struct{}) (Health, error) {
	return Health{Status: "ok"}, nil
}
