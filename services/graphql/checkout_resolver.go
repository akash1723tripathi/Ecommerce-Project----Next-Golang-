package graphql

import (
	"context"
	"encoding/json"
	"log"
	"net/mail"
	"strings"

	"github.com/akash1723tripathi/go-microservices/cart"
	"github.com/akash1723tripathi/go-microservices/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ---------------------------------------------------------------------------
// Checkout details on the cart
// ---------------------------------------------------------------------------

func (r *mutationResolver) CartSetEmail(ctx context.Context, cartID, email string) (*Cart, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email || len(email) > 254 {
		return nil, errBadInput("enter a valid email address")
	}
	return r.updateDetails(ctx, cartID, cart.DetailsUpdate{Email: &email}, true)
}

func (r *mutationResolver) CartSetShippingAddress(ctx context.Context, cartID string, in AddressInput) (*Cart, error) {
	encoded, err := encodeAddress(in)
	if err != nil {
		return nil, err
	}
	return r.updateDetails(ctx, cartID, cart.DetailsUpdate{ShippingAddress: &encoded}, true)
}

// CartSetBillingAddress does not touch a pending order: orders do not store
// the billing address (Stripe keeps it with the payment).
func (r *mutationResolver) CartSetBillingAddress(ctx context.Context, cartID string, in AddressInput) (*Cart, error) {
	encoded, err := encodeAddress(in)
	if err != nil {
		return nil, err
	}
	return r.updateDetails(ctx, cartID, cart.DetailsUpdate{BillingAddress: &encoded}, false)
}

func (r *mutationResolver) CartSetDeliveryMethod(ctx context.Context, cartID, methodID string) (*Cart, error) {
	if _, err := order.ShippingCents(methodID, 0); err != nil {
		return nil, errBadInput("unknown delivery method")
	}
	return r.updateDetails(ctx, cartID, cart.DetailsUpdate{DeliveryMethod: &methodID}, true)
}

func (r *mutationResolver) CartDelete(ctx context.Context, cartID string) (bool, error) {
	if err := r.server.cartClient.DeleteCart(ctx, cartID); err != nil {
		return false, fromGRPC(err)
	}
	return true, nil
}

// updateDetails writes checkout details. When they change what an order would
// contain (email, shipping, delivery), a pending order placed from this cart
// is cancelled so its stock is free again and the next checkout re-prices.
func (r *mutationResolver) updateDetails(ctx context.Context, cartID string, u cart.DetailsUpdate, affectsOrder bool) (*Cart, error) {
	if affectsOrder {
		current, err := r.server.cartClient.GetCart(ctx, cartID)
		if err != nil {
			return nil, fromGRPC(err)
		}
		// Re-sending the same value (e.g. revisiting a checkout step) must not
		// throw away the pending order.
		changed := func(next *string, now string) bool { return next != nil && *next != now }
		if current.OrderID != "" && (changed(u.Email, current.Email) ||
			changed(u.ShippingAddress, current.ShippingAddress) || changed(u.DeliveryMethod, current.DeliveryMethod)) {
			r.server.releasePendingOrder(ctx, current.OrderID)
			none := ""
			u.OrderID = &none
		}
	}
	c, err := r.server.cartClient.SetDetails(ctx, cartID, u)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return r.server.cartModel(ctx, c)
}

// releasePendingOrder cancels an order only while it is still pending. It uses
// the customer rule (pending -> cancelled only), so a paid order is never
// cancelled by a cart edit.
func (s *Server) releasePendingOrder(ctx context.Context, orderID string) {
	_, err := s.orderClient.UpdateStatus(ctx, orderID, order.StatusCancelled, true)
	if err != nil && status.Code(err) != codes.PermissionDenied && status.Code(err) != codes.NotFound {
		log.Printf("gateway: releasing pending order %s: %v", orderID, err)
	}
}

func encodeAddress(in AddressInput) (string, error) {
	a, err := order.Address{
		FirstName: in.FirstName, LastName: in.LastName, Company: deref(in.Company),
		Street1: in.Street1, Street2: deref(in.Street2), City: in.City, PostalCode: in.PostalCode,
		CountryArea: deref(in.CountryArea), Country: in.Country, Phone: deref(in.Phone),
	}.Normalize()
	if err != nil {
		return "", errBadInput(strings.TrimPrefix(err.Error(), order.ErrInvalidParameter.Error()+": "))
	}
	b, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func decodeAddress(raw string) *order.Address {
	if raw == "" {
		return nil
	}
	var a order.Address
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		return nil
	}
	return &a
}

func addressModel(a *order.Address) *Address {
	if a == nil {
		return nil
	}
	return &Address{
		FirstName: a.FirstName, LastName: a.LastName, Company: a.Company, Street1: a.Street1, Street2: a.Street2,
		City: a.City, PostalCode: a.PostalCode, CountryArea: a.CountryArea, Country: a.Country, Phone: a.Phone,
	}
}

func shippingModel(m order.ShippingMethod, subtotalCents int64) *ShippingMethod {
	cents, _ := order.ShippingCents(m.ID, subtotalCents)
	return &ShippingMethod{
		ID: m.ID, Name: m.Name, PriceCents: int(cents), Price: float64(cents) / 100,
		MinDays: int(m.MinDays), MaxDays: int(m.MaxDays),
	}
}

// fillCheckout adds checkout details and delivery pricing to a cart model.
func fillCheckout(out *Cart, c *cart.Cart) {
	if c.Email != "" {
		email := c.Email
		out.Email = &email
	}
	out.ShippingAddress = addressModel(decodeAddress(c.ShippingAddress))
	out.BillingAddress = addressModel(decodeAddress(c.BillingAddress))
	out.ShippingOptions = []*ShippingMethod{}
	for _, m := range order.ShippingMethods() {
		option := shippingModel(m, int64(out.SubtotalCents))
		out.ShippingOptions = append(out.ShippingOptions, option)
		if m.ID == c.DeliveryMethod {
			out.DeliveryMethod = option
			out.ShippingCents = option.PriceCents
		}
	}
	out.TotalCents = out.SubtotalCents + out.ShippingCents
	out.Total = float64(out.TotalCents) / 100
	if c.OrderID != "" {
		id := c.OrderID
		out.OrderID = &id
	}
}

// ---------------------------------------------------------------------------
// Placing the order
// ---------------------------------------------------------------------------

// Checkout places an order from the cart. It is idempotent per cart: while the
// cart is unchanged and its order is pending, calling it again returns that
// order, so a retried payment (declined card, double click) never reserves the
// stock twice. The account comes from the verified token.
func (r *mutationResolver) Checkout(ctx context.Context, cartID string) (*Order, error) {
	claims, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	c, err := r.server.cartClient.GetCart(ctx, cartID)
	if err != nil {
		return nil, fromGRPC(err)
	}
	if len(c.Lines) == 0 {
		return nil, errBadInput("the cart is empty")
	}
	if c.OrderID != "" {
		existing, err := r.server.orderClient.GetOrder(ctx, c.OrderID)
		if err == nil && existing.AccountID == claims.AccountID && existing.Status == order.StatusPending {
			return orderModel(*existing), nil
		}
	}
	address := decodeAddress(c.ShippingAddress)
	switch {
	case c.Email == "":
		return nil, errBadInput("add an email address before checking out")
	case address == nil:
		return nil, errBadInput("add a shipping address before checking out")
	case c.DeliveryMethod == "":
		return nil, errBadInput("choose a delivery method before checking out")
	}

	lines := make([]order.LineRequest, 0, len(c.Lines))
	for _, l := range c.Lines {
		lines = append(lines, order.LineRequest{SKU: l.SKU, Quantity: l.Quantity})
	}
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	o, err := r.server.orderClient.PlaceOrder(ctx, claims.AccountID, lines,
		order.Delivery{Email: c.Email, Address: *address, MethodID: c.DeliveryMethod})
	if err != nil {
		return nil, fromGRPC(err)
	}
	orderID := o.ID
	if _, err := r.server.cartClient.SetDetails(ctx, cartID, cart.DetailsUpdate{OrderID: &orderID}); err != nil {
		log.Printf("gateway: linking order %s to cart: %v", o.ID, err)
	}
	return orderModel(*o), nil
}

func (r *queryResolver) PaymentConfig(ctx context.Context) (*PaymentConfig, error) {
	key, err := r.server.paymentClient.PublishableKey(ctx)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return &PaymentConfig{PublishableKey: key}, nil
}
