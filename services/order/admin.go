package order

import (
	"context"
	"strings"
)

// OrderFilter narrows ListOrders. An empty AccountID lists every account's
// orders: callers (the gateway) must only allow that for admins.
type OrderFilter struct {
	AccountID string
	Status    Status // empty = any
	Skip      uint64
	Take      uint64
}

// StatusCount is how many orders are in a status and what they add up to.
type StatusCount struct {
	Status     Status
	Orders     int64
	TotalCents int64
}

// Stats summarises all orders for the admin dashboard.
type Stats struct {
	ByStatus     []StatusCount
	RevenueCents int64 // paid, shipped and delivered orders
	Currency     string
}

func (s *orderService) ListOrders(ctx context.Context, f OrderFilter) ([]Order, int64, error) {
	f.Status = Status(strings.ToLower(strings.TrimSpace(string(f.Status))))
	if f.Status != "" && !f.Status.Valid() {
		return nil, 0, invalid("unknown status %q", f.Status)
	}
	if f.Take == 0 || f.Take > 100 {
		f.Take = 100
	}
	return s.repository.ListOrders(ctx, f)
}

func (s *orderService) Stats(ctx context.Context) (*Stats, error) {
	counts, err := s.repository.CountByStatus(ctx)
	if err != nil {
		return nil, err
	}
	st := &Stats{Currency: "USD"}
	// Always report every status, in lifecycle order, so dashboards are stable.
	for _, status := range []Status{StatusPending, StatusPaid, StatusShipped, StatusDelivered, StatusCancelled} {
		c := StatusCount{Status: status}
		for _, got := range counts {
			if got.Status == status {
				c = got
			}
		}
		st.ByStatus = append(st.ByStatus, c)
		if status == StatusPaid || status == StatusShipped || status == StatusDelivered {
			st.RevenueCents += c.TotalCents
		}
	}
	return st, nil
}
