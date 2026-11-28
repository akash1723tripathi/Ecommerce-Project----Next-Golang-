package payment

import (
	"context"

	"github.com/akash1723tripathi/go-microservices/payment/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type Client struct {
	conn    *grpc.ClientConn
	service pb.PaymentServiceClient
}

func NewClient(url string) (*Client, error) {
	conn, err := grpc.NewClient(url, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Client{conn, pb.NewPaymentServiceClient(conn)}, nil
}

func (c *Client) Close() { c.conn.Close() }

func (c *Client) PayOrder(ctx context.Context, orderID, accountID string) (*Session, error) {
	r, err := c.service.PayOrder(ctx, &pb.PayOrderRequest{OrderId: orderID, AccountId: accountID})
	if err != nil {
		return nil, err
	}
	return &Session{
		Payment: Payment{
			ID:          r.GetPaymentId(),
			OrderID:     r.GetOrderId(),
			Status:      Status(r.GetStatus()),
			AmountCents: r.GetAmountCents(),
			Currency:    r.GetCurrency(),
		},
		ClientSecret:   r.GetClientSecret(),
		PublishableKey: r.GetPublishableKey(),
	}, nil
}

func (c *Client) PublishableKey(ctx context.Context) (string, error) {
	r, err := c.service.GetConfig(ctx, &pb.GetConfigRequest{})
	if err != nil {
		return "", err
	}
	return r.GetPublishableKey(), nil
}
