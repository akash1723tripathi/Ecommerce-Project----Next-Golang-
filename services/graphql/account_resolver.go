package graphql

import (
	"context"

	"github.com/akash1723tripathi/go-microservices/account"
	"github.com/akash1723tripathi/go-microservices/auth"
)

type accountResolver struct {
	server *Server
}

// Orders is only visible to the account owner and admins.
func (r *accountResolver) Orders(ctx context.Context, obj *Account) ([]*Order, error) {
	claims, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	if !canSeeAccount(claims, obj.ID) {
		return nil, errForbidden()
	}
	if obj.Orders != nil {
		return obj.Orders, nil
	}
	orders, err := r.server.orderClient.GetOrders(ctx, obj.ID, 0, 100)
	if err != nil {
		return nil, fromGRPC(err)
	}
	result := make([]*Order, 0, len(orders))
	for _, o := range orders {
		result = append(result, orderModel(o))
	}
	return result, nil
}

func accountModel(a account.Account) *Account {
	role := RoleCustomer
	if a.Role == auth.RoleAdmin {
		role = RoleAdmin
	}
	return &Account{ID: a.ID, Name: a.Name, Email: a.Email, Role: role, CreatedAt: a.CreatedAt}
}

func authPayload(s *account.Session) *AuthPayload {
	return &AuthPayload{
		Account:               accountModel(s.Account),
		AccessToken:           s.AccessToken,
		AccessTokenExpiresAt:  s.AccessTokenExpiresAt,
		RefreshToken:          s.RefreshToken,
		RefreshTokenExpiresAt: s.RefreshTokenExpiresAt,
	}
}
