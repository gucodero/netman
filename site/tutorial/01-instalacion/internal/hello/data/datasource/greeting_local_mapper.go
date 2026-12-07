package datasource

import "example.com/tareas/internal/hello/domain"

func (r greetingLocalRow) toDomain() domain.Greeting {
	return domain.Greeting{Message: r.Message}
}

func (*GreetingLocalDataSource) fromDomain(g domain.Greeting) greetingLocalRow {
	return greetingLocalRow{Message: g.Message}
}
