package order

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/akash1723tripathi/go-microservices/account"
	"github.com/akash1723tripathi/go-microservices/catalog"
	"github.com/akash1723tripathi/go-microservices/events"
)

type accountVerifier struct{ err error }

func (a accountVerifier) GetAccount(context.Context, string) (*account.Account, error) {
	return &account.Account{ID: "a"}, a.err
}

// fakeStock prices every SKU from a table and records reserve/release calls.
type fakeStock struct {
	prices     map[string]int64
	reserveErr error
	releaseErr error
	reserved   []string // order IDs
	released   []string
}

func (f *fakeStock) ReserveStock(_ context.Context, orderID string, lines []catalog.StockLine) ([]catalog.ReservedLine, error) {
	if f.reserveErr != nil {
		return nil, f.reserveErr
	}
	f.reserved = append(f.reserved, orderID)
	out := make([]catalog.ReservedLine, 0, len(lines))
	for _, l := range lines {
		out = append(out, catalog.ReservedLine{SKU: l.SKU, ProductID: "p-" + l.SKU, Name: "Shoe " + l.SKU, Size: 9,
			UnitPriceCents: f.prices[l.SKU], Currency: "USD", Quantity: l.Quantity})
	}
	return out, nil
}

func (f *fakeStock) ReleaseStock(_ context.Context, orderID string) (bool, error) {
	f.released = append(f.released, orderID)
	return true, f.releaseErr
}

type memRepo struct {
	orders  map[string]Order
	putErr  error
	lostCAS bool // simulate another writer winning the status update
	outbox  []OutboxEvent
}

func newMemRepo() *memRepo { return &memRepo{orders: map[string]Order{}} }

