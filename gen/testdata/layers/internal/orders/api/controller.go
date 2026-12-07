package api

import (
	"context"
	_ "example.com/app/internal/orders/domain"
	_ "github.com/gucodero/netman"
	_ "net/http/httptest"
)

type OrdersController struct{}

//netman:get /orders
func (*OrdersController) Get(context.Context, struct{}) (string, error) { return "", nil }
