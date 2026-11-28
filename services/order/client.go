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

// ListOrders pages through orders; an empty AccountID means every account.
func (c *Client) ListOrders(ctx context.Context, f OrderFilter) ([]Order, int64, error) {
	r, err := c.service.GetOrders(ctx, &pb.GetOrdersRequest{AccountId: f.AccountID, Status: string(f.Status), Skip: f.Skip, Take: f.Take})
	if err != nil {
		return nil, 0, err
	}
	out := make([]Order, 0, len(r.GetOrders()))
	for _, o := range r.GetOrders() {
		out = append(out, *fromProto(o))
	}
	return out, int64(r.GetTotal()), nil
}

func (c *Client) Stats(ctx context.Context) (*Stats, error) {
	r, err := c.service.GetStats(ctx, &pb.GetStatsRequest{})
	if err != nil {
		return nil, err
	}
	st := &Stats{RevenueCents: r.GetRevenueCents(), Currency: r.GetCurrency()}
	for _, c := range r.GetByStatus() {
		st.ByStatus = append(st.ByStatus, StatusCount{Status: Status(c.GetStatus()), Orders: c.GetOrders(), TotalCents: c.GetTotalCents()})
	}
	return st, nil
}
