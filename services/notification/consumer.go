package notification

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"github.com/akash1723tripathi/go-microservices/events"
	"github.com/segmentio/kafka-go"
)

// EventSource is the Kafka side: fetch a message, commit it once handled.
type EventSource interface {
	FetchMessage(ctx context.Context) (kafka.Message, error)
	CommitMessages(ctx context.Context, msgs ...kafka.Message) error
}

// NewOrderReader joins the "notifications" consumer group on the orders topic.
// Each order service event is handled by exactly one member of the group.
func NewOrderReader(brokers []string) *kafka.Reader {
	return kafka.NewReader(kafka.ReaderConfig{
		Brokers:     brokers,
		GroupID:     "notifications",
		Topic:       events.OrdersTopic,
		StartOffset: kafka.FirstOffset,
		MinBytes:    1,
		MaxBytes:    1 << 20,
		MaxWait:     time.Second,
	})
}

// HandleMessage decodes one Kafka message and, if it should send an email,
// queues the task. A malformed message is logged and skipped (retrying it
// would block the partition forever).
func HandleMessage(ctx context.Context, m kafka.Message, p TaskPublisher) error {
	var e events.OrderEvent
	if err := json.Unmarshal(m.Value, &e); err != nil {
		log.Printf("notification: skipping malformed event at %s/%d@%d: %v", m.Topic, m.Partition, m.Offset, err)
		return nil
	}
	task := Decide(e)
	if task == nil {
		return nil
	}
	if err := p.PublishTask(ctx, *task); err != nil {
		return err
	}
	log.Printf("notification: queued %s email for order %s (event %s)", task.Template, e.Order.ID, e.ID)
	return nil
}

// RunConsumer reads order events until ctx ends. The Kafka offset is only
// committed after the email task is safely in RabbitMQ, so a crash in
// between replays the event instead of losing the email.
func RunConsumer(ctx context.Context, src EventSource, p TaskPublisher) error {
	for {
		m, err := src.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		backoff := time.Second
		for {
			err := HandleMessage(ctx, m, p)
			if err == nil {
				break
			}
			log.Printf("notification: queueing email failed, retrying in %s: %v", backoff, err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(backoff):
			}
			backoff = min(backoff*2, 30*time.Second)
		}
		if err := src.CommitMessages(ctx, m); err != nil && ctx.Err() == nil {
			return err
		}
	}
}
