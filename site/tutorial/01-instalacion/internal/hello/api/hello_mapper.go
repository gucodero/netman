package api

import (
	"example.com/tareas/internal/hello/domain"
	"example.com/tareas/internal/hello/usecase"
)

func (in GreetIn) toInput() usecase.GreetInput {
	return usecase.GreetInput{Name: in.Name, Shout: in.Shout}
}

func (*HelloController) toOut(greeting domain.Greeting) GreetingOut {
	return GreetingOut{Message: greeting.Message}
}