func (r *memRepo) Close() {}
func (r *memRepo) PutOrder(_ context.Context, o Order, events ...OutboxEvent) error {
	if r.putErr != nil {
		return r.putErr
	}
	r.orders[o.ID] = o
	r.outbox = append(r.outbox, events...)
	return nil
}
func (r *memRepo) GetOrderByID(_ context.Context, id string) (*Order, error) {
	o, ok := r.orders[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &o, nil
}
func (r *memRepo) ListOrdersByAccountID(context.Context, string, uint64, uint64) ([]Order, error) {
	return nil, nil
}
func (r *memRepo) UpdateStatus(_ context.Context, id string, from, to Status, at time.Time, events ...OutboxEvent) (bool, error) {
	o := r.orders[id]
	if r.lostCAS || o.Status != from {
		return false, nil
	}
	o.Status, o.UpdatedAt = to, at
	r.orders[id] = o
	r.outbox = append(r.outbox, events...)
	return true, nil
}

func (r *memRepo) ListPendingBefore(_ context.Context, cutoff time.Time, _ int) ([]string, error) {
	var ids []string
	for id, o := range r.orders {
		if o.Status == StatusPending && o.CreatedAt.Before(cutoff) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func (r *memRepo) ListOrders(_ context.Context, f OrderFilter) ([]Order, int64, error) {
	var out []Order
	for _, o := range r.orders {
		if (f.AccountID == "" || o.AccountID == f.AccountID) && (f.Status == "" || o.Status == f.Status) {
			out = append(out, o)
		}
	}
	return out, int64(len(out)), nil
}

func (r *memRepo) CountByStatus(context.Context) ([]StatusCount, error) {
	byStatus := map[Status]*StatusCount{}
	for _, o := range r.orders {
		c, ok := byStatus[o.Status]
		if !ok {
			c = &StatusCount{Status: o.Status}
			byStatus[o.Status] = c
		}
		c.Orders++
		c.TotalCents += o.TotalCents
	}
	var out []StatusCount
	for _, c := range byStatus {
		out = append(out, *c)
	}
	return out, nil
}

func TestPlaceOrderTotalsInCents(t *testing.T) {
	repo, stock := newMemRepo(), &fakeStock{prices: map[string]int64{"A-9.0": 13999, "B-8.5": 11900}}
	s := NewService(repo, accountVerifier{}, stock)
	o, err := s.PlaceOrder(context.Background(), "a", []LineRequest{{SKU: "A-9.0", Quantity: 2}, {SKU: "B-8.5", Quantity: 1}}, testDelivery)
	if err != nil {
		t.Fatal(err)
	}
	// 39898 subtotal is over the free-shipping threshold for standard delivery.
	if o.TotalCents != 39898 || o.SubtotalCents != 39898 || o.ShippingCents != 0 || o.Status != StatusPending || o.Currency != "USD" || len(o.Lines) != 2 {
		t.Fatalf("unexpected order %+v", o)
	}
	if _, ok := repo.orders[o.ID]; !ok || len(stock.reserved) != 1 || stock.reserved[0] != o.ID {
		t.Fatal("order must be saved and its stock reserved under the same id")
	}
}

func TestPlaceOrderReleasesStockWhenSaveFails(t *testing.T) {
	repo, stock := newMemRepo(), &fakeStock{prices: map[string]int64{"A-9.0": 100}}
	repo.putErr = errors.New("disk full")
	s := NewService(repo, accountVerifier{}, stock)
	if _, err := s.PlaceOrder(context.Background(), "a", []LineRequest{{SKU: "A-9.0", Quantity: 1}}, testDelivery); err == nil {
		t.Fatal("expected an error")
	}
	if len(stock.released) != 1 || stock.released[0] != stock.reserved[0] {
		t.Fatalf("stock must be released after a failed save: %+v", stock)
	}
}

func TestPlaceOrderValidation(t *testing.T) {
	s := NewService(newMemRepo(), accountVerifier{}, &fakeStock{})
	for name, lines := range map[string][]LineRequest{
		"empty":     nil,
		"zero":      {{SKU: "A", Quantity: 0}},
		"too many":  {{SKU: "A", Quantity: maxLineQuantity + 1}},
		"duplicate": {{SKU: "A", Quantity: 1}, {SKU: "A", Quantity: 2}},
		"blank":     {{SKU: "", Quantity: 1}},
	} {
		if _, err := s.PlaceOrder(context.Background(), "a", lines, testDelivery); !errors.Is(err, ErrInvalidParameter) {
			t.Errorf("%s: want ErrInvalidParameter, got %v", name, err)
		}
	}
	stockErr := errors.New("out of stock")
	s = NewService(newMemRepo(), accountVerifier{}, &fakeStock{reserveErr: stockErr})
	if _, err := s.PlaceOrder(context.Background(), "a", []LineRequest{{SKU: "A", Quantity: 1}}, testDelivery); !errors.Is(err, stockErr) {
		t.Fatalf("stock errors must pass through, got %v", err)
	}
}

func placed(t *testing.T) (Service, *memRepo, *fakeStock, *Order) {
	t.Helper()
	repo, stock := newMemRepo(), &fakeStock{prices: map[string]int64{"A-9.0": 100}}
	s := NewService(repo, accountVerifier{}, stock)
	o, err := s.PlaceOrder(context.Background(), "a", []LineRequest{{SKU: "A-9.0", Quantity: 1}}, testDelivery)
	if err != nil {
		t.Fatal(err)
	}
	return s, repo, stock, o
}

func TestStatusLifecycle(t *testing.T) {
	s, _, stock, o := placed(t)
	ctx := context.Background()
	for _, step := range []Status{StatusPaid, StatusShipped, StatusDelivered} {
		got, err := s.UpdateStatus(ctx, o.ID, step, false)
		if err != nil || got.Status != step {
			t.Fatalf("-> %s: %+v, %v", step, got, err)
		}
	}
	if _, err := s.UpdateStatus(ctx, o.ID, StatusCancelled, false); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("delivered orders cannot be cancelled: %v", err)
	}
	if _, err := s.UpdateStatus(ctx, o.ID, "lost", false); !errors.Is(err, ErrInvalidParameter) {
		t.Fatalf("unknown status: %v", err)
	}
	if len(stock.released) != 0 {
		t.Fatal("no stock should be released on the happy path")
	}
}

func TestCustomerCancelReleasesStock(t *testing.T) {
	s, _, stock, o := placed(t)
	ctx := context.Background()
	if _, err := s.UpdateStatus(ctx, o.ID, StatusPaid, true); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("customers cannot mark orders paid: %v", err)
	}
	got, err := s.UpdateStatus(ctx, o.ID, StatusCancelled, true)
	if err != nil || got.Status != StatusCancelled || len(stock.released) != 1 {
		t.Fatalf("cancel: %+v, %v, released=%v", got, err, stock.released)
	}
	// Cancelling again is a safe retry of the release.
	if _, err := s.UpdateStatus(ctx, o.ID, StatusCancelled, true); err != nil || len(stock.released) != 2 {
		t.Fatalf("repeat cancel: %v, released=%v", err, stock.released)
	}
}

func TestCustomerCannotCancelPaidOrder(t *testing.T) {
	s, _, _, o := placed(t)
	ctx := context.Background()
	if _, err := s.UpdateStatus(ctx, o.ID, StatusPaid, false); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateStatus(ctx, o.ID, StatusCancelled, true); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("want ErrNotAllowed, got %v", err)
	}
	if _, err := s.UpdateStatus(ctx, o.ID, StatusCancelled, false); err != nil {
		t.Fatalf("admins can cancel paid orders: %v", err)
	}
}

