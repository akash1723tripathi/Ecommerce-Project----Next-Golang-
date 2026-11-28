package account

import (
	"context"

	"github.com/akash1723tripathi/go-microservices/account/pb/pb"
	"github.com/akash1723tripathi/go-microservices/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// Client is the gRPC client other services and the gateway use. Errors are
// returned as gRPC status errors (see toStatus in server.go).
type Client struct {
	conn    *grpc.ClientConn
	service pb.AccountServiceClient
}

func NewClient(url string) (*Client, error) {
	conn, err := grpc.NewClient(url, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Client{conn, pb.NewAccountServiceClient(conn)}, nil
}

func (c *Client) Close() {
	c.conn.Close()
}

func fromProtoAccount(a *pb.Account) *Account {
	return &Account{
		ID:        a.GetId(),
		Name:      a.GetName(),
		Email:     a.GetEmail(),
		Role:      auth.Role(a.GetRole()),
		CreatedAt: a.GetCreatedAt().AsTime(),
	}
}

func fromProtoSession(s *pb.Session) *Session {
	return &Session{
		Account:               *fromProtoAccount(s.GetAccount()),
		AccessToken:           s.GetAccessToken(),
		AccessTokenExpiresAt:  s.GetAccessTokenExpiresAt().AsTime(),
		RefreshToken:          s.GetRefreshToken(),
		RefreshTokenExpiresAt: s.GetRefreshTokenExpiresAt().AsTime(),
	}
}

func (c *Client) Register(ctx context.Context, name, email, password string) (*Session, error) {
	r, err := c.service.Register(ctx, &pb.RegisterRequest{Name: name, Email: email, Password: password})
	if err != nil {
		return nil, err
	}
	return fromProtoSession(r), nil
}

func (c *Client) Login(ctx context.Context, email, password string) (*Session, error) {
	r, err := c.service.Login(ctx, &pb.LoginRequest{Email: email, Password: password})
	if err != nil {
		return nil, err
	}
	return fromProtoSession(r), nil
}

func (c *Client) Refresh(ctx context.Context, refreshToken string) (*Session, error) {
	r, err := c.service.Refresh(ctx, &pb.RefreshRequest{RefreshToken: refreshToken})
	if err != nil {
		return nil, err
	}
	return fromProtoSession(r), nil
}

func (c *Client) Logout(ctx context.Context, refreshToken string) error {
	_, err := c.service.Logout(ctx, &pb.LogoutRequest{RefreshToken: refreshToken})
	return err
}

func (c *Client) GetAccount(ctx context.Context, id string) (*Account, error) {
	r, err := c.service.GetAccount(ctx, &pb.GetAccountRequest{Id: id})
	if err != nil {
		return nil, err
	}
	return fromProtoAccount(r.GetAccount()), nil
}

func (c *Client) GetAccounts(ctx context.Context, skip uint64, take uint64) ([]Account, error) {
	r, err := c.service.GetAccounts(ctx, &pb.GetAccountsRequest{Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	accounts := make([]Account, 0, len(r.GetAccounts()))
	for _, a := range r.GetAccounts() {
		accounts = append(accounts, *fromProtoAccount(a))
	}
	return accounts, nil
}
