package payment

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

const maxWebhookBytes = 64 << 10

// WebhookHandler receives Stripe events. It verifies the Stripe-Signature
// header (HMAC-SHA256 over the raw body with the endpoint secret, plus a
// 5-minute timestamp window against replays) before trusting anything.
func WebhookHandler(s Service, secret string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBytes))
		if err != nil {
			http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
			return
		}
		// The account's API version may differ from the library's; we only
		// read stable PaymentIntent fields, so a mismatch is fine.
		event, err := webhook.ConstructEventWithOptions(payload, r.Header.Get("Stripe-Signature"), secret,
			webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true})
		if err != nil {
			http.Error(w, "invalid signature", http.StatusBadRequest)
			return
		}
		if !strings.HasPrefix(string(event.Type), "payment_intent.") {
			w.WriteHeader(http.StatusOK) // not interested, but acknowledge
			return
		}
		var pi stripe.PaymentIntent
		if err := json.Unmarshal(event.Data.Raw, &pi); err != nil {
			http.Error(w, "bad payment intent", http.StatusBadRequest)
			return
		}
		err = s.HandleIntentEvent(r.Context(), IntentEvent{
			EventID:        event.ID,
			Type:           string(event.Type),
			IntentID:       pi.ID,
			OrderID:        pi.Metadata["order_id"],
			AmountReceived: pi.AmountReceived,
			Currency:       string(pi.Currency),
		})
		if err != nil {
			log.Printf("payment: webhook %s (%s) failed, Stripe will retry: %v", event.ID, event.Type, err)
			http.Error(w, "temporary failure", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}
