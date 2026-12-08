package datasource

import (
	"context"

	"example.com/app/internal/orders/domain"
)

// SQLDataSource writes rows.
type SQLDataSource struct{}

func (*SQLDataSource) Insert(context.Context, domain.Order) error {
	return domain.ErrUnavailable
}

type Cache[T any] struct{}

func NewOrderCacheSingleton() *Cache[domain.Order] { return &Cache[domain.Order]{} }
