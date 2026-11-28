package cart

import (
	"context"

	"github.com/akash1723tripathi/go-microservices/cart/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type Client struct {
	conn    *grpc.ClientConn
	service pb.CartServiceClient
}

func NewClient(url string) (*Client, error) {
	conn, err := grpc.NewClient(url, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, err
	}
	return &Client{conn, pb.NewCartServiceClient(conn)}, nil
}

func (c *Client) Close() { c.conn.Close() }

func fromProto(p *pb.Cart) *Cart {
	out := &Cart{ID: p.GetId(), Lines: make([]Line, 0, len(p.GetLines())), Details: Details{
		Email: p.GetEmail(), ShippingAddress: p.GetShippingAddressJson(), BillingAddress: p.GetBillingAddressJson(),
		DeliveryMethod: p.GetDeliveryMethod(), OrderID: p.GetOrderId(),
	}}
	for _, l := range p.GetLines() {
		out.Lines = append(out.Lines, Line{SKU: l.GetSku(), Quantity: l.GetQuantity()})
	}
	return out
}

func (c *Client) CreateCart(ctx context.Context) (*Cart, error) {
	r, err := c.service.CreateCart(ctx, &pb.CreateCartRequest{})
	if err != nil {
		return nil, err
	}
	return fromProto(r), nil
}

func (c *Client) GetCart(ctx context.Context, id string) (*Cart, error) {
	r, err := c.service.GetCart(ctx, &pb.GetCartRequest{Id: id})
	if err != nil {
		return nil, err
	}
	return fromProto(r), nil
}

func (c *Client) SetQuantity(ctx context.Context, id, sku string, quantity int32) (*Cart, error) {
	r, err := c.service.SetQuantity(ctx, &pb.SetQuantityRequest{CartId: id, Sku: sku, Quantity: quantity})
	if err != nil {
		return nil, err
	}
	return fromProto(r), nil
}

func (c *Client) DeleteCart(ctx context.Context, id string) error {
	_, err := c.service.DeleteCart(ctx, &pb.DeleteCartRequest{Id: id})
	return err
}

func (c *Client) SetDetails(ctx context.Context, id string, u DetailsUpdate) (*Cart, error) {
	r, err := c.service.SetDetails(ctx, &pb.SetDetailsRequest{
		CartId: id, Email: u.Email, ShippingAddressJson: u.ShippingAddress, BillingAddressJson: u.BillingAddress,
		DeliveryMethod: u.DeliveryMethod, OrderId: u.OrderID,
	})
	if err != nil {
		return nil, err
	}
	return fromProto(r), nil
}
