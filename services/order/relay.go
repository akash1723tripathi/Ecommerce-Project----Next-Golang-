package order

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strconv"
	"time"

	"github.com/lib/pq"
	"github.com/segmentio/kafka-go"
)

// Publisher sends outbox events to the message broker. It must only return
// nil once the broker has durably accepted every event.
type Publisher interface {
	Publish(ctx context.Context, events []OutboxEvent) error
}

// RelayOutbox publishes up to batch unpublished events, oldest first, and
// marks them published. Rows are locked with SKIP LOCKED so several order
// service instances can relay side by side without sending an event twice
// at the same time. Delivery is at-least-once: if marking fails after a
// successful publish, the events go out again and consumers dedupe by ID.
func (r *postgresRepository) RelayOutbox(ctx context.Context, p Publisher, batch int) (int, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `
		SELECT id, event_id, topic, key, payload FROM outbox
		WHERE published_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED`, batch)
	if err != nil {
		return 0, err
	}
	var ids []int64
	var pending []OutboxEvent
	for rows.Next() {
		var id int64
		var e OutboxEvent
		if err := rows.Scan(&id, &e.ID, &e.Topic, &e.Key, &e.Payload); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
		pending = append(pending, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(pending) == 0 {
		return 0, err
	}
	if err := p.Publish(ctx, pending); err != nil {
		return 0, fmt.Errorf("publishing %d events: %w", len(pending), err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE outbox SET published_at = now() WHERE id = ANY($1)`, pq.Array(ids)); err != nil {
		return 0, err
	}
	return len(pending), tx.Commit()
}

// RunRelay keeps the outbox drained until ctx ends. It polls quickly while
// there is work and backs off while the outbox is empty or Kafka is down.
func RunRelay(ctx context.Context, r Repository, p Publisher) {
	relayer, ok := r.(interface {
		RelayOutbox(context.Context, Publisher, int) (int, error)
	})
	if !ok {
		log.Println("order: repository cannot relay the outbox")
		return
	}
	wait := time.Second
	for ctx.Err() == nil {
		n, err := relayer.RelayOutbox(ctx, p, 100)
		switch {
		case err != nil:
			log.Printf("order: outbox relay: %v (retrying in %s)", err, wait)
			wait = min(wait*2, 30*time.Second)
		case n > 0:
			wait = time.Second
			continue // more may be waiting
		default:
			wait = time.Second
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// ---------------------------------------------------------------------------
// Kafka
// ---------------------------------------------------------------------------

type kafkaPublisher struct{ w *kafka.Writer }

// NewKafkaPublisher writes with acks from all in-sync replicas. Events are
// keyed by order ID and hashed to a partition, so one order's events stay
// in order.
func NewKafkaPublisher(brokers []string) Publisher {
	return &kafkaPublisher{w: &kafka.Writer{
		Addr:         kafka.TCP(brokers...),
		Balancer:     &kafka.Hash{},
		RequiredAcks: kafka.RequireAll,
		BatchTimeout: 10 * time.Millisecond,
		MaxAttempts:  3,
	}}
}

func (k *kafkaPublisher) Publish(ctx context.Context, events []OutboxEvent) error {
	msgs := make([]kafka.Message, 0, len(events))
	for _, e := range events {
		msgs = append(msgs, kafka.Message{
			Topic:   e.Topic,
			Key:     []byte(e.Key),
			Value:   e.Payload,
			Headers: []kafka.Header{{Key: "event-id", Value: []byte(e.ID)}},
		})
	}
	return k.w.WriteMessages(ctx, msgs...)
}

// EnsureTopic creates a topic if it does not exist yet.
func EnsureTopic(broker, topic string, partitions, replicas int) error {
	conn, err := kafka.Dial("tcp", broker)
	if err != nil {
		return err
	}
	defer conn.Close()
	controller, err := conn.Controller()
	if err != nil {
		return err
	}
	cc, err := kafka.Dial("tcp", net.JoinHostPort(controller.Host, strconv.Itoa(controller.Port)))
	if err != nil {
		return err
	}
	defer cc.Close()
	err = cc.CreateTopics(kafka.TopicConfig{Topic: topic, NumPartitions: partitions, ReplicationFactor: replicas})
	if errors.Is(err, kafka.TopicAlreadyExists) {
		return nil
	}
	return err
}
