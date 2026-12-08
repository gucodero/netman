package domain

import (
	"context"
	"errors"
)

// Order is an order placed by a customer.
type Order struct{ ID string }

// OrderRepository stores orders.
type OrderRepository interface {
	Save(context.Context, Order) error
}

// ErrUnavailable indicates that the store could not be reached.
var ErrUnavailable = errors.New("store unavailable")

// InvalidOrder is a typed domain error.
type InvalidOrder struct{}

func (*InvalidOrder) Error() string { return "invalid order" }
