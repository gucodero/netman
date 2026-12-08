package api

import "context"

type OrdersMCP struct{}

//netman:resource orders://shop/status
func (*OrdersMCP) Status(context.Context) (string, error) { return "", nil }
