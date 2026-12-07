package datasource

import (
	"context"

	"example.com/tareas/internal/hello/domain"
)

// GreetingLocalDataSource supplies greetings from local data.
type GreetingLocalDataSource struct{}

// Find returns a local greeting for the given name.
func (*GreetingLocalDataSource) Find(_ context.Context, name string) (domain.Greeting, error) {
	if name == "nobody" {
		return domain.Greeting{}, domain.ErrNotFound
	}
	row := greetingLocalRow{Message: "Hello, " + name + "!"}
	return row.toDomain(), nil
}