func TestConcurrentStatusUpdateIsRejected(t *testing.T) {
	s, repo, _, o := placed(t)
	repo.lostCAS = true
	if _, err := s.UpdateStatus(context.Background(), o.ID, StatusPaid, false); !errors.Is(err, ErrConcurrentUpdate) {
		t.Fatalf("want ErrConcurrentUpdate, got %v", err)
	}
}

func TestRepeatedPaidIsNoOp(t *testing.T) {
	s, _, _, o := placed(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if got, err := s.UpdateStatus(ctx, o.ID, StatusPaid, false); err != nil || got.Status != StatusPaid {
			t.Fatalf("attempt %d: %+v, %v", i, got, err)
		}
	}
}

func TestExpireUnpaidCancelsOnlyOldPendingOrders(t *testing.T) {
	repo, stock := newMemRepo(), &fakeStock{prices: map[string]int64{"A-9.0": 100}}
	svc := NewService(repo, accountVerifier{}, stock).(*orderService)
	ctx := context.Background()
	start := time.Now()
	svc.now = func() time.Time { return start }
	old, _ := svc.PlaceOrder(ctx, "a", []LineRequest{{SKU: "A-9.0", Quantity: 1}}, testDelivery)
	paid, _ := svc.PlaceOrder(ctx, "a", []LineRequest{{SKU: "A-9.0", Quantity: 1}}, testDelivery)
	if _, err := svc.UpdateStatus(ctx, paid.ID, StatusPaid, false); err != nil {
		t.Fatal(err)
	}
	svc.now = func() time.Time { return start.Add(20 * time.Minute) }
	fresh, _ := svc.PlaceOrder(ctx, "a", []LineRequest{{SKU: "A-9.0", Quantity: 1}}, testDelivery)

	svc.now = func() time.Time { return start.Add(31 * time.Minute) }
	n, err := svc.ExpireUnpaid(ctx, 30*time.Minute)
	if err != nil || n != 1 {
		t.Fatalf("expired %d, %v; want 1", n, err)
	}
	if repo.orders[old.ID].Status != StatusCancelled || repo.orders[paid.ID].Status != StatusPaid || repo.orders[fresh.ID].Status != StatusPending {
		t.Fatalf("wrong orders expired: old=%s paid=%s fresh=%s", repo.orders[old.ID].Status, repo.orders[paid.ID].Status, repo.orders[fresh.ID].Status)
	}
	if len(stock.released) != 1 || stock.released[0] != old.ID {
		t.Fatalf("expired order's stock must be released: %v", stock.released)
	}
}

var testDelivery = Delivery{
	Email:    "Shopper@Example.com",
	MethodID: "standard",
	Address:  Address{FirstName: "Asha", LastName: "Rao", Street1: "1 Main St", City: "Austin", PostalCode: "78701", Country: "us"},
}

func TestShippingIsAddedToTheTotal(t *testing.T) {
	repo, stock := newMemRepo(), &fakeStock{prices: map[string]int64{"CHEAP-9.0": 3000}}
	s := NewService(repo, accountVerifier{}, stock)
	express := testDelivery
	express.MethodID = "express"
	o, err := s.PlaceOrder(context.Background(), "a", []LineRequest{{SKU: "CHEAP-9.0", Quantity: 1}}, express)
	if err != nil {
		t.Fatal(err)
	}
	if o.SubtotalCents != 3000 || o.ShippingCents != 1500 || o.TotalCents != 4500 {
		t.Fatalf("subtotal=%d shipping=%d total=%d", o.SubtotalCents, o.ShippingCents, o.TotalCents)
	}
	if o.Email != "shopper@example.com" || o.Address.Country != "US" {
		t.Fatalf("delivery details must be normalized: %q %+v", o.Email, o.Address)
	}
	standard, _ := s.PlaceOrder(context.Background(), "a", []LineRequest{{SKU: "CHEAP-9.0", Quantity: 1}}, testDelivery)
	if standard.ShippingCents != 500 {
		t.Fatalf("standard under $75 costs $5, got %d", standard.ShippingCents)
	}
}

