package usecase

import (
	"context"

	"example.com/tareas/internal/hello/domain"
)

// GreetInput supplies the name and shout option for a greeting.
type GreetInput struct {
	Name  string
	Shout bool
}

// GreetUseCase looks up and formats a greeting.
type GreetUseCase struct {
	greetings domain.GreetingRepository
}

// Execute returns the greeting with the requested casing.
func (u *GreetUseCase) Execute(ctx context.Context, in GreetInput) (domain.Greeting, error) {
	greeting, err := u.greetings.Find(ctx, in.Name)
	if err != nil {
		return domain.Greeting{}, err
	}
	if in.Shout {
		greeting = greeting.Uppercase()
	}
	return greeting, nil
}
