package data

import (
	"context"

	"example.com/tareas/internal/hello/data/datasource"
	"example.com/tareas/internal/hello/domain"
)

// GreetingRepository reads from its configured sources.
//
//newman:bind domain.GreetingRepository
type GreetingRepository struct {
	local *datasource.GreetingLocalDataSource
}

// Find looks up a greeting by name in the local source.
func (r *GreetingRepository) Find(ctx context.Context, name string) (domain.Greeting, error) {
	return r.local.Find(ctx, name)
}
