package order

import (
	"context"

	"github.com/akash1723tripathi/go-microservices/order/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type Client struct {
	conn    *grpc.ClientConn
	service pb.OrderServiceClient
}

func NewClient(url string) (*Client, error) {
	conn, err := grpc.NewClient(url, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, service: pb.NewOrderServiceClient(conn)}, nil
}

func (c *Client) Close() { _ = c.conn.Close() }

func (c *Client) PlaceOrder(ctx context.Context, accountID string, lines []LineRequest, delivery Delivery) (*Order, error) {
	req := &pb.PlaceOrderRequest{AccountId: accountID, Email: delivery.Email, ShippingMethod: delivery.MethodID,
		ShippingAddress: addressToProto(&delivery.Address)}
	for _, l := range lines {
		req.Lines = append(req.Lines, &pb.LineRequest{Sku: l.SKU, Quantity: l.Quantity})
	}
	r, err := c.service.PlaceOrder(ctx, req)
	if err != nil {
		return nil, err
	}
	return fromProto(r), nil
}

func (c *Client) GetOrder(ctx context.Context, id string) (*Order, error) {
	r, err := c.service.GetOrder(ctx, &pb.GetOrderRequest{Id: id})
	if err != nil {
		return nil, err
	}
	return fromProto(r), nil
}

func (c *Client) GetOrders(ctx context.Context, accountID string, skip, take uint64) ([]Order, error) {
	r, err := c.service.GetOrders(ctx, &pb.GetOrdersRequest{AccountId: accountID, Skip: skip, Take: take})
	if err != nil {
		return nil, err
	}
	out := make([]Order, 0, len(r.GetOrders()))
	for _, o := range r.GetOrders() {
		out = append(out, *fromProto(o))
	}
	return out, nil
}

func (c *Client) UpdateStatus(ctx context.Context, id string, to Status, byCustomer bool) (*Order, error) {
	r, err := c.service.UpdateStatus(ctx, &pb.UpdateStatusRequest{Id: id, Status: string(to), ByCustomer: byCustomer})
	if err != nil {
		return nil, err
	}
	return fromProto(r), nil
}
