package graphql

import (
	"context"
)

// PayOrder returns what the browser needs to collect payment with Stripe.js.
// The order is marked PAID only by the signed Stripe webhook, never by the
// browser.
func (r *mutationResolver) PayOrder(ctx context.Context, orderID string) (*PaymentSession, error) {
	claims, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout*3) // includes a Stripe API call
	defer cancel()
	s, err := r.server.paymentClient.PayOrder(ctx, orderID, claims.AccountID)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return &PaymentSession{
		PaymentID:      s.ID,
		OrderID:        s.OrderID,
		Status:         string(s.Status),
		Amount:         float64(s.AmountCents) / 100,
		AmountCents:    int(s.AmountCents),
		Currency:       s.Currency,
		ClientSecret:   s.ClientSecret,
		PublishableKey: s.PublishableKey,
	}, nil
}
