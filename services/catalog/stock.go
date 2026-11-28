package catalog

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	ErrOutOfStock          = errors.New("not enough stock")
	ErrUnknownSKU          = errors.New("unknown sku")
	ErrReservationReleased = errors.New("stock for this order was already released")
)

const (
	maxStockLines   = 50
	maxLineQuantity = 100
)

// OutOfStockError says which size ran out and how many are left.
type OutOfStockError struct {
	SKU       string
	Available int32
}

func (e *OutOfStockError) Error() string {
	if e.Available == 0 {
		return fmt.Sprintf("%s is sold out", e.SKU)
	}
	return fmt.Sprintf("only %d left of %s", e.Available, e.SKU)
}

func (e *OutOfStockError) Is(target error) bool { return target == ErrOutOfStock }

// StockLine asks for a quantity of one size.
type StockLine struct {
	SKU      string
	Quantity int32
}

// ReservedLine is a held line with the product details and price at the
// moment of reservation, so the order is priced in the same transaction that
// takes the stock.
type ReservedLine struct {
	SKU            string
	ProductID      string
	Name           string
	Size           float64
	UnitPriceCents int64
	Currency       string
	Quantity       int32
}

// ReserveStock takes stock for every line or none. Calling it again with the
// same order ID returns the original reservation without taking more stock.
func (s *catalogService) ReserveStock(ctx context.Context, orderID string, lines []StockLine) ([]ReservedLine, error) {
	if orderID == "" || len(orderID) > 64 {
		return nil, invalid("order id is required")
	}
	if len(lines) == 0 || len(lines) > maxStockLines {
		return nil, invalid("an order needs 1-%d lines", maxStockLines)
	}
	seen := make(map[string]bool, len(lines))
	clean := make([]StockLine, 0, len(lines))
	for _, l := range lines {
		sku := strings.TrimSpace(l.SKU)
		if sku == "" || seen[sku] {
			return nil, invalid("each line needs a distinct sku")
		}
		if l.Quantity < 1 || l.Quantity > maxLineQuantity {
			return nil, invalid("quantity must be between 1 and %d", maxLineQuantity)
		}
		seen[sku] = true
		clean = append(clean, StockLine{SKU: sku, Quantity: l.Quantity})
	}
	// Lock rows in a fixed order so concurrent orders cannot deadlock.
	sort.Slice(clean, func(i, j int) bool { return clean[i].SKU < clean[j].SKU })
	return s.repository.ReserveStock(ctx, orderID, clean)
}

// ReleaseStock puts an order's reserved stock back. It is safe to call more
// than once; it reports whether anything was released by this call.
func (s *catalogService) ReleaseStock(ctx context.Context, orderID string) (bool, error) {
	if orderID == "" {
		return false, invalid("order id is required")
	}
	return s.repository.ReleaseStock(ctx, orderID)
}
