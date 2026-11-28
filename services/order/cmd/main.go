package main

import (
	"context"
	"github.com/akash1723tripathi/go-microservices/account"
	"github.com/akash1723tripathi/go-microservices/catalog"
	"github.com/akash1723tripathi/go-microservices/events"
	"github.com/akash1723tripathi/go-microservices/order"
	"github.com/kelseyhightower/envconfig"
	"github.com/tinrab/retry"
	"log"
	"time"
)

type Config struct {
	DatabaseURL string `envconfig:"DATABASE_URL"`
	AccountURL  string `envconfig:"ACCOUNT_SERVICE_URL"`
	CatalogURL  string `envconfig:"CATALOG_SERVICE_URL"`
	// PaymentTimeout is how long a pending order holds stock before it is
	// cancelled for not being paid.
	PaymentTimeout time.Duration `envconfig:"ORDER_PAYMENT_TIMEOUT" default:"30m"`
	SweepInterval  time.Duration `envconfig:"ORDER_SWEEP_INTERVAL" default:"1m"`
	// KafkaBrokers receive order events from the outbox. Empty disables the relay
	// (events then wait in the outbox table until a broker is configured).
	KafkaBrokers []string `envconfig:"KAFKA_BROKERS"`
}

func main() {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		log.Fatal(err)
	}
	var r order.Repository
	retry.ForeverSleep(2*time.Second, func(_ int) (err error) {
		r, err = order.NewPostgresRepository(cfg.DatabaseURL)
		if err != nil {
			log.Println(err)
		}
		return
	})
	defer r.Close()
	accounts, err := account.NewClient(cfg.AccountURL)
	if err != nil {
		log.Fatal(err)
	}
	defer accounts.Close()
	stock, err := catalog.NewClient(cfg.CatalogURL)
	if err != nil {
		log.Fatal(err)
	}
	defer stock.Close()
	s := order.NewService(r, accounts, stock)
	go expireUnpaid(s, cfg.PaymentTimeout, cfg.SweepInterval)
	if len(cfg.KafkaBrokers) > 0 {
		go func() {
			retry.ForeverSleep(2*time.Second, func(_ int) error {
				err := order.EnsureTopic(cfg.KafkaBrokers[0], events.OrdersTopic, 3, 1)
				if err != nil {
					log.Printf("waiting for Kafka: %v", err)
				}
				return err
			})
			log.Printf("relaying the outbox to Kafka topic %q", events.OrdersTopic)
			order.RunRelay(context.Background(), r, order.NewKafkaPublisher(cfg.KafkaBrokers))
		}()
	} else {
		log.Println("KAFKA_BROKERS not set: order events stay in the outbox")
	}
	log.Println("Listening on port 8080...")
	log.Fatal(order.ListenGRPC(s, 8080))
}

func expireUnpaid(s order.Service, window, every time.Duration) {
	for range time.Tick(every) {
		ctx, cancel := context.WithTimeout(context.Background(), every)
		if n, err := s.ExpireUnpaid(ctx, window); err != nil {
			log.Printf("expiring unpaid orders: %v", err)
		} else if n > 0 {
			log.Printf("expired %d unpaid orders", n)
		}
		cancel()
	}
}
