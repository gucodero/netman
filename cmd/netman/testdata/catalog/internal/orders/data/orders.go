package data

import (
	"context"

	"example.com/app/internal/orders/data/datasource"
	"example.com/app/internal/orders/domain"
)

// SQLRepository persists orders.
//
//newman:bind domain.OrderRepository
type SQLRepository struct {
	DB    *datasource.SQLDataSource
	Cache *datasource.Cache[domain.Order]
}

func (r *SQLRepository) Save(ctx context.Context, order domain.Order) error {
	return r.DB.Insert(ctx, order)
}
