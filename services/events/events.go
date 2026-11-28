// Package events is the contract for messages between services: the Kafka
// order events and the RabbitMQ email tasks. Producers and consumers import
// only this package, so they stay independent of each other's internals.
package events

import "time"

const (
	// OrdersTopic carries every order event, keyed by order ID so all events
	// of one order land on one partition and stay in order.
	OrdersTopic = "orders"

	OrderPlaced        = "order.placed"
	OrderStatusChanged = "order.status_changed"

	// SendEmailQueue is the RabbitMQ work queue of emails to send.
	SendEmailQueue = "send-email"
	// DeadEmailQueue holds emails that failed MaxEmailAttempts times.
	DeadEmailQueue   = "send-email.dead"
	MaxEmailAttempts = 5
)

type Address struct {
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
	Company     string `json:"company,omitempty"`
	Street1     string `json:"street1"`
	Street2     string `json:"street2,omitempty"`
	City        string `json:"city"`
	PostalCode  string `json:"postalCode"`
	CountryArea string `json:"countryArea,omitempty"`
	Country     string `json:"country"`
	Phone       string `json:"phone,omitempty"`
}

type OrderLine struct {
	SKU            string  `json:"sku"`
	Name           string  `json:"name"`
	Size           float64 `json:"size"`
	UnitPriceCents int64   `json:"unitPriceCents"`
	Quantity       int32   `json:"quantity"`
}

// Order is a snapshot of the order when the event happened, so consumers
// never need to call back into the order service.
type Order struct {
	ID             string      `json:"id"`
	AccountID      string      `json:"accountId"`
	Email          string      `json:"email"`
	Status         string      `json:"status"`
	SubtotalCents  int64       `json:"subtotalCents"`
	ShippingCents  int64       `json:"shippingCents"`
	TotalCents     int64       `json:"totalCents"`
	Currency       string      `json:"currency"`
	ShippingMethod string      `json:"shippingMethod,omitempty"`
	Address        *Address    `json:"shippingAddress,omitempty"`
	Lines          []OrderLine `json:"lines"`
	CreatedAt      time.Time   `json:"createdAt"`
}

// OrderEvent is published on OrdersTopic.
type OrderEvent struct {
	ID         string    `json:"id"` // unique per event; consumers dedupe on it
	Type       string    `json:"type"`
	OccurredAt time.Time `json:"occurredAt"`
	From       string    `json:"from,omitempty"` // previous status (status changes only)
	To         string    `json:"to"`
	Order      Order     `json:"order"`
}

// EmailTask is a message on SendEmailQueue.
type EmailTask struct {
	ID       string `json:"id"` // the source event ID
	To       string `json:"to"`
	Template string `json:"template"`
	Order    Order  `json:"order"`
}

// Email templates the worker knows.
const (
	TemplateOrderConfirmed = "order_confirmed"
	TemplateOrderShipped   = "order_shipped"
	TemplateOrderDelivered = "order_delivered"
	TemplateOrderCancelled = "order_cancelled"
)
