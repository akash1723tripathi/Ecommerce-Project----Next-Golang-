package graphql

import (
	"context"
	"strings"

	"github.com/akash1723tripathi/go-microservices/auth"
	"github.com/akash1723tripathi/go-microservices/order"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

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
	var method *ShippingMethod
	for _, m := range order.ShippingMethods() {
		if m.ID == o.ShippingID {
			method = shippingModel(m, o.SubtotalCents)
			method.PriceCents, method.Price = int(o.ShippingCents), float64(o.ShippingCents)/100
		}
	}
	return &Order{
		AccountID:       o.AccountID,
		Email:           o.Email,
		ShippingAddress: addressModel(o.Address),
		ShippingMethod:  method,
		SubtotalCents:   int(o.SubtotalCents),
		ShippingCents:   int(o.ShippingCents),
		ID:              o.ID,
		Status:          OrderStatus(strings.ToUpper(string(o.Status))),
		Total:           float64(o.TotalCents) / 100,
		TotalCents:      int(o.TotalCents),
		Currency:        o.Currency,
		Lines:           lines,
		CreatedAt:       o.CreatedAt,
		UpdatedAt:       o.UpdatedAt,
	}
}
