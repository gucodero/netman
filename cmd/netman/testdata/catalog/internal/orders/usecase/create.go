package usecase

import (
	"context"

	"github.com/gucodero/newman"

	"example.com/app/internal/orders/domain"
)

// CreateOrderUseCase creates an order.
type CreateOrderUseCase struct {
	Orders    domain.OrderRepository
	AllOrders newman.All[domain.OrderRepository]
	Generated *GeneratedUseCase
}

func (u *CreateOrderUseCase) Execute(ctx context.Context) error {
	return u.Orders.Save(ctx, domain.Order{ID: "new"})
}
