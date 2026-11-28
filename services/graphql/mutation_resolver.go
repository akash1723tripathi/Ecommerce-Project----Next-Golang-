package graphql

import (
	"context"
	"time"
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
