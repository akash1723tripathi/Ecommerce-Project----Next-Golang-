package graphql

import (
	"context"
	"log"
	"strings"

	"github.com/akash1723tripathi/go-microservices/auth"
	"github.com/akash1723tripathi/go-microservices/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Checkout places an order from the cart. The account comes from the verified
// token, never from client input. Stock is reserved by the order service.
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
	lines := make([]order.LineRequest, 0, len(c.Lines))
	for _, l := range c.Lines {
		lines = append(lines, order.LineRequest{SKU: l.SKU, Quantity: l.Quantity})
	}
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	o, err := r.server.orderClient.PlaceOrder(ctx, claims.AccountID, lines)
	if err != nil {
		return nil, fromGRPC(err)
	}
	// The order exists now; failing to clear the cart must not fail checkout.
	if err := r.server.cartClient.DeleteCart(ctx, cartID); err != nil {
		log.Printf("gateway: clearing cart after order %s: %v", o.ID, err)
	}
	return orderModel(*o), nil
}

func (r *mutationResolver) CancelOrder(ctx context.Context, id string) (*Order, error) {
	claims, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := r.server.visibleOrder(ctx, claims, id); err != nil {
		return nil, err
	}
	o, err := r.server.orderClient.UpdateStatus(ctx, id, order.StatusCancelled, claims.Role != auth.RoleAdmin)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return orderModel(*o), nil
}

func (r *mutationResolver) UpdateOrderStatus(ctx context.Context, id string, to OrderStatus) (*Order, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	o, err := r.server.orderClient.UpdateStatus(ctx, id, order.Status(strings.ToLower(string(to))), false)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return orderModel(*o), nil
}

func (r *queryResolver) Order(ctx context.Context, id string) (*Order, error) {
	claims, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	o, err := r.server.orderClient.GetOrder(ctx, id)
	if status.Code(err) == codes.NotFound || (err == nil && !canSeeAccount(claims, o.AccountID)) {
		return nil, nil
	}
	if err != nil {
		return nil, fromGRPC(err)
	}
	return orderModel(*o), nil
}

// visibleOrder loads an order the caller may see. Other people's orders look
// exactly like missing ones, so order IDs cannot be probed.
func (s *Server) visibleOrder(ctx context.Context, claims *auth.Claims, id string) (*order.Order, error) {
	o, err := s.orderClient.GetOrder(ctx, id)
	if status.Code(err) == codes.NotFound || (err == nil && !canSeeAccount(claims, o.AccountID)) {
		return nil, gqlError(codeNotFound, "order not found")
	}
	if err != nil {
		return nil, fromGRPC(err)
	}
	return o, nil
}

func orderModel(o order.Order) *Order {
	lines := make([]*OrderLine, 0, len(o.Lines))
	for _, l := range o.Lines {
		lines = append(lines, &OrderLine{
			Sku:            l.SKU,
			ProductID:      l.ProductID,
			Name:           l.Name,
			Size:           l.Size,
			UnitPrice:      float64(l.UnitPriceCents) / 100,
			UnitPriceCents: int(l.UnitPriceCents),
			Quantity:       int(l.Quantity),
			TotalCents:     int(l.TotalCents()),
		})
	}
	return &Order{
		ID:         o.ID,
		Status:     OrderStatus(strings.ToUpper(string(o.Status))),
		Total:      float64(o.TotalCents) / 100,
		TotalCents: int(o.TotalCents),
		Currency:   o.Currency,
		Lines:      lines,
		CreatedAt:  o.CreatedAt,
		UpdatedAt:  o.UpdatedAt,
	}
}
