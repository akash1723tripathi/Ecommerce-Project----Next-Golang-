package order

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/akash1723tripathi/go-microservices/account"
	"github.com/akash1723tripathi/go-microservices/catalog"
	"github.com/akash1723tripathi/go-microservices/events"
	"github.com/segmentio/ksuid"
)

var (
	ErrInvalidParameter  = errors.New("invalid order parameter")
	ErrInvalidTransition = errors.New("order cannot move to that status")
	ErrNotAllowed        = errors.New("customers can only cancel orders that are still pending")
	ErrConcurrentUpdate  = errors.New("order was changed by someone else, please retry")
)

const (
	maxLines        = 50
	maxLineQuantity = 10
	releaseTimeout  = 5 * time.Second
)

type Status string

const (
	StatusPending   Status = "pending"
	StatusPaid      Status = "paid"
	StatusShipped   Status = "shipped"
	StatusDelivered Status = "delivered"
	StatusCancelled Status = "cancelled"
)

// transitions lists where each status may go next.
var transitions = map[Status][]Status{
	StatusPending: {StatusPaid, StatusCancelled},
	StatusPaid:    {StatusShipped, StatusCancelled},
	StatusShipped: {StatusDelivered},
}

func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusPaid, StatusShipped, StatusDelivered, StatusCancelled:
		return true
	}
	return false
}

// CanMoveTo reports whether the lifecycle allows s -> to.
func (s Status) CanMoveTo(to Status) bool {
	for _, next := range transitions[s] {
		if next == to {
			return true
		}
	}
	return false
}

type AccountVerifier interface {
	GetAccount(context.Context, string) (*account.Account, error)
}

// StockReserver is the catalog: it holds stock for an order and prices it.
type StockReserver interface {
	ReserveStock(ctx context.Context, orderID string, lines []catalog.StockLine) ([]catalog.ReservedLine, error)
	ReleaseStock(ctx context.Context, orderID string) (bool, error)
}

// Line is one size in an order, priced when the order was placed.
type Line struct {
	SKU            string
	ProductID      string
	Name           string
	Size           float64
	UnitPriceCents int64
	Quantity       int32
}

func (l Line) TotalCents() int64 { return l.UnitPriceCents * int64(l.Quantity) }

type Order struct {
	ID            string
	AccountID     string
	Status        Status
	Email         string
	Address       *Address // nil for orders placed before delivery details existed
	ShippingID    string
	SubtotalCents int64
	ShippingCents int64
	TotalCents    int64 // subtotal + shipping
	Currency      string
	Lines         []Line
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// LineRequest is what a shopper asks for: a size and a quantity.
type LineRequest struct {
	SKU      string
	Quantity int32
}

type Service interface {
	PlaceOrder(ctx context.Context, accountID string, lines []LineRequest, delivery Delivery) (*Order, error)
	GetOrder(ctx context.Context, id string) (*Order, error)
	GetOrders(ctx context.Context, accountID string, skip, take uint64) ([]Order, error)
	// UpdateStatus moves an order along its lifecycle. byCustomer limits the
	// change to cancelling a pending order.
	UpdateStatus(ctx context.Context, id string, to Status, byCustomer bool) (*Order, error)
	// ExpireUnpaid cancels orders still pending after the payment window,
	// which puts their stock back. It returns how many were cancelled.
	ExpireUnpaid(ctx context.Context, window time.Duration) (int, error)
	// ListOrders pages through orders, newest first, and returns the total.
	ListOrders(ctx context.Context, f OrderFilter) ([]Order, int64, error)
	Stats(ctx context.Context) (*Stats, error)
}

type orderService struct {
	repository Repository
	accounts   AccountVerifier
	stock      StockReserver
	now        func() time.Time
}

func NewService(r Repository, accounts AccountVerifier, stock StockReserver) Service {
	return &orderService{repository: r, accounts: accounts, stock: stock, now: time.Now}
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidParameter, fmt.Sprintf(format, args...))
}

