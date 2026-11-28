package order

import (
	"encoding/json"
	"time"

	"github.com/akash1723tripathi/go-microservices/events"
	"github.com/segmentio/ksuid"
)

// OutboxEvent is an event written in the same transaction as the order
// change it describes (transactional outbox). A relay publishes it to Kafka
// afterwards, so an event exists if and only if its change was committed.
type OutboxEvent struct {
	ID      string
	Topic   string
	Key     string
	Payload []byte
}

func snapshot(o Order) events.Order {
	s := events.Order{
		ID: o.ID, AccountID: o.AccountID, Email: o.Email, Status: string(o.Status),
		SubtotalCents: o.SubtotalCents, ShippingCents: o.ShippingCents, TotalCents: o.TotalCents,
		Currency: o.Currency, ShippingMethod: o.ShippingID, CreatedAt: o.CreatedAt,
		Lines: make([]events.OrderLine, 0, len(o.Lines)),
	}
	if a := o.Address; a != nil {
		s.Address = &events.Address{
			FirstName: a.FirstName, LastName: a.LastName, Company: a.Company, Street1: a.Street1, Street2: a.Street2,
			City: a.City, PostalCode: a.PostalCode, CountryArea: a.CountryArea, Country: a.Country, Phone: a.Phone,
		}
	}
	for _, l := range o.Lines {
		s.Lines = append(s.Lines, events.OrderLine{SKU: l.SKU, Name: l.Name, Size: l.Size, UnitPriceCents: l.UnitPriceCents, Quantity: l.Quantity})
	}
	return s
}

func newOrderEvent(eventType string, from, to Status, o Order, at time.Time) OutboxEvent {
	e := events.OrderEvent{
		ID:         ksuid.New().String(),
		Type:       eventType,
		OccurredAt: at,
		From:       string(from),
		To:         string(to),
		Order:      snapshot(o),
	}
	payload, _ := json.Marshal(e) // plain structs: cannot fail
	return OutboxEvent{ID: e.ID, Topic: events.OrdersTopic, Key: o.ID, Payload: payload}
}
