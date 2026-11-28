//go:generate protoc ./payment.proto --go_out=./pb --go_opt=paths=source_relative --go-grpc_out=./pb --go-grpc_opt=paths=source_relative
package payment

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"

	"github.com/akash1723tripathi/go-microservices/payment/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"
)

type grpcServer struct {
	pb.UnimplementedPaymentServiceServer
	service Service
}

func ListenGRPC(s Service, port int) error {
	lis, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	serv := grpc.NewServer()
	pb.RegisterPaymentServiceServer(serv, &grpcServer{service: s})
	reflection.Register(serv)
	return serv.Serve(lis)
}

func toStatus(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, ErrNotPayable):
		return status.Error(codes.FailedPrecondition, err.Error())
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	// Stripe errors can contain request details; keep them in the logs.
	log.Printf("payment: internal error: %v", err)
	return status.Error(codes.Internal, "internal error")
}

func (s *grpcServer) GetConfig(context.Context, *pb.GetConfigRequest) (*pb.PaymentConfig, error) {
	return &pb.PaymentConfig{PublishableKey: s.service.PublishableKey()}, nil
}

func (s *grpcServer) PayOrder(ctx context.Context, r *pb.PayOrderRequest) (*pb.PaymentSession, error) {
	sess, err := s.service.PayOrder(ctx, r.GetOrderId(), r.GetAccountId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &pb.PaymentSession{
		PaymentId:      sess.ID,
		OrderId:        sess.OrderID,
		Status:         string(sess.Status),
		AmountCents:    sess.AmountCents,
		Currency:       sess.Currency,
		ClientSecret:   sess.ClientSecret,
		PublishableKey: sess.PublishableKey,
	}, nil
}