// PlaceOrder takes the stock first, then saves the order. If saving fails the
// stock is given back, so a failed order never leaves sizes held.
func (s *orderService) PlaceOrder(ctx context.Context, accountID string, requested []LineRequest, delivery Delivery) (*Order, error) {
	if accountID == "" {
		return nil, invalid("account is required")
	}
	if len(requested) == 0 || len(requested) > maxLines {
		return nil, invalid("an order needs 1-%d lines", maxLines)
	}
	seen := make(map[string]bool, len(requested))
	lines := make([]catalog.StockLine, 0, len(requested))
	for _, l := range requested {
		sku := strings.TrimSpace(l.SKU)
		if sku == "" || seen[sku] {
			return nil, invalid("each line needs a distinct sku")
		}
		if l.Quantity < 1 || l.Quantity > maxLineQuantity {
			return nil, invalid("quantity must be between 1 and %d", maxLineQuantity)
		}
		seen[sku] = true
		lines = append(lines, catalog.StockLine{SKU: sku, Quantity: l.Quantity})
	}
	delivery, err := delivery.validate()
	if err != nil {
		return nil, err
	}
	if _, err := s.accounts.GetAccount(ctx, accountID); err != nil {
		return nil, err
	}

	now := s.now().UTC().Truncate(time.Microsecond)
	o := &Order{ID: ksuid.New().String(), AccountID: accountID, Status: StatusPending, CreatedAt: now, UpdatedAt: now,
		Email: delivery.Email, Address: &delivery.Address, ShippingID: delivery.MethodID}
	reserved, err := s.stock.ReserveStock(ctx, o.ID, lines)
	if err != nil {
		return nil, err
	}
	for _, r := range reserved {
		l := Line{SKU: r.SKU, ProductID: r.ProductID, Name: r.Name, Size: r.Size, UnitPriceCents: r.UnitPriceCents, Quantity: r.Quantity}
		o.Lines = append(o.Lines, l)
		o.SubtotalCents += l.TotalCents()
		o.Currency = r.Currency
	}
	// Shipping is priced on the subtotal the stock was reserved at.
	o.ShippingCents, _ = ShippingCents(o.ShippingID, o.SubtotalCents)
	o.TotalCents = o.SubtotalCents + o.ShippingCents
	if err := s.repository.PutOrder(ctx, *o, newOrderEvent(events.OrderPlaced, "", StatusPending, *o, now)); err != nil {
		s.release(ctx, o.ID)
		return nil, err
	}
	return o, nil
}

// release gives stock back even if the caller's request was cancelled.
func (s *orderService) release(ctx context.Context, orderID string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseTimeout)
	defer cancel()
	if _, err := s.stock.ReleaseStock(ctx, orderID); err != nil {
		log.Printf("order: releasing stock for %s failed: %v", orderID, err)
		return err
	}
	return nil
}

func (s *orderService) GetOrder(ctx context.Context, id string) (*Order, error) {
	if id == "" {
		return nil, invalid("id is required")
	}
	return s.repository.GetOrderByID(ctx, id)
}

func (s *orderService) GetOrders(ctx context.Context, accountID string, skip, take uint64) ([]Order, error) {
	if accountID == "" {
		return nil, invalid("account is required")
	}
	if take == 0 || take > 100 {
		take = 100
	}
	return s.repository.ListOrdersByAccountID(ctx, accountID, skip, take)
}

func (s *orderService) UpdateStatus(ctx context.Context, id string, to Status, byCustomer bool) (*Order, error) {
	if !to.Valid() {
		return nil, invalid("unknown status %q", to)
	}
	o, err := s.GetOrder(ctx, id)
	if err != nil {
		return nil, err
	}
	// Cancelling twice is allowed and retries the stock release, which makes
	// a cancel whose release failed safe to repeat.
	if o.Status == StatusCancelled && to == StatusCancelled {
		if err := s.release(ctx, o.ID); err != nil {
			return nil, err
		}
		return o, nil
	}
	if byCustomer && !(o.Status == StatusPending && to == StatusCancelled) {
		return nil, ErrNotAllowed
	}
	// Repeating a change is a no-op, so a retried "mark paid" from a payment
	// webhook succeeds instead of failing.
	if o.Status == to {
		return o, nil
	}
	if !o.Status.CanMoveTo(to) {
		return nil, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, o.Status, to)
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	// Compare-and-set on the old status, so two admins cannot both apply a
	// change based on the same starting state.
	next := *o
	next.Status, next.UpdatedAt = to, now
	ok, err := s.repository.UpdateStatus(ctx, o.ID, o.Status, to, now,
		newOrderEvent(events.OrderStatusChanged, o.Status, to, next, now))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrConcurrentUpdate
	}
	o.Status, o.UpdatedAt = to, now
	if to == StatusCancelled {
		if err := s.release(ctx, o.ID); err != nil {
			return nil, err
		}
	}
	return o, nil
}

const expireBatch = 100

func (s *orderService) ExpireUnpaid(ctx context.Context, window time.Duration) (int, error) {
	cutoff := s.now().UTC().Add(-window)
	ids, err := s.repository.ListPendingBefore(ctx, cutoff, expireBatch)
	if err != nil {
		return 0, err
	}
	cancelled := 0
	for _, id := range ids {
		_, err := s.UpdateStatus(ctx, id, StatusCancelled, false)
		switch {
		case err == nil:
			cancelled++
		case errors.Is(err, ErrConcurrentUpdate), errors.Is(err, ErrInvalidTransition):
			// Paid (or changed) while we looked: leave it alone.
		default:
			log.Printf("order: expiring %s: %v", id, err)
		}
	}
	return cancelled, nil
}
