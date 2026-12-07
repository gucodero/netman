package project

import (
	"path/filepath"
	"testing"
)

func TestScaffoldRepositoryFormat(t *testing.T) {
	dir := t.TempDir()
	w := written{}
	if err := w.create(dir, filepath.Join(dir, "internal/orders/domain/doc.go"), []byte("package domain\n")); err != nil {
		t.Fatal(err)
	}
	files, err := scaffold(dir, "example.com/app", NewRequest{
		Kind: "repository", Feature: "orders", Name: "Stock", Sources: []string{"postgres", "http"},
	}, []string{filepath.Join(dir, "internal/orders/domain/doc.go")})
	if err != nil {
		t.Fatal(err)
	}
	const want = `package data

import (
	"context"
	"errors"

	"example.com/app/internal/orders/data/datasource"
	"example.com/app/internal/orders/domain"
)

// StockRepository reads from its configured sources.
//
//newman:bind domain.StockRepository
type StockRepository struct {
	postgres *datasource.StockPostgresDataSource
	http     *datasource.StockHTTPDataSource
}

// Find looks up the given ID in the configured sources.
func (r *StockRepository) Find(ctx context.Context, id string) (domain.Stock, error) {
	value, err := r.postgres.Find(ctx, id)
	if !errors.Is(err, domain.ErrNotFound) {
		return value, err
	}
	return r.http.Find(ctx, id)
}
`
	for _, file := range files {
		if filepath.ToSlash(file.path) == "internal/orders/data/stock_repository.go" {
			if string(file.src) != want {
				t.Fatalf("repository formatting:\n%s\nwant:\n%s", file.src, want)
			}
			return
		}
	}
	t.Fatal("repository was not scaffolded")
}
