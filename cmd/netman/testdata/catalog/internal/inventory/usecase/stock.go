package usecase

import "context"

// CheckStockUseCase checks available stock.
type CheckStockUseCase struct{}

func (*CheckStockUseCase) Execute(context.Context) error { return nil }
