// Package payment takes payments for orders through Stripe PaymentIntents.
//
// Flow: the shopper asks to pay an order -> we create (or reuse) a
// PaymentIntent for the order total and hand its client secret to the
// browser -> Stripe.js collects the card -> Stripe calls our webhook ->
// we mark the order paid. The webhook, not the browser, is the source of
// truth: a browser can claim anything, a signed webhook cannot be forged.
package payment

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/akash1723tripathi/go-microservices/order"
	"github.com/segmentio/ksuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	ErrNotFound   = errors.New("order not found")
	ErrNotPayable = errors.New("this order can no longer be paid")
	ErrExists     = errors.New("payment already exists")
)

type Status string

const (
	StatusRequiresPayment Status = "requires_payment"
	StatusSucceeded       Status = "succeeded"
	StatusFailed          Status = "failed"
	StatusCanceled        Status = "canceled"
	StatusRefunded        Status = "refunded"
)

type Payment struct {
	ID          string
	OrderID     string
	AccountID   string
	IntentID    string
	AmountCents int64
	Currency    string
	Status      Status
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Session is what the browser needs to show Stripe's payment form.
type Session struct {
	Payment
	ClientSecret   string
	PublishableKey string
}

// Provider is the payment processor (Stripe). An interface so the logic can
// be tested without network calls.
type Provider interface {
	// CreateIntent must be idempotent per order: two calls for the same order
	// return the same intent.
	CreateIntent(ctx context.Context, orderID string, amountCents int64, currency string) (intentID, clientSecret string, err error)
	ClientSecret(ctx context.Context, intentID string) (string, error)
	// Refund must be idempotent per intent.
	Refund(ctx context.Context, intentID string) error
}

type Orders interface {
	GetOrder(ctx context.Context, id string) (*order.Order, error)
	UpdateStatus(ctx context.Context, id string, to order.Status, byCustomer bool) (*order.Order, error)
}

// IntentEvent is the part of a Stripe payment_intent.* webhook we use.
type IntentEvent struct {
	EventID        string
	Type           string
	IntentID       string
	OrderID        string // from the intent's metadata
	AmountReceived int64
	Currency       string
}

type Service interface {
	// PayOrder starts (or resumes) paying an order owned by accountID.
	PayOrder(ctx context.Context, orderID, accountID string) (*Session, error)
	// HandleIntentEvent applies a verified webhook event. Returning an error
	// makes Stripe retry the delivery later.
	HandleIntentEvent(ctx context.Context, e IntentEvent) error
	// PublishableKey is the Stripe key the browser uses (safe to share).
	PublishableKey() string
}

type service struct {
	repo           Repository
	provider       Provider
	orders         Orders
	publishableKey string
	now            func() time.Time
}

func NewService(repo Repository, provider Provider, orders Orders, publishableKey string) Service {
	return &service{repo: repo, provider: provider, orders: orders, publishableKey: publishableKey, now: time.Now}
}

func (s *service) PublishableKey() string { return s.publishableKey }

func (s *service) PayOrder(ctx context.Context, orderID, accountID string) (*Session, error) {
	o, err := s.orders.GetOrder(ctx, orderID)
	if status.Code(err) == codes.NotFound || (err == nil && o.AccountID != accountID) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if o.Status != order.StatusPending {
		return nil, fmt.Errorf("%w (it is %s)", ErrNotPayable, o.Status)
	}

	// Resume an existing payment, e.g. after a declined card or a page reload.
	if p, err := s.repo.GetByOrderID(ctx, orderID); err == nil {
		return s.resume(ctx, p)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}

	intentID, secret, err := s.provider.CreateIntent(ctx, o.ID, o.TotalCents, o.Currency)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	p := Payment{ID: ksuid.New().String(), OrderID: o.ID, AccountID: o.AccountID, IntentID: intentID,
		AmountCents: o.TotalCents, Currency: o.Currency, Status: StatusRequiresPayment, CreatedAt: now, UpdatedAt: now}
	if err := s.repo.Create(ctx, p); errors.Is(err, ErrExists) {
		// Another request created it first (double click); use that one.
		existing, err := s.repo.GetByOrderID(ctx, orderID)
		if err != nil {
			return nil, err
		}
		return s.resume(ctx, existing)
	} else if err != nil {
		return nil, err
	}
	return &Session{Payment: p, ClientSecret: secret, PublishableKey: s.publishableKey}, nil
}

func (s *service) resume(ctx context.Context, p *Payment) (*Session, error) {
	if p.Status != StatusRequiresPayment && p.Status != StatusFailed {
		return nil, fmt.Errorf("%w (payment is %s)", ErrNotPayable, p.Status)
	}
	secret, err := s.provider.ClientSecret(ctx, p.IntentID)
	if err != nil {
		return nil, err
	}
	return &Session{Payment: *p, ClientSecret: secret, PublishableKey: s.publishableKey}, nil
}

func (s *service) HandleIntentEvent(ctx context.Context, e IntentEvent) error {
	if seen, err := s.repo.EventSeen(ctx, e.EventID); err != nil || seen {
		return err
	}
	p, err := s.repo.GetByOrderID(ctx, e.OrderID)
	if errors.Is(err, ErrNotFound) || (err == nil && p.IntentID != e.IntentID) {
		// Not one of ours (e.g. another app on the same Stripe account).
		log.Printf("payment: ignoring %s for unknown intent %s", e.Type, e.IntentID)
		return s.repo.RecordEvent(ctx, e.EventID, e.Type)
	}
	if err != nil {
		return err
	}

	switch e.Type {
	case "payment_intent.succeeded":
		if err := s.succeeded(ctx, p, e); err != nil {
			return err
		}
	case "payment_intent.payment_failed":
		if p.Status == StatusRequiresPayment {
			if err := s.setStatus(ctx, p, StatusFailed); err != nil {
				return err
			}
		}
	case "payment_intent.canceled":
		if p.Status == StatusRequiresPayment || p.Status == StatusFailed {
			if err := s.setStatus(ctx, p, StatusCanceled); err != nil {
				return err
			}
		}
	}
	return s.repo.RecordEvent(ctx, e.EventID, e.Type)
}

func (s *service) succeeded(ctx context.Context, p *Payment, e IntentEvent) error {
	if p.Status == StatusSucceeded || p.Status == StatusRefunded {
		return nil
	}
	if e.AmountReceived != p.AmountCents || !strings.EqualFold(e.Currency, p.Currency) {
		// Never fulfil an order for the wrong amount. Flag it for a human.
		log.Printf("payment: ALERT order %s expected %d %s, Stripe reports %d %s; not marking paid",
			p.OrderID, p.AmountCents, p.Currency, e.AmountReceived, e.Currency)
		return s.setStatus(ctx, p, StatusFailed)
	}
	_, err := s.orders.UpdateStatus(ctx, p.OrderID, order.StatusPaid, false)
	if status.Code(err) == codes.FailedPrecondition {
		// The order was cancelled (e.g. it expired) before the money arrived:
		// give the money back instead of shipping.
		log.Printf("payment: order %s can no longer be paid (%v); refunding", p.OrderID, err)
		if err := s.provider.Refund(ctx, p.IntentID); err != nil {
			return err
		}
		return s.setStatus(ctx, p, StatusRefunded)
	}
	if err != nil {
		return err // Stripe will retry the webhook
	}
	return s.setStatus(ctx, p, StatusSucceeded)
}

func (s *service) setStatus(ctx context.Context, p *Payment, to Status) error {
	p.Status, p.UpdatedAt = to, s.now().UTC().Truncate(time.Microsecond)
	return s.repo.UpdateStatus(ctx, p.ID, to, p.UpdatedAt)
}
