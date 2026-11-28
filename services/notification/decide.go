// Package notification turns order events into customer emails.
//
//	order service --(outbox relay)--> Kafka "orders"
//	  --> consumer (this package, Kafka consumer group "notifications")
//	  --> RabbitMQ "send-email" (quorum queue, 5 attempts, then "send-email.dead")
//	  --> email worker --> SMTP
//
// Every hop is at-least-once: a message is acknowledged only after the next
// hop has durably accepted it.
package notification

import "github.com/akash1723tripathi/go-microservices/events"

// Decide maps an order event to the email it should trigger, or nil.
// Placing an order sends nothing (it is not paid yet), and neither does an
// unpaid order expiring: only changes the customer cares about send mail.
func Decide(e events.OrderEvent) *events.EmailTask {
	if e.Type != events.OrderStatusChanged || e.Order.Email == "" {
		return nil
	}
	var template string
	switch e.To {
	case "paid":
		template = events.TemplateOrderConfirmed
	case "shipped":
		template = events.TemplateOrderShipped
	case "delivered":
		template = events.TemplateOrderDelivered
	case "cancelled":
		if e.From != "paid" {
			return nil // an unpaid order expiring or abandoned: no email
		}
		template = events.TemplateOrderCancelled
	default:
		return nil
	}
	return &events.EmailTask{ID: e.ID, To: e.Order.Email, Template: template, Order: e.Order}
}
