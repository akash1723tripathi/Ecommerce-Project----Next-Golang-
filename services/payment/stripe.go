package payment

import (
	"context"
	"errors"
	"strings"

	"github.com/stripe/stripe-go/v87"
)

// ErrLiveKey stops the demo from ever charging real cards.
var ErrLiveKey = errors.New("live Stripe keys are not allowed; use a test key (sk_test_...)")

type stripeProvider struct {
	client *stripe.Client
}

// NewStripeProvider builds the Stripe client. apiURL is optional and points
// the client at stripe-mock for offline development and tests.
func NewStripeProvider(secretKey, apiURL string) (Provider, error) {
	if !strings.HasPrefix(secretKey, "sk_test_") {
		return nil, ErrLiveKey
	}
	var opts []stripe.ClientOption
	if apiURL != "" {
		opts = append(opts, stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: stripe.String(apiURL)})))
	}
	return &stripeProvider{client: stripe.NewClient(secretKey, opts...)}, nil
}

func (s *stripeProvider) CreateIntent(ctx context.Context, orderID string, amountCents int64, currency string) (string, string, error) {
	params := &stripe.PaymentIntentCreateParams{
		Amount:   stripe.Int64(amountCents),
		Currency: stripe.String(strings.ToLower(currency)),
		AutomaticPaymentMethods: &stripe.PaymentIntentCreateAutomaticPaymentMethodsParams{
			Enabled: stripe.Bool(true),
		},
		Description: stripe.String("Stride order " + orderID),
		Metadata:    map[string]string{"order_id": orderID},
	}
	// Same key for the same order: a retried request returns the same intent
	// instead of creating a second one.
	params.SetIdempotencyKey("order-" + orderID)
	pi, err := s.client.V1PaymentIntents.Create(ctx, params)
	if err != nil {
		return "", "", err
	}
	return pi.ID, pi.ClientSecret, nil
}

func (s *stripeProvider) ClientSecret(ctx context.Context, intentID string) (string, error) {
	pi, err := s.client.V1PaymentIntents.Retrieve(ctx, intentID, nil)
	if err != nil {
		return "", err
	}
	return pi.ClientSecret, nil
}

func (s *stripeProvider) Refund(ctx context.Context, intentID string) error {
	params := &stripe.RefundCreateParams{PaymentIntent: stripe.String(intentID)}
	params.SetIdempotencyKey("refund-" + intentID)
	_, err := s.client.V1Refunds.Create(ctx, params)
	return err
}
