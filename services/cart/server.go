//go:generate protoc ./cart.proto --go_out=./pb --go_opt=paths=source_relative --go-grpc_out=./pb --go-grpc_opt=paths=source_relative
package cart

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	"github.com/akash1723tripathi/go-microservices/cart/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
)

type grpcServer struct {
	pb.UnimplementedCartServiceServer
	service Service
}

func ListenGRPC(s Service, port int) error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	serv := grpc.NewServer()
	pb.RegisterCartServiceServer(serv, &grpcServer{service: s})
	reflection.Register(serv)
	return serv.Serve(lis)
}

func toStatus(err error) error {
	switch {
	case errors.Is(err, ErrInvalidInput):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	default:
		log.Printf("cart: internal error: %v", err)
		return status.Error(codes.Internal, "internal error")
	}
}

func toProto(c *Cart) *pb.Cart {
	out := &pb.Cart{Id: c.ID, Lines: make([]*pb.CartLine, 0, len(c.Lines)), Email: c.Email,
		ShippingAddressJson: c.ShippingAddress, BillingAddressJson: c.BillingAddress,
		DeliveryMethod: c.DeliveryMethod, OrderId: c.OrderID}
	for _, l := range c.Lines {
		out.Lines = append(out.Lines, &pb.CartLine{Sku: l.SKU, Quantity: l.Quantity})
	}
	return out
}

func (s *grpcServer) CreateCart(ctx context.Context, _ *pb.CreateCartRequest) (*pb.Cart, error) {
	c, err := s.service.CreateCart(ctx)
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(c), nil
}

func (s *grpcServer) GetCart(ctx context.Context, r *pb.GetCartRequest) (*pb.Cart, error) {
	c, err := s.service.GetCart(ctx, r.GetId())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(c), nil
}

func (s *grpcServer) SetQuantity(ctx context.Context, r *pb.SetQuantityRequest) (*pb.Cart, error) {
	c, err := s.service.SetQuantity(ctx, r.GetCartId(), r.GetSku(), r.GetQuantity())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(c), nil
}

func (s *grpcServer) DeleteCart(ctx context.Context, r *pb.DeleteCartRequest) (*pb.DeleteCartResponse, error) {
	if err := s.service.DeleteCart(ctx, r.GetId()); err != nil {
		return nil, toStatus(err)
	}
	return &pb.DeleteCartResponse{}, nil
}

func (s *grpcServer) SetDetails(ctx context.Context, r *pb.SetDetailsRequest) (*pb.Cart, error) {
	c, err := s.service.SetDetails(ctx, r.GetCartId(), DetailsUpdate{
		Email:           r.Email,
		ShippingAddress: r.ShippingAddressJson,
		BillingAddress:  r.BillingAddressJson,
		DeliveryMethod:  r.DeliveryMethod,
		OrderID:         r.OrderId,
	})
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(c), nil
}
