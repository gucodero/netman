package domain

import "context"

// GreetingRepository looks up greetings by name.
type GreetingRepository interface {
	// Find returns the greeting for the given name.
	Find(ctx context.Context, name string) (Greeting, error)
}