func TestDeliveryValidation(t *testing.T) {
	s := NewService(newMemRepo(), accountVerifier{}, &fakeStock{prices: map[string]int64{"A": 100}})
	for name, mutate := range map[string]func(*Delivery){
		"no email":       func(d *Delivery) { d.Email = "" },
		"bad email":      func(d *Delivery) { d.Email = "not-an-email" },
		"no street":      func(d *Delivery) { d.Address.Street1 = " " },
		"bad country":    func(d *Delivery) { d.Address.Country = "USA" },
		"unknown method": func(d *Delivery) { d.MethodID = "teleport" },
	} {
		d := testDelivery
		mutate(&d)
		if _, err := s.PlaceOrder(context.Background(), "a", []LineRequest{{SKU: "A", Quantity: 1}}, d); !errors.Is(err, ErrInvalidParameter) {
			t.Errorf("%s: want ErrInvalidParameter, got %v", name, err)
		}
	}
}

func TestStatsCountsRevenueFromPaidOrders(t *testing.T) {
	repo, stock := newMemRepo(), &fakeStock{prices: map[string]int64{"A-9.0": 10000}}
	s := NewService(repo, accountVerifier{}, stock)
	ctx := context.Background()
	paid, _ := s.PlaceOrder(ctx, "a", []LineRequest{{SKU: "A-9.0", Quantity: 1}}, testDelivery)
	s.UpdateStatus(ctx, paid.ID, StatusPaid, false)
	s.PlaceOrder(ctx, "a", []LineRequest{{SKU: "A-9.0", Quantity: 1}}, testDelivery) // pending
	st, err := s.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.ByStatus) != 5 || st.ByStatus[0].Status != StatusPending || st.ByStatus[0].Orders != 1 {
		t.Fatalf("every status must be listed in lifecycle order: %+v", st.ByStatus)
	}
	if st.RevenueCents != 10000 {
		t.Fatalf("revenue counts paid orders only (free shipping over $75), got %d", st.RevenueCents)
	}
	orders, total, err := s.ListOrders(ctx, OrderFilter{Status: "PAID"})
	if err != nil || total != 1 || orders[0].ID != paid.ID {
		t.Fatalf("status filter (case-insensitive): %v %d %v", orders, total, err)
	}
	if _, _, err := s.ListOrders(ctx, OrderFilter{Status: "lost"}); !errors.Is(err, ErrInvalidParameter) {
		t.Fatalf("unknown status: %v", err)
	}
}

func TestOrderChangesWriteOutboxEvents(t *testing.T) {
	s, repo, _, o := placed(t)
	ctx := context.Background()
	if _, err := s.UpdateStatus(ctx, o.ID, StatusPaid, false); err != nil {
		t.Fatal(err)
	}
	// A repeated (no-op) change and a rejected change write nothing.
	s.UpdateStatus(ctx, o.ID, StatusPaid, false)
	s.UpdateStatus(ctx, o.ID, StatusDelivered, false)
	if len(repo.outbox) != 2 {
		t.Fatalf("want placed + paid events, got %d", len(repo.outbox))
	}
	var placedEvt, paidEvt events.OrderEvent
	json.Unmarshal(repo.outbox[0].Payload, &placedEvt)
	json.Unmarshal(repo.outbox[1].Payload, &paidEvt)
	if placedEvt.Type != events.OrderPlaced || placedEvt.To != "pending" || placedEvt.Order.Email != "shopper@example.com" {
		t.Fatalf("placed event: %+v", placedEvt)
	}
	if paidEvt.Type != events.OrderStatusChanged || paidEvt.From != "pending" || paidEvt.To != "paid" || paidEvt.Order.Status != "paid" {
		t.Fatalf("paid event: %+v", paidEvt)
	}
	if repo.outbox[1].Key != o.ID || repo.outbox[1].Topic != events.OrdersTopic || paidEvt.ID == placedEvt.ID {
		t.Fatal("events are keyed by order, on the orders topic, with unique IDs")
	}
	if paidEvt.Order.Address == nil || len(paidEvt.Order.Lines) != 1 {
		t.Fatal("the event carries a full order snapshot")
	}
}
