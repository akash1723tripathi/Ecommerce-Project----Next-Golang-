package payment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/akash1723tripathi/go-microservices/order"
	"github.com/stripe/stripe-go/v87/webhook"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type memRepo struct {
	byOrder map[string]*Payment
	events  map[string]bool
}

func newMemRepo() *memRepo {
	return &memRepo{byOrder: map[string]*Payment{}, events: map[string]bool{}}
}

func (r *memRepo) Close() {}
func (r *memRepo) Create(_ context.Context, p Payment) error {
	if _, ok := r.byOrder[p.OrderID]; ok {
		return ErrExists
	}
	r.byOrder[p.OrderID] = &p
	return nil
}
func (r *memRepo) GetByOrderID(_ context.Context, id string) (*Payment, error) {
	p, ok := r.byOrder[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *p
	return &cp, nil
}
func (r *memRepo) UpdateStatus(_ context.Context, id string, to Status, at time.Time) error {
	for _, p := range r.byOrder {
		if p.ID == id {
			p.Status, p.UpdatedAt = to, at
		}
	}
	return nil
}
func (r *memRepo) EventSeen(_ context.Context, id string) (bool, error) { return r.events[id], nil }
func (r *memRepo) RecordEvent(_ context.Context, id, _ string) error {
	r.events[id] = true
	return nil
}

type fakeProvider struct {
	created  int
	refunded []string
}

func (f *fakeProvider) CreateIntent(_ context.Context, orderID string, _ int64, _ string) (string, string, error) {
	f.created++
	return "pi_" + orderID, "pi_" + orderID + "_secret", nil
}
func (f *fakeProvider) ClientSecret(_ context.Context, intentID string) (string, error) {
	return intentID + "_secret", nil
}
func (f *fakeProvider) Refund(_ context.Context, intentID string) error {
	f.refunded = append(f.refunded, intentID)
	return nil
}

type fakeOrders struct {
	orders    map[string]*order.Order
	updateErr error
	paid      int
}

func (f *fakeOrders) GetOrder(_ context.Context, id string) (*order.Order, error) {
	o, ok := f.orders[id]
	if !ok {
		return nil, status.Error(codes.NotFound, "order not found")
	}
	return o, nil
}
func (f *fakeOrders) UpdateStatus(_ context.Context, id string, to order.Status, _ bool) (*order.Order, error) {
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	f.paid++
	f.orders[id].Status = to
	return f.orders[id], nil
}

func setup() (*service, *memRepo, *fakeProvider, *fakeOrders) {
	repo, prov := newMemRepo(), &fakeProvider{}
	orders := &fakeOrders{orders: map[string]*order.Order{
		"o1": {ID: "o1", AccountID: "a1", Status: order.StatusPending, TotalCents: 25100, Currency: "USD"},
	}}
	return NewService(repo, prov, orders, "pk_test_x").(*service), repo, prov, orders
}

func succeededEvent(id string) IntentEvent {
	return IntentEvent{EventID: id, Type: "payment_intent.succeeded", IntentID: "pi_o1", OrderID: "o1", AmountReceived: 25100, Currency: "usd"}
}

func TestPayOrderCreatesOnceAndResumes(t *testing.T) {
	s, _, prov, _ := setup()
	ctx := context.Background()
	first, err := s.PayOrder(ctx, "o1", "a1")
	if err != nil {
		t.Fatal(err)
	}
	if first.ClientSecret != "pi_o1_secret" || first.AmountCents != 25100 || first.PublishableKey != "pk_test_x" {
		t.Fatalf("unexpected session %+v", first)
	}
	again, err := s.PayOrder(ctx, "o1", "a1")
	if err != nil || again.ID != first.ID || prov.created != 1 {
		t.Fatalf("second call must reuse the payment: %+v, %v, created=%d", again, err, prov.created)
	}
}

func TestPayOrderGuards(t *testing.T) {
	s, _, _, orders := setup()
	ctx := context.Background()
	if _, err := s.PayOrder(ctx, "o1", "someone-else"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other account: %v", err)
	}
	if _, err := s.PayOrder(ctx, "missing", "a1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing order: %v", err)
	}
	orders.orders["o1"].Status = order.StatusCancelled
	if _, err := s.PayOrder(ctx, "o1", "a1"); !errors.Is(err, ErrNotPayable) {
		t.Fatalf("cancelled order: %v", err)
	}
}

