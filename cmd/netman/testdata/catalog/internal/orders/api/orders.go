package api

import (
	"context"

	inventory "example.com/app/internal/inventory/usecase"
	"example.com/app/internal/orders/usecase"
)

// OrdersController serves orders and stock.
//
//netman:mcp
type OrdersController struct {
	CreateOrder *usecase.CreateOrderUseCase
	CheckStock  *inventory.CheckStockUseCase
}

// Create creates an order.
//
//netman:post /orders
//netman:mcp id=CreateOrder
func (c *OrdersController) Create(ctx context.Context, _ struct{}) (struct{}, error) {
	if err := c.CreateOrder.Execute(ctx); err != nil {
		return struct{}{}, err
	}
	return struct{}{}, c.CreateOrder.Execute(ctx)
}

// Stock checks inventory.
//
//netman:get /stock
//netman:mcp -
func (c *OrdersController) Stock(ctx context.Context, _ struct{}) (struct{}, error) {
	return struct{}{}, c.CheckStock.Execute(ctx)
}

// Status returns the order service status.
//
//netman:get /status
func (c *OrdersController) Status(_ context.Context, _ struct{}) (struct{}, error) {
	return struct{}{}, nil
}
