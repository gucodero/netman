package datasource

import (
	"slices"

	"example.com/tareas/internal/tasks/domain"
)

func (r taskLocalRow) toDomain() domain.Task {
	return domain.Task{ID: r.ID, Title: r.Title, Done: r.Done, Priority: r.Priority, Tags: slices.Clone(r.Tags)}
}

func (*TaskLocalDataSource) fromDomain(t domain.Task) taskLocalRow {
	return taskLocalRow{ID: t.ID, Title: t.Title, Done: t.Done, Priority: t.Priority, Tags: slices.Clone(t.Tags)}
}
