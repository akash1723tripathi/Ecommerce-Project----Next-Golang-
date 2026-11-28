// Command emailworker sends the emails queued on RabbitMQ over SMTP.
package main

import (
	"context"
	"log"
	"net/mail"
	"os/signal"
	"syscall"
	"time"

	"github.com/akash1723tripathi/go-microservices/notification"
	"github.com/kelseyhightower/envconfig"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/tinrab/retry"
)

type Config struct {
	RabbitMQURL string `envconfig:"RABBITMQ_URL" required:"true"`
	SMTPHost    string `envconfig:"SMTP_HOST" required:"true"`
	SMTPPort    string `envconfig:"SMTP_PORT" default:"587"`
	// SMTPUsername / SMTPPassword are optional (Mailpit needs none).
	SMTPUsername string `envconfig:"SMTP_USERNAME"`
	SMTPPassword string `envconfig:"SMTP_PASSWORD"`
	From         string `envconfig:"EMAIL_FROM" default:"Stride <orders@stride.dev>"`
	// StorefrontURL is used for links in the emails.
	StorefrontURL string `envconfig:"STOREFRONT_URL" default:"http://localhost:3000"`
}

func main() {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		log.Fatal(err)
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		log.Fatalf("EMAIL_FROM: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var conn *amqp.Connection
	retry.ForeverSleep(2*time.Second, func(_ int) (err error) {
		if conn, err = amqp.Dial(cfg.RabbitMQURL); err != nil {
			log.Printf("waiting for RabbitMQ: %v", err)
		}
		return
	})
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		log.Fatal(err)
	}

	worker := notification.NewWorker(notification.SMTPMailer{
		Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: *from,
	}, cfg.StorefrontURL)

	log.Printf("email worker: sending through %s:%s", cfg.SMTPHost, cfg.SMTPPort)
	if err := worker.Run(ctx, ch); err != nil {
		log.Fatal(err) // Docker restarts the worker; unacked messages are redelivered
	}
}
