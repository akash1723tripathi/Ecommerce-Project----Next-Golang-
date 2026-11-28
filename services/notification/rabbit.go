package notification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/akash1723tripathi/go-microservices/events"
	amqp "github.com/rabbitmq/amqp091-go"
)

// DeclareQueues sets up the email work queue. It is a quorum queue (replicated,
// durable) with a delivery limit: after MaxEmailAttempts failed deliveries a
// message is dead-lettered to DeadEmailQueue instead of retrying forever.
func DeclareQueues(ch *amqp.Channel) error {
	if _, err := ch.QueueDeclare(events.DeadEmailQueue, true, false, false, false, amqp.Table{
		"x-queue-type": "quorum",
	}); err != nil {
		return fmt.Errorf("declaring %s: %w", events.DeadEmailQueue, err)
	}
	_, err := ch.QueueDeclare(events.SendEmailQueue, true, false, false, false, amqp.Table{
		"x-queue-type":              "quorum",
		"x-delivery-limit":          events.MaxEmailAttempts,
		"x-dead-letter-exchange":    "",
		"x-dead-letter-routing-key": events.DeadEmailQueue,
	})
	if err != nil {
		return fmt.Errorf("declaring %s: %w", events.SendEmailQueue, err)
	}
	return nil
}

// TaskPublisher puts email tasks on the work queue.
type TaskPublisher interface {
	PublishTask(ctx context.Context, t events.EmailTask) error
}

// RabbitPublisher publishes persistent messages and waits for the broker's
// confirm, so a task is only reported as sent once RabbitMQ has stored it.
type RabbitPublisher struct{ ch *amqp.Channel }

func NewRabbitPublisher(conn *amqp.Connection) (*RabbitPublisher, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := DeclareQueues(ch); err != nil {
		return nil, err
	}
	if err := ch.Confirm(false); err != nil {
		return nil, fmt.Errorf("enabling publisher confirms: %w", err)
	}
	return &RabbitPublisher{ch: ch}, nil
}

var errNacked = errors.New("rabbitmq did not confirm the message")

func (p *RabbitPublisher) PublishTask(ctx context.Context, t events.EmailTask) error {
	body, err := json.Marshal(t)
	if err != nil {
		return err
	}
	confirm, err := p.ch.PublishWithDeferredConfirmWithContext(ctx, "", events.SendEmailQueue, true, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    t.ID,
		Type:         t.Template,
		Body:         body,
	})
	if err != nil {
		return err
	}
	ok, err := confirm.WaitContext(ctx)
	if err != nil {
		return err
	}
	if !ok {
		return errNacked
	}
	return nil
}
