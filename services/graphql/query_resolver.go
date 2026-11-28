package graphql

import (
	"context"
)

type queryResolver struct {
	server *Server
}

func (r *queryResolver) Me(ctx context.Context) (*Account, error) {
	claims, err := optionalUser(ctx)
	if err != nil || claims == nil {
		return nil, err
	}
	a, err := r.server.accountClient.GetAccount(ctx, claims.AccountID)
	if err != nil {
		return nil, fromGRPC(err)
	}
	return accountModel(*a), nil
}

// Accounts lists customers for the admin panel.
func (r *queryResolver) Accounts(ctx context.Context, pagination *PaginationInput, id *string) ([]*Account, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	if id != nil {
		a, err := r.server.accountClient.GetAccount(ctx, *id)
		if err != nil {
			return nil, fromGRPC(err)
		}
		return []*Account{accountModel(*a)}, nil
	}
	skip, take := bounds(pagination)
	accounts, err := r.server.accountClient.GetAccounts(ctx, skip, take)
	if err != nil {
		return nil, fromGRPC(err)
	}
	result := make([]*Account, 0, len(accounts))
	for _, a := range accounts {
		result = append(result, accountModel(a))
	}
	return result, nil
}

func (r *queryResolver) Products(ctx context.Context, pagination *PaginationInput, query *string, id *string) ([]*Product, error) {
	skip, take := bounds(pagination)
	q := ""
	if query != nil {
		q = *query
	}
	ids := []string{}
	if id != nil {
		ids = []string{*id}
	}
	products, err := r.server.catalogClient.GetProducts(ctx, skip, take, ids, q)
	if err != nil {
		return nil, fromGRPC(err)
	}
	result := make([]*Product, 0, len(products))
	for _, p := range products {
		result = append(result, &Product{ID: p.ID, Name: p.Name, Description: p.Description, Price: p.Price})
	}
	return result, nil
}

func bounds(p *PaginationInput) (uint64, uint64) {
	skipValue := uint64(0)
	takeValue := uint64(100)
	if p == nil {
		return skipValue, takeValue
	}
	if p.Skip != nil && *p.Skip > 0 {
		skipValue = uint64(*p.Skip)
	}
	if p.Take != nil && *p.Take > 0 && *p.Take <= 100 {
		takeValue = uint64(*p.Take)
	}
	return skipValue, takeValue
}
