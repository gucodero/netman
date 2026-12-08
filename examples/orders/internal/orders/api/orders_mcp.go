package api

import (
	"context"

	"github.com/gucodero/netman/mcp"
)

// OrdersMCP serves tools, resources and prompts for orders.
type OrdersMCP struct{}

type ReviewIn struct {
	// SKU identifies the item to review.
	SKU string `json:"sku" validate:"required"`
}

type ReviewOut struct {
	Available bool `json:"available"`
	Total     int  `json:"total"`
}

// Review checks stock and previews an order.
//
//netman:tool readonly destructive=false
func (*OrdersMCP) Review(_ context.Context, in ReviewIn) (ReviewOut, error) {
	if in.SKU == "A42" {
		return ReviewOut{Available: true, Total: 25}, nil
	}
	return ReviewOut{}, nil
}

// Status gives the current store status.
//
//netman:resource orders://shop/status
func (*OrdersMCP) Status(context.Context) (map[string]bool, error) {
	return map[string]bool{"open": true}, nil
}

type StockIn struct {
	// SKU identifies the stock item.
	SKU string `json:"sku"`
}

// Stock describes the available stock for one item.
//
//netman:resource orders://shop/stock/{sku} mime=text/plain
func (*OrdersMCP) Stock(_ context.Context, in StockIn) (string, error) {
	return "Stock for " + in.SKU, nil
}

type SummaryIn struct {
	// SKU identifies the order item to summarize.
	SKU string `json:"sku"`
	// Tone optionally sets the summary tone.
	Tone *string `json:"tone"`
}

// Summary drafts a prompt for summarizing an item.
//
//netman:prompt
func (*OrdersMCP) Summary(ctx context.Context, in SummaryIn) (string, error) {
	p, _ := mcp.PrincipalFromContext(ctx)
	text := "Summarize " + in.SKU + " for " + p.Actor + " at " + p.Tenant + "."
	if in.Tone != nil {
		text += " Tone: " + *in.Tone
	}
	return text, nil
}
