package notification

import (
	"container/list"
	"context"
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/akash1723tripathi/go-microservices/events"
	amqp "github.com/rabbitmq/amqp091-go"
)

// recentlySent remembers the last IDs this worker sent, so a redelivered task
// (e.g. after a consumer rebalance replays an event) is not mailed twice
// while the worker is running. Across restarts delivery is at-least-once.
type recentlySent struct {
	mu    sync.Mutex
	max   int
	order *list.List
	seen  map[string]*list.Element
}

func newRecentlySent(max int) *recentlySent {
	return &recentlySent{max: max, order: list.New(), seen: map[string]*list.Element{}}
}

func (r *recentlySent) has(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.seen[id]
	return ok
}

func (r *recentlySent) add(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.seen[id]; ok {
		return
	}
	r.seen[id] = r.order.PushBack(id)
	if r.order.Len() > r.max {
		oldest := r.order.Front()
		r.order.Remove(oldest)
		delete(r.seen, oldest.Value.(string))
	}
}

// Worker sends queued emails.
type Worker struct {
	Mailer        Mailer
	StorefrontURL string
	sent          *recentlySent
}

func NewWorker(m Mailer, storefrontURL string) *Worker {
	return &Worker{Mailer: m, StorefrontURL: storefrontURL, sent: newRecentlySent(10_000)}
}

// Outcome of handling one delivery.
type Outcome int

const (
	Ack     Outcome = iota // done (sent, duplicate, or a task that can never succeed)
	Requeue                // temporary failure: try again later
)

// Handle renders and sends one task body.
func (w *Worker) Handle(body []byte) Outcome {
	var t events.EmailTask
	if err := json.Unmarshal(body, &t); err != nil {
		log.Printf("email: dropping malformed task: %v", err)
		return Ack
	}
	if w.sent.has(t.ID) {
		log.Printf("email: %s already sent, skipping duplicate", t.ID)
		return Ack
	}
	e, err := Render(t, w.StorefrontURL)
	if err != nil {
		log.Printf("email: cannot render %s: %v", t.ID, err)
		return Ack // retrying cannot fix an unknown template
	}
	if err := w.Mailer.Send(t.To, e, t.ID); err != nil {
		log.Printf("email: sending %s to order %s failed: %v", t.Template, t.Order.ID, err)
		return Requeue
	}
	w.sent.add(t.ID)
	log.Printf("email: sent %s for order %s", t.Template, t.Order.ID)
	return Ack
}

// Run consumes the work queue until ctx ends. Messages are acked only after
// the mail is sent. A failure is requeued after a short pause; RabbitMQ
// dead-letters the message after MaxEmailAttempts deliveries.
func (w *Worker) Run(ctx context.Context, ch *amqp.Channel) error {
	if err := DeclareQueues(ch); err != nil {
		return err
	}
	if err := ch.Qos(5, 0, false); err != nil {
		return err
	}
	deliveries, err := ch.ConsumeWithContext(ctx, events.SendEmailQueue, "email-worker", false, false, false, false, nil)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return amqp.ErrClosed
			}
			if w.Handle(d.Body) == Ack {
				_ = d.Ack(false)
				continue
			}
			// Back off a little so a down SMTP server is not hammered.
			attempt, _ := d.Headers["x-delivery-count"].(int64)
			time.Sleep(time.Duration(attempt+1) * 2 * time.Second)
			_ = d.Nack(false, true)
		}
	}
}
