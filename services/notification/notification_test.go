package notification

import (
	"context"
	"encoding/json"
	"errors"
	"net/mail"
	"strings"
	"testing"

	"github.com/akash1723tripathi/go-microservices/events"
	"github.com/segmentio/kafka-go"
)

func order() events.Order {
	return events.Order{
		ID: "3MkFJkKkzUtpYsJ2uRjlYCXoJrt", Email: "asha@example.com", Status: "paid",
		SubtotalCents: 23800, ShippingCents: 0, TotalCents: 23800, Currency: "USD",
		Address: &events.Address{FirstName: "Asha", LastName: "Rao", Street1: "1 Main St", City: "Austin", PostalCode: "78701", CountryArea: "TX", Country: "US"},
		Lines:   []events.OrderLine{{SKU: "PACE-RUNNER-9.5", Name: "Pace <Runner>", Size: 9.5, UnitPriceCents: 11900, Quantity: 2}},
	}
}

func change(from, to string) events.OrderEvent {
	return events.OrderEvent{ID: "evt-" + to, Type: events.OrderStatusChanged, From: from, To: to, Order: order()}
}

func TestDecide(t *testing.T) {
	cases := []struct {
		event events.OrderEvent
		want  string
	}{
		{change("pending", "paid"), events.TemplateOrderConfirmed},
		{change("paid", "shipped"), events.TemplateOrderShipped},
		{change("shipped", "delivered"), events.TemplateOrderDelivered},
		{change("paid", "cancelled"), events.TemplateOrderCancelled},
		{change("pending", "cancelled"), ""}, // unpaid order expired: no email
		{events.OrderEvent{ID: "e", Type: events.OrderPlaced, To: "pending", Order: order()}, ""},
	}
	for _, c := range cases {
		got := Decide(c.event)
		if (got == nil) != (c.want == "") || (got != nil && (got.Template != c.want || got.To != "asha@example.com" || got.ID != c.event.ID)) {
			t.Errorf("%s->%s (%s): got %+v, want %q", c.event.From, c.event.To, c.event.Type, got, c.want)
		}
	}
	noEmail := change("pending", "paid")
	noEmail.Order.Email = ""
	if Decide(noEmail) != nil {
		t.Error("an order without an email sends nothing")
	}
}

func TestRenderEscapesAndTotals(t *testing.T) {
	e, err := Render(events.EmailTask{ID: "evt", To: "asha@example.com", Template: events.TemplateOrderConfirmed, Order: order()}, "https://shop.example/")
	if err != nil {
		t.Fatal(err)
	}
	if e.Subject != "Your Stride order is confirmed" {
		t.Fatalf("subject %q", e.Subject)
	}
	for _, want := range []string{"Pace &lt;Runner&gt;", "US 9.5", "$238.00", "Free", "Austin TX 78701", "https://shop.example/en/default/account/orders", "#LYCXOJRT"} {
		if !strings.Contains(e.HTML, want) {
			t.Errorf("HTML is missing %q", want)
		}
	}
	if strings.Contains(e.HTML, "<Runner>") {
		t.Error("product names must be HTML-escaped")
	}
	if !strings.Contains(e.Text, "Pace <Runner> (US 9.5) x2: $238.00") || !strings.Contains(e.Text, "Total:    $238.00") {
		t.Errorf("text body:\n%s", e.Text)
	}
	if _, err := Render(events.EmailTask{Template: "nope", Order: order()}, ""); err == nil {
		t.Error("unknown template must fail")
	}
}

func TestBuildMessage(t *testing.T) {
	msg, err := buildMessage(mail.Address{Name: "Stride", Address: "orders@stride.dev"}, mail.Address{Address: "asha@example.com"},
		Email{Subject: "Your Stride order is confirmed", HTML: "<p>hi</p>", Text: "hi"}, "evt-1", "localhost")
	if err != nil {
		t.Fatal(err)
	}
	s := string(msg)
	for _, want := range []string{"From: \"Stride\" <orders@stride.dev>", "To: <asha@example.com>", "Message-ID: <evt-1@stride.dev>",
		"multipart/alternative", "Content-Type: text/plain", "Content-Type: text/html"} {
		if !strings.Contains(s, want) {
			t.Errorf("message is missing %q", want)
		}
	}
}

type fakeMailer struct {
	sent []string
	err  error
}

func (f *fakeMailer) Send(to string, e Email, id string) error {
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, id)
	return nil
}

func TestWorkerAcksOnlyAfterSendingAndSkipsDuplicates(t *testing.T) {
	m := &fakeMailer{}
	w := NewWorker(m, "https://shop.example")
	body, _ := json.Marshal(events.EmailTask{ID: "evt-1", To: "asha@example.com", Template: events.TemplateOrderShipped, Order: order()})
	if w.Handle(body) != Ack || w.Handle(body) != Ack || len(m.sent) != 1 {
		t.Fatalf("a redelivered task must be acked but mailed once, sent=%v", m.sent)
	}
	m.err = errors.New("smtp down")
	body2, _ := json.Marshal(events.EmailTask{ID: "evt-2", To: "asha@example.com", Template: events.TemplateOrderShipped, Order: order()})
	if w.Handle(body2) != Requeue {
		t.Fatal("a send failure must be requeued")
	}
	m.err = nil
	if w.Handle(body2) != Ack || len(m.sent) != 2 {
		t.Fatal("the retry sends it")
	}
	if w.Handle([]byte("{not json")) != Ack {
		t.Fatal("malformed tasks are dropped, not retried forever")
	}
}

type fakePublisher struct {
	tasks []events.EmailTask
	err   error
}

func (f *fakePublisher) PublishTask(_ context.Context, t events.EmailTask) error {
	if f.err != nil {
		return f.err
	}
	f.tasks = append(f.tasks, t)
	return nil
}

func TestHandleMessage(t *testing.T) {
	p := &fakePublisher{}
	value, _ := json.Marshal(change("pending", "paid"))
	if err := HandleMessage(context.Background(), kafka.Message{Value: value}, p); err != nil || len(p.tasks) != 1 {
		t.Fatalf("paid event queues an email: %v %v", err, p.tasks)
	}
	if err := HandleMessage(context.Background(), kafka.Message{Value: []byte("garbage")}, p); err != nil {
		t.Fatal("malformed events are skipped, not retried")
	}
	p.err = errors.New("rabbit down")
	if err := HandleMessage(context.Background(), kafka.Message{Value: value}, p); err == nil {
		t.Fatal("a publish failure must be returned so the offset is not committed")
	}
}