func TestSucceededMarksPaidOnce(t *testing.T) {
	s, repo, _, orders := setup()
	ctx := context.Background()
	s.PayOrder(ctx, "o1", "a1")
	for i := 0; i < 2; i++ { // Stripe may deliver the same event twice
		if err := s.HandleIntentEvent(ctx, succeededEvent("evt_1")); err != nil {
			t.Fatal(err)
		}
	}
	if orders.orders["o1"].Status != order.StatusPaid || orders.paid != 1 || repo.byOrder["o1"].Status != StatusSucceeded {
		t.Fatalf("order=%s paidCalls=%d payment=%s", orders.orders["o1"].Status, orders.paid, repo.byOrder["o1"].Status)
	}
	if _, err := s.PayOrder(ctx, "o1", "a1"); !errors.Is(err, ErrNotPayable) {
		t.Fatalf("paid order must not be payable again: %v", err)
	}
}

func TestWrongAmountIsNotFulfilled(t *testing.T) {
	s, repo, _, orders := setup()
	ctx := context.Background()
	s.PayOrder(ctx, "o1", "a1")
	e := succeededEvent("evt_2")
	e.AmountReceived = 100
	if err := s.HandleIntentEvent(ctx, e); err != nil {
		t.Fatal(err)
	}
	if orders.orders["o1"].Status != order.StatusPending || repo.byOrder["o1"].Status != StatusFailed {
		t.Fatal("an underpaid order must not be marked paid")
	}
}

func TestPaymentForCancelledOrderIsRefunded(t *testing.T) {
	s, repo, prov, orders := setup()
	ctx := context.Background()
	s.PayOrder(ctx, "o1", "a1")
	orders.updateErr = status.Error(codes.FailedPrecondition, "order cannot move to that status: cancelled -> paid")
	if err := s.HandleIntentEvent(ctx, succeededEvent("evt_3")); err != nil {
		t.Fatal(err)
	}
	if len(prov.refunded) != 1 || repo.byOrder["o1"].Status != StatusRefunded {
		t.Fatalf("refunds=%v payment=%s", prov.refunded, repo.byOrder["o1"].Status)
	}
}

func TestOrderServiceDownMeansRetry(t *testing.T) {
	s, repo, _, orders := setup()
	ctx := context.Background()
	s.PayOrder(ctx, "o1", "a1")
	orders.updateErr = status.Error(codes.Unavailable, "down")
	if err := s.HandleIntentEvent(ctx, succeededEvent("evt_4")); err == nil {
		t.Fatal("must return an error so Stripe retries")
	}
	if repo.events["evt_4"] {
		t.Fatal("a failed event must not be recorded as handled")
	}
	orders.updateErr = nil
	if err := s.HandleIntentEvent(ctx, succeededEvent("evt_4")); err != nil || orders.orders["o1"].Status != order.StatusPaid {
		t.Fatalf("retry should succeed: %v", err)
	}
}

func TestUnknownIntentIsIgnored(t *testing.T) {
	s, _, _, _ := setup()
	e := succeededEvent("evt_5")
	e.OrderID = "not-ours"
	if err := s.HandleIntentEvent(context.Background(), e); err != nil {
		t.Fatalf("unknown intents are acknowledged, not retried: %v", err)
	}
}

func TestWebhookSignature(t *testing.T) {
	s, _, _, orders := setup()
	s.PayOrder(context.Background(), "o1", "a1")
	h := WebhookHandler(s, "whsec_test")
	body := []byte(fmt.Sprintf(`{"id":"evt_9","object":"event","type":"payment_intent.succeeded","api_version":"2020-01-01",
		"data":{"object":{"id":"pi_o1","object":"payment_intent","amount_received":25100,"currency":"usd","metadata":{"order_id":"o1"}}}}`))

	post := func(header string) int {
		req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", strings.NewReader(string(body)))
		req.Header.Set("Stripe-Signature", header)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := post("t=1,v1=deadbeef"); code != http.StatusBadRequest {
		t.Fatalf("bad signature: %d", code)
	}
	wrongSecret := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: "whsec_other"})
	if code := post(wrongSecret.Header); code != http.StatusBadRequest {
		t.Fatalf("wrong secret: %d", code)
	}
	stale := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: "whsec_test", Timestamp: time.Now().Add(-time.Hour)})
	if code := post(stale.Header); code != http.StatusBadRequest {
		t.Fatalf("replayed (old) event: %d", code)
	}
	if orders.orders["o1"].Status != order.StatusPending {
		t.Fatal("rejected webhooks must not change the order")
	}
	good := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: "whsec_test"})
	if code := post(good.Header); code != http.StatusOK || orders.orders["o1"].Status != order.StatusPaid {
		t.Fatalf("valid webhook: code=%d order=%s", code, orders.orders["o1"].Status)
	}
}
