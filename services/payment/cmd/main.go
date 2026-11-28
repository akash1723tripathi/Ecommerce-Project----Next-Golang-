package main

import (
	"log"
	"net/http"
	"time"

	"github.com/akash1723tripathi/go-microservices/order"
	"github.com/akash1723tripathi/go-microservices/payment"
	"github.com/kelseyhightower/envconfig"
	"github.com/tinrab/retry"
)

type Config struct {
	DatabaseURL string `envconfig:"DATABASE_URL" required:"true"`
	OrderURL    string `envconfig:"ORDER_SERVICE_URL" required:"true"`
	// StripeSecretKey must be a test key (sk_test_...).
	StripeSecretKey string `envconfig:"STRIPE_SECRET_KEY" required:"true"`
	// StripePublishableKey is handed to the browser for Stripe.js.
	StripePublishableKey string `envconfig:"STRIPE_PUBLISHABLE_KEY"`
	// StripeWebhookSecret (whsec_...) verifies webhook signatures.
	StripeWebhookSecret string `envconfig:"STRIPE_WEBHOOK_SECRET" required:"true"`
	// StripeAPIURL points at stripe-mock in local development. Empty = real Stripe.
	StripeAPIURL string `envconfig:"STRIPE_API_URL"`
}

func main() {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		log.Fatal(err)
	}
	provider, err := payment.NewStripeProvider(cfg.StripeSecretKey, cfg.StripeAPIURL)
	if err != nil {
		log.Fatal(err)
	}
	if cfg.StripeAPIURL != "" {
		log.Printf("using Stripe API at %s (mock)", cfg.StripeAPIURL)
	}

	var r payment.Repository
	retry.ForeverSleep(2*time.Second, func(_ int) (err error) {
		r, err = payment.NewPostgresRepository(cfg.DatabaseURL)
		if err != nil {
			log.Println(err)
		}
		return
	})
	defer r.Close()
	orders, err := order.NewClient(cfg.OrderURL)
	if err != nil {
		log.Fatal(err)
	}
	defer orders.Close()

	s := payment.NewService(r, provider, orders, cfg.StripePublishableKey)

	mux := http.NewServeMux()
	mux.Handle("/webhooks/stripe", payment.WebhookHandler(s, cfg.StripeWebhookSecret))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	webhookServer := &http.Server{Addr: ":8090", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		log.Println("Stripe webhooks on :8090/webhooks/stripe")
		log.Fatal(webhookServer.ListenAndServe())
	}()

	log.Println("Listening on port 8080...")
	log.Fatal(payment.ListenGRPC(s, 8080))
}
