// Command consumer reads order events from Kafka and queues customer emails
// on RabbitMQ.
package main

import (
	"context"
	"log"
	"os/signal"
	"syscall"
	"time"

	"github.com/akash1723tripathi/go-microservices/notification"
	"github.com/kelseyhightower/envconfig"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/tinrab/retry"
)

type Config struct {
	KafkaBrokers []string `envconfig:"KAFKA_BROKERS" required:"true"`
	RabbitMQURL  string   `envconfig:"RABBITMQ_URL" required:"true"`
}

func main() {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		log.Fatal(err)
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
	publisher, err := notification.NewRabbitPublisher(conn)
	if err != nil {
		log.Fatal(err)
	}

	reader := notification.NewOrderReader(cfg.KafkaBrokers)
	defer reader.Close()

	// A lost RabbitMQ connection ends the process; Docker restarts it and the
	// uncommitted Kafka offset makes it pick up where it left off.
	go func() {
		if err := <-conn.NotifyClose(make(chan *amqp.Error, 1)); err != nil {
			log.Fatalf("RabbitMQ connection closed: %v", err)
		}
	}()

	log.Println("notification consumer: reading order events")
	if err := notification.RunConsumer(ctx, reader, publisher); err != nil {
		log.Fatal(err)
	}
}
