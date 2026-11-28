package graphql

import (
	"context"
	"time"

	"github.com/akash1723tripathi/go-microservices/order"
)

const mutationTimeout = 3 * time.Second

type mutationResolver struct {
	server *Server
}

func (r *mutationResolver) Register(ctx context.Context, in RegisterInput) (*AuthPayload, error) {
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	s, err := r.server.accountClient.Register(ctx, in.Name, in.Email, in.Password)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return authPayload(s), nil
}

func (r *mutationResolver) Login(ctx context.Context, in LoginInput) (*AuthPayload, error) {
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	s, err := r.server.accountClient.Login(ctx, in.Email, in.Password)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return authPayload(s), nil
}

func (r *mutationResolver) RefreshToken(ctx context.Context, refreshToken string) (*AuthPayload, error) {
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	s, err := r.server.accountClient.Refresh(ctx, refreshToken)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return authPayload(s), nil
}

func (r *mutationResolver) Logout(ctx context.Context, refreshToken string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	if err := r.server.accountClient.Logout(ctx, refreshToken); err != nil {
		return false, fromGRPC(err)
	}
	return true, nil
}

func (r *mutationResolver) CreateProduct(ctx context.Context, in ProductInput) (*Product, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	p, err := r.server.catalogClient.PostProduct(ctx, in.Name, in.Description, in.Price)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return &Product{ID: p.ID, Name: p.Name, Description: p.Description, Price: p.Price}, nil
}

// CreateOrder places an order for the signed-in account; the account ID comes
// from the verified token, never from client input.
func (r *mutationResolver) CreateOrder(ctx context.Context, in OrderInput) (*Order, error) {
	claims, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if len(in.Products) == 0 {
		return nil, errBadInput("order must contain products")
	}
	products := make([]order.OrderedProduct, 0, len(in.Products))
	for _, p := range in.Products {
		if p == nil || p.Quantity <= 0 {
			return nil, errBadInput("product quantity must be positive")
		}
		products = append(products, order.OrderedProduct{ID: p.ID, Quantity: uint32(p.Quantity)})
	}
	ctx, cancel := context.WithTimeout(ctx, mutationTimeout)
	defer cancel()
	o, err := r.server.orderClient.PostOrder(ctx, claims.AccountID, products)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return orderModel(*o), nil
}

func orderModel(o order.Order) *Order {
	products := make([]*OrderedProduct, 0, len(o.Products))
	for _, p := range o.Products {
		products = append(products, &OrderedProduct{ID: p.ID, Name: p.Name, Description: p.Description, Price: p.Price, Quantity: int(p.Quantity)})
	}
	return &Order{ID: o.ID, CreatedAt: o.CreatedAt, TotalPrice: o.TotalPrice, Products: products}
}
